import { NextResponse, type NextRequest } from "next/server";

import { getServerEnv } from "@/lib/env";
import { SESSION_COOKIE } from "@/lib/session";

export const dynamic = "force-dynamic";

export async function GET(request: NextRequest): Promise<NextResponse> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    return NextResponse.json(
      { error: "Engine API_URL is not configured." },
      { status: 503 },
    );
  }

  const sessionToken = request.cookies.get(SESSION_COOKIE)?.value?.trim();
  if (!sessionToken) {
    return NextResponse.json(
      { error: "Authentication session required." },
      { status: 401 },
    );
  }

  const kind = request.nextUrl.searchParams.get("kind");
  const serviceId = request.nextUrl.searchParams.get("service_id")?.trim() ?? "";
  if ((kind !== "exec" && kind !== "console") || !/^[a-f0-9]{16}$/.test(serviceId)) {
    return NextResponse.json(
      { error: "Valid kind and service_id required." },
      { status: 400 },
    );
  }

  try {
    const parsed = new URL(env.API_URL);
    parsed.protocol = parsed.protocol === "https:" ? "wss:" : "ws:";
    const base = parsed.pathname.replace(/\/+$/, "");
    parsed.pathname = `${base}/v1/services/${encodeURIComponent(serviceId)}/${kind}`;
    parsed.search = "";
    return NextResponse.json(
      { url: parsed.toString() },
      { status: 200, headers: { "Cache-Control": "no-store" } },
    );
  } catch {
    return NextResponse.json(
      { error: "Invalid engine API_URL." },
      { status: 500 },
    );
  }
}
