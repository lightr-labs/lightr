import { NextResponse, type NextRequest } from "next/server";

import { getServerEnv } from "@/lib/env";
import { pooledRequest } from "@/lib/http";
import { SESSION_COOKIE } from "@/lib/session";

export const dynamic = "force-dynamic";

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
]);

function isPublicAuthPath(joined: string): boolean {
  return (
    joined === "healthz" ||
    joined === "v1/auth/status" ||
    joined === "v1/auth/capabilities" ||
    joined === "v1/auth/setup" ||
    joined === "v1/auth/login" ||
    joined === "v1/auth/passkey/login/options" ||
    joined === "v1/auth/passkey/login/verify" ||
    /^v1\/auth\/oauth\/[a-z]+\/(start|callback)$/.test(joined)
  );
}

function isSafePath(segments: string[]): boolean {
  if (segments.length === 0) return false;
  for (const seg of segments) {
    if (!seg || seg === "." || seg === ".." || seg.includes("\\") || seg.includes("\0")) {
      return false;
    }
  }
  return true;
}

function normalizeOrigin(raw: string): string {
  try {
    const u = new URL(raw);
    return u.origin.toLowerCase();
  } catch {
    return raw.trim().toLowerCase().replace(/\/+$/, "");
  }
}

function checkSameOrigin(request: NextRequest, panelUrl?: string): boolean {
  if (
    request.method === "GET" ||
    request.method === "HEAD" ||
    request.method === "OPTIONS"
  ) {
    return true;
  }
  const origin = request.headers.get("origin");
  if (!origin) return true;
  const normOrigin = normalizeOrigin(origin);
  if (normOrigin === normalizeOrigin(request.nextUrl.origin)) {
    return true;
  }
  if (panelUrl && normOrigin === normalizeOrigin(panelUrl)) {
    return true;
  }
  return false;
}

async function forward(
  request: NextRequest,
  context: { params: Promise<{ path: string[] }> },
): Promise<NextResponse> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    return NextResponse.json(
      { error: "Engine proxy is not configured on the server." },
      { status: 503 },
    );
  }

  if (!checkSameOrigin(request, env.PANEL_URL)) {
    return NextResponse.json(
      { error: "Origin check failed." },
      { status: 403 },
    );
  }

  const { path } = await context.params;
  if (!isSafePath(path)) {
    return NextResponse.json(
      { error: "Invalid engine API path." },
      { status: 400 },
    );
  }

  const joined = path.join("/");
  const publicRoute = isPublicAuthPath(joined);
  const sessionToken = request.cookies.get(SESSION_COOKIE)?.value?.trim() || "";

  if (!publicRoute && !sessionToken && !env.API_KEY) {
    return NextResponse.json(
      { error: "Engine API credentials are not configured." },
      { status: 503 },
    );
  }

  const target = new URL(
    `${env.API_URL}/${path.map(encodeURIComponent).join("/")}`,
  );
  target.search = request.nextUrl.search;

  const headers = new Headers();
  request.headers.forEach((value, key) => {
    const low = key.toLowerCase();
    if (!HOP_BY_HOP_HEADERS.has(low) && low !== "authorization" && low !== "cookie") {
      headers.set(key, value);
    }
  });

  if (sessionToken && !publicRoute) {
    headers.set("Authorization", `Bearer ${sessionToken}`);
  } else if (!publicRoute && env.API_KEY) {
    headers.set("Authorization", `Bearer ${env.API_KEY}`);
  }

  const isMultipart = (request.headers.get("content-type") || "")
    .toLowerCase()
    .startsWith("multipart/form-data");
  const canHaveBody = request.method !== "GET" && request.method !== "HEAD";

  let outgoingBody: Buffer | ReadableStream<Uint8Array> | null = null;
  if (canHaveBody && request.body !== null) {
    if (isMultipart) {
      outgoingBody = request.body;
    } else {
      const buf = Buffer.from(await request.arrayBuffer());
      if (buf.byteLength > 0) {
        outgoingBody = buf;
        headers.set("Content-Length", String(buf.byteLength));
      } else {
        headers.set("Content-Length", "0");
      }
    }
  } else if (canHaveBody) {
    headers.set("Content-Length", "0");
  }

  try {
    const upstream = await pooledRequest(target.toString(), {
      method: request.method,
      headers,
      body: outgoingBody,
      signal: request.signal,
      stream: true,
      timeoutMs: 300_000,
    });

    const outHeaders = new Headers();
    upstream.headers.forEach((value, key) => {
      const low = key.toLowerCase();
      if (!HOP_BY_HOP_HEADERS.has(low) && low !== "set-cookie") {
        outHeaders.set(key, value);
      }
    });
    outHeaders.set("Cache-Control", "no-store");

    const emptyStatus = upstream.status === 204 || upstream.status === 304;
    return new NextResponse(emptyStatus ? null : upstream.body, {
      status: upstream.status,
      headers: outHeaders,
    });
  } catch (err) {
    const msg = err instanceof Error ? err.message : String(err);
    const code = (err as { code?: string } | null)?.code;
    console.error("[engine-proxy]", request.method, joined, code ?? "", msg);
    const detail = msg.toLowerCase().includes("timed out")
      ? "Engine request timed out. The operation may still be running."
      : code === "ECONNRESET" || msg.toLowerCase().includes("socket hang up")
        ? "Engine closed the connection unexpectedly."
        : code === "ECONNREFUSED"
          ? "Engine refused connection. Verify the engine service is running."
          : `Failed to reach engine API${code ? ` (${code})` : ""}.`;
    return NextResponse.json({ error: detail }, { status: 502 });
  }
}

export const GET = forward;
export const POST = forward;
export const PUT = forward;
export const PATCH = forward;
export const DELETE = forward;
