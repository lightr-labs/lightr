import { gunzipSync, inflateSync } from "node:zlib";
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

function applyFrameHeaders(headers: Headers, extraCsp: string[] = []): Headers {
  const csp = [...extraCsp.filter(Boolean), "frame-ancestors 'self'"].join("; ");
  headers.set("Content-Security-Policy", csp);
  headers.set("X-Frame-Options", "SAMEORIGIN");
  headers.set("X-Content-Type-Options", "nosniff");
  headers.set("X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet");
  headers.set("Cache-Control", "no-store");
  headers.set("Referrer-Policy", "strict-origin-when-cross-origin");
  return headers;
}

function jsonWithFrameHeaders(body: Record<string, unknown>, status: number): NextResponse {
  return NextResponse.json(body, {
    status,
    headers: applyFrameHeaders(new Headers()),
  });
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

function rewriteCssRootPaths(css: string, prefix: string): string {
  const skip = prefix.slice(1).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const cssUrlRe = new RegExp(`url\\((["']?)\\/(?!\\/|${skip}\\/)`, "gi");
  return css.replace(cssUrlRe, `url($1${prefix}/`);
}

function rewriteHtmlRootPaths(html: string, prefix: string): string {
  const skip = prefix.slice(1).replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
  const attrRe = new RegExp(
    `\\b(href|src|action)=(["'])\\/(?!\\/|${skip}\\/)`,
    "gi",
  );
  const srcsetRe = new RegExp(
    `(\\bsrcset=["'][^"']*)(^|,\\s*)\\/(?!\\/|${skip}\\/)`,
    "gi",
  );
  // Rewrite quoted root-relative asset strings emitted by Next.js / Vite / SPA HTML payloads.
  const nextAssetRe = new RegExp(
    `(["'])\\/(?:_next|assets|images|static|fonts)\\/`,
    "g",
  );
  const withAttrs = html
    .replace(attrRe, `$1=$2${prefix}/`)
    .replace(srcsetRe, `$1$2${prefix}/`)
    .replace(nextAssetRe, (match, quote: string) => `${quote}${prefix}${match.slice(1)}`);
  return rewriteCssRootPaths(withAttrs, prefix);
}

function rewriteLocationHeader(loc: string, panelPrefix: string): string {
  if (loc.startsWith("/") && !loc.startsWith("//") && !loc.startsWith(panelPrefix)) {
    return `${panelPrefix}${loc}`;
  }
  try {
    const parsed = new URL(loc);
    const host = parsed.hostname.toLowerCase();
    const isInternal =
      host === "localhost" ||
      host === "127.0.0.1" ||
      host === "0.0.0.0" ||
      host === "::1" ||
      /^10\./.test(host) ||
      /^172\.(1[6-9]|2\d|3[0-1])\./.test(host) ||
      /^192\.168\./.test(host);
    if (isInternal) {
      const rel = `${parsed.pathname}${parsed.search}${parsed.hash}`;
      if (!rel.startsWith(panelPrefix)) {
        return `${panelPrefix}${rel.startsWith("/") ? rel : `/${rel}`}`;
      }
    }
  } catch {
    // Keep non-URL Location values untouched.
  }
  return loc;
}

async function readStreamBuffer(stream: ReadableStream<Uint8Array>): Promise<Buffer> {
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
  const merged = Buffer.allocUnsafe(total);
  let offset = 0;
  for (const chunk of chunks) {
    merged.set(chunk, offset);
    offset += chunk.byteLength;
  }
  return merged;
}

function decodeBodyIfEncoded(buf: Buffer, encoding: string): Buffer {
  const enc = encoding.toLowerCase();
  try {
    if (enc.includes("gzip")) return gunzipSync(buf);
    if (enc.includes("deflate")) return inflateSync(buf);
  } catch {
    // Fall back to original buffer if upstream mislabeled encoding.
  }
  return buf;
}

async function handle(
  request: NextRequest,
  context: { params: Promise<{ id: string; path?: string[] }> },
): Promise<NextResponse> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    return jsonWithFrameHeaders(
      { error: "Preview proxy is not configured on the server." },
      503,
    );
  }

  const sessionToken = request.cookies.get(SESSION_COOKIE)?.value?.trim() || "";
  if (!sessionToken) {
    return jsonWithFrameHeaders(
      { error: "Authentication required to load live preview." },
      401,
    );
  }

  const { id, path = [] } = await context.params;
  if (!SAFE_ID_RE.test(id) || !isSafePath(path)) {
    return jsonWithFrameHeaders({ error: "Invalid preview path." }, 400);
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
      socketPath: env.internalSocket,
    });

    const outHeaders = new Headers();
    const cspHeaders: string[] = [];
    const upstreamEncoding = upstream.headers.get("content-encoding") || "";
    upstream.headers.forEach((value, key) => {
      const low = key.toLowerCase();
      if (
        HOP_BY_HOP_HEADERS.has(low) ||
        low === "set-cookie" ||
        low === "x-frame-options" ||
        low === "cross-origin-embedder-policy" ||
        low === "cross-origin-opener-policy" ||
        low === "cross-origin-resource-policy"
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
    applyFrameHeaders(outHeaders, cspHeaders);

    const panelPrefix = `/api/preview/${id}`;
    const loc = outHeaders.get("location");
    if (loc) {
      outHeaders.set("Location", rewriteLocationHeader(loc, panelPrefix));
    }

    const emptyStatus = upstream.status === 204 || upstream.status === 304 || request.method === "HEAD";
    if (emptyStatus || !upstream.body) {
      return new NextResponse(null, { status: upstream.status, headers: outHeaders });
    }

    const contentType = (outHeaders.get("content-type") || "").toLowerCase();
    if (contentType.includes("text/html")) {
      const rawBuf = decodeBodyIfEncoded(await readStreamBuffer(upstream.body), upstreamEncoding);
      const rewritten = rewriteHtmlRootPaths(rawBuf.toString("utf8"), panelPrefix);
      return new NextResponse(rewritten, {
        status: upstream.status,
        headers: outHeaders,
      });
    }
    if (contentType.includes("text/css")) {
      const rawBuf = decodeBodyIfEncoded(await readStreamBuffer(upstream.body), upstreamEncoding);
      const rewritten = rewriteCssRootPaths(rawBuf.toString("utf8"), panelPrefix);
      return new NextResponse(rewritten, {
        status: upstream.status,
        headers: outHeaders,
      });
    }
    if (upstreamEncoding.includes("gzip") || upstreamEncoding.includes("deflate")) {
      const rawBuf = decodeBodyIfEncoded(await readStreamBuffer(upstream.body), upstreamEncoding);
      return new NextResponse(new Uint8Array(rawBuf), {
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
    return jsonWithFrameHeaders(
      { error: "Preview upstream is unreachable." },
      502,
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
