import { NextResponse, type NextRequest } from "next/server";
import { z } from "zod";

import { getServerEnv } from "@/lib/env";
import { SESSION_COOKIE } from "@/lib/session";

export const dynamic = "force-dynamic";

const oauthSchema = z.object({
  kind: z.enum(["google", "github", "oidc"]),
  code: z.string().min(1),
  state: z.string().min(1),
});

function isHttpsRequest(request: NextRequest, panelUrl?: string): boolean {
  if (panelUrl?.startsWith("https://")) return true;
  const proto = request.headers.get("x-forwarded-proto");
  if (proto) return proto.split(",")[0]?.trim() === "https";
  return request.nextUrl.protocol === "https:";
}

function attachSessionCookie(
  res: NextResponse,
  token: string,
  secure: boolean,
): void {
  res.cookies.set(SESSION_COOKIE, token, {
    httpOnly: true,
    sameSite: "lax",
    secure,
    path: "/",
    maxAge: 60 * 60 * 24 * 7,
  });
}

function clearSessionCookie(res: NextResponse, secure: boolean): void {
  res.cookies.set(SESSION_COOKIE, "", {
    httpOnly: true,
    sameSite: "lax",
    secure,
    path: "/",
    maxAge: 0,
  });
}

function checkSameOrigin(request: NextRequest, panelUrl?: string): boolean {
  const origin = request.headers.get("origin");
  if (!origin) return true;
  const expected = panelUrl
    ? panelUrl.replace(/\/+$/, "")
    : request.nextUrl.origin;
  return origin.replace(/\/+$/, "") === expected;
}

export async function POST(
  request: NextRequest,
  context: { params: Promise<{ action: string }> },
): Promise<NextResponse> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    return NextResponse.json(
      { error: "Engine API_URL is not configured on the server." },
      { status: 503 },
    );
  }
  if (!checkSameOrigin(request, env.PANEL_URL)) {
    return NextResponse.json({ error: "Origin check failed." }, { status: 403 });
  }

  const { action } = await context.params;
  const secure = isHttpsRequest(request, env.PANEL_URL);

  if (action === "logout") {
    const existing = request.cookies.get(SESSION_COOKIE)?.value?.trim();
    if (existing) {
      await fetch(`${env.API_URL}/v1/auth/logout`, {
        method: "POST",
        headers: { Authorization: `Bearer ${existing}` },
        cache: "no-store",
      }).catch(() => undefined);
    }
    const res = new NextResponse(null, { status: 204 });
    clearSessionCookie(res, secure);
    return res;
  }

  let body: unknown;
  try {
    body = await request.json();
  } catch {
    return NextResponse.json({ error: "Invalid JSON payload." }, { status: 400 });
  }

  let upstreamPath = "";
  let upstreamPayload: unknown = body;

  if (action === "setup") {
    upstreamPath = "/v1/auth/setup";
  } else if (action === "login") {
    upstreamPath = "/v1/auth/login";
  } else if (action === "passkey") {
    upstreamPath = "/v1/auth/passkey/login/verify";
  } else if (action === "oauth") {
    const parsed = oauthSchema.safeParse(body);
    if (!parsed.success) {
      return NextResponse.json(
        { error: "Invalid OAuth callback parameters." },
        { status: 400 },
      );
    }
    upstreamPath = `/v1/auth/oauth/${parsed.data.kind}/callback`;
    upstreamPayload = { code: parsed.data.code, state: parsed.data.state };
  } else {
    return NextResponse.json({ error: "Unknown auth action." }, { status: 404 });
  }

  try {
    const upstream = await fetch(`${env.API_URL}${upstreamPath}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Accept: "application/json",
      },
      body: JSON.stringify(upstreamPayload),
      cache: "no-store",
    });

    const data = (await upstream.json().catch(() => null)) as Record<string, unknown> | null;
    const outHeaders = new Headers({ "Cache-Control": "no-store" });
    const retryAfter = upstream.headers.get("retry-after");
    if (retryAfter) outHeaders.set("Retry-After", retryAfter);

    if (!upstream.ok) {
      return NextResponse.json(
        data ?? { error: `Authentication failed (HTTP ${upstream.status}).` },
        { status: upstream.status, headers: outHeaders },
      );
    }

    const token =
      data && typeof data.token === "string" && data.token.length > 0
        ? data.token
        : "";
    // Never expose raw session tokens to browser JavaScript; store in HttpOnly cookie only.
    const safeBody: Record<string, unknown> = data ? { ...data } : {};
    delete safeBody.token;

    const res = NextResponse.json(safeBody, {
      status: upstream.status,
      headers: outHeaders,
    });
    if (token) {
      attachSessionCookie(res, token, secure);
    }
    return res;
  } catch {
    return NextResponse.json(
      { error: "Failed to reach engine authentication endpoint." },
      { status: 502 },
    );
  }
}
