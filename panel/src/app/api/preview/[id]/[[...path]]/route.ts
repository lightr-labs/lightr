import { NextResponse, type NextRequest } from "next/server";

import { getServerEnv } from "@/lib/env";
import { pooledRequest } from "@/lib/http";
import { SESSION_COOKIE } from "@/lib/session";

export const dynamic = "force-dynamic";

const SAFE_ID_RE = /^[a-zA-Z0-9_-]{1,128}$/;

const HOP_BY_HOP_HEADERS = new Set([
  "connection",
  "keep-alive",
  "proxy-authenticate",
  "proxy-authorization",
  "te",
  "trailer",
  "transfer-encoding",
  "upgrade",
  "host",
  "content-length",
  "content-encoding",
]);

function isSafePath(segments: string[]): boolean {
  for (const seg of segments) {
    if (!seg || seg === "." || seg === ".." || seg.includes("\\") || seg.includes("\0")) {
      return false;
    }
  }
  return true;
}

function stripFrameAncestors(raw: string): string {
  return raw
    .split(";")
    .map((p) => p.trim())
    .filter((p) => {
      if (!p) return false;
      const low = p.toLowerCase();
      return low !== "frame-ancestors" && !low.startsWith("frame-ancestors ");
    })
    .join("; ");
}

function rewriteHtmlRootPaths(html: string, prefix: string): string {
  const escapedPrefix = prefix.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const skip = escapedPrefix.slice(1);
  const attrRe = new RegExp(
    `\\b(href|src|action)=(["'])\\/(?!\\/|${skip}\\/)`,
    "gi",
  );
  const srcsetRe = new RegExp(
    `(\\bsrcset=["'][^"']*)(^|,\\s*)\\/(?!\\/|${skip}\\/)`,
    "gi",
  );
  const cssUrlRe = new RegExp(
    `url\\((["']?)\\/(?!\\/|${skip}\\/)`,
    "gi",
  );
  return html
    .replace(attrRe, `$1=$2${prefix}/`)
    .replace(srcsetRe, `$1$2${prefix}/`)
    .replace(cssUrlRe, `url($1${prefix}/`);
}

async function readStreamText(stream: ReadableStream<Uint8Array>): Promise<string> {
  const reader = stream.getReader();
  const chunks: Uint8Array[] = [];
  let total = 0;
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      if (value) {
        chunks.push(value);
        total += value.byteLength;
      }
    }
  } finally {
    reader.releaseLock();
  }
  const merged = new Uint8Array(total);
  let offset = 0;
  for (const chunk of chunks) {
    merged.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return new TextDecoder("utf-8", { fatal: false }).decode(merged);
}

async function handle(
  request: NextRequest,
  context: { params: Promise<{ id: string; path?: string[] }> },
): Promise<NextResponse> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    return NextResponse.json(
      { error: "Preview proxy is not configured on the server." },
      { status: 503 },
    );
  }

  const sessionToken = request.cookies.get(SESSION_COOKIE)?.value?.trim() || "";
  if (!sessionToken) {
    return NextResponse.json(
      { error: "Authentication required to load live preview." },
      { status: 401 },
    );
  }

  const { id, path = [] } = await context.params;
  if (!SAFE_ID_RE.test(id) || !isSafePath(path)) {
    return NextResponse.json({ error: "Invalid preview path." }, { status: 400 });
  }

  const tail = path.length > 0 ? `/${path.map(encodeURIComponent).join("/")}` : "/";
  const target = new URL(`${env.API_URL}/v1/services/${encodeURIComponent(id)}/preview-proxy${tail}`);
  target.search = request.nextUrl.search;

  const headers = new Headers();
  request.headers.forEach((value, key) => {
    const low = key.toLowerCase();
    if (
      !HOP_BY_HOP_HEADERS.has(low) &&
      low !== "authorization" &&
      low !== "cookie" &&
      low !== "accept-encoding"
    ) {
      headers.set(key, value);
    }
  });
  headers.set("Accept-Encoding", "identity");
  headers.set("Authorization", `Bearer ${sessionToken}`);

  const canHaveBody = request.method !== "GET" && request.method !== "HEAD";
  let outgoingBody: Buffer | null = null;
  if (canHaveBody && request.body !== null) {
    const buf = Buffer.from(await request.arrayBuffer());
    if (buf.byteLength > 0) {
      outgoingBody = buf;
      headers.set("Content-Length", String(buf.byteLength));
    }
  }

  try {
    const upstream = await pooledRequest(target.toString(), {
      method: request.method,
      headers,
      body: outgoingBody,
      signal: request.signal,
      stream: true,
      timeoutMs: 30_000,
    });

    const outHeaders = new Headers();
    const cspHeaders: string[] = [];
    upstream.headers.forEach((value, key) => {
      const low = key.toLowerCase();
      if (
        HOP_BY_HOP_HEADERS.has(low) ||
        low === "set-cookie" ||
        low === "x-frame-options"
      ) {
        return;
      }
      if (low === "content-security-policy") {
        const cleaned = stripFrameAncestors(value);
        if (cleaned) cspHeaders.push(cleaned);
        return;
      }
      if (low === "content-security-policy-report-only") {
        const cleaned = stripFrameAncestors(value);
        if (cleaned) outHeaders.set(key, cleaned);
        return;
      }
      outHeaders.set(key, value);
    });
    cspHeaders.push("frame-ancestors 'self'");
    outHeaders.set("Content-Security-Policy", cspHeaders.join("; "));
    outHeaders.set("X-Frame-Options", "SAMEORIGIN");

    const panelPrefix = `/api/preview/${id}`;
    const loc = outHeaders.get("location");
    if (loc && loc.startsWith("/") && !loc.startsWith("//") && !loc.startsWith(panelPrefix)) {
      outHeaders.set("Location", `${panelPrefix}${loc}`);
    }
    outHeaders.set("Cache-Control", "no-store");
    outHeaders.set("X-Content-Type-Options", "nosniff");

    const emptyStatus = upstream.status === 204 || upstream.status === 304;
    if (emptyStatus || !upstream.body) {
      return new NextResponse(null, { status: upstream.status, headers: outHeaders });
    }

    const contentType = (outHeaders.get("content-type") || "").toLowerCase();
    if (contentType.includes("text/html") && request.method !== "HEAD") {
      const rawHtml = await readStreamText(upstream.body);
      const rewritten = rewriteHtmlRootPaths(rawHtml, panelPrefix);
      return new NextResponse(rewritten, {
        status: upstream.status,
        headers: outHeaders,
      });
    }

    return new NextResponse(upstream.body, {
      status: upstream.status,
      headers: outHeaders,
    });
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    console.error("[preview-proxy]", request.method, id, msg);
    return NextResponse.json(
      { error: "Preview upstream is unreachable." },
      { status: 502 },
    );
  }
}

export const GET = handle;
export const POST = handle;
export const PUT = handle;
export const PATCH = handle;
export const DELETE = handle;
export const HEAD = handle;
export const OPTIONS = handle;
