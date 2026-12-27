import { NextResponse, type NextRequest } from "next/server";

import { getServerEnv } from "@/lib/env";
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
  const expected = panelUrl
    ? panelUrl.replace(/\/+$/, "")
    : request.nextUrl.origin;
  return origin.replace(/\/+$/, "") === expected;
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

  const hasBody =
    request.method !== "GET" &&
    request.method !== "HEAD" &&
    request.body !== null;

  try {
    const upstream = await fetch(target.toString(), {
      method: request.method,
      headers,
      body: hasBody ? request.body : undefined,
      // @ts-expect-error Node fetch requires duplex for streamed request bodies.
      duplex: hasBody ? "half" : undefined,
      cache: "no-store",
      redirect: "manual",
    });

    const outHeaders = new Headers();
    upstream.headers.forEach((value, key) => {
      const low = key.toLowerCase();
      if (!HOP_BY_HOP_HEADERS.has(low) && low !== "set-cookie") {
        outHeaders.set(key, value);
      }
    });
    outHeaders.set("Cache-Control", "no-store");

    return new NextResponse(upstream.body, {
      status: upstream.status,
      headers: outHeaders,
    });
  } catch {
    return NextResponse.json(
      { error: "Failed to reach engine API." },
      { status: 502 },
    );
  }
}

export const GET = forward;
export const POST = forward;
export const PUT = forward;
export const PATCH = forward;
export const DELETE = forward;
