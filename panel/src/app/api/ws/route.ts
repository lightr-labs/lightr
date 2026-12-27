import { NextResponse, type NextRequest } from "next/server";

import { getServerEnv } from "@/lib/env";
import { SESSION_COOKIE } from "@/lib/session";

export const dynamic = "force-dynamic";

type WsKind = "exec" | "console" | "node";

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

  const kind = request.nextUrl.searchParams.get("kind") as WsKind | null;
  const serviceId = request.nextUrl.searchParams.get("service_id")?.trim() ?? "";
  const nodeId = request.nextUrl.searchParams.get("node_id")?.trim() ?? "local";

  if (kind !== "exec" && kind !== "console" && kind !== "node") {
    return NextResponse.json(
      { error: "Valid kind required (exec, console, node)." },
      { status: 400 },
    );
  }

  if ((kind === "exec" || kind === "console") && !/^[a-f0-9]{16}$/.test(serviceId)) {
    return NextResponse.json(
      { error: "Valid service_id required." },
      { status: 400 },
    );
  }

  try {
    const apiBase = env.API_URL.replace(/\/+$/, "");
    const ticketRes = await fetch(`${apiBase}/v1/auth/ws-ticket`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        Authorization: `Bearer ${sessionToken}`,
      },
      body: JSON.stringify(
        kind === "node"
          ? { kind, node_id: nodeId }
          : { kind, service_id: serviceId },
      ),
      cache: "no-store",
    });

    if (!ticketRes.ok) {
      const text = await ticketRes.text().catch(() => "");
      let msg = `Engine returned HTTP ${ticketRes.status} requesting terminal ticket.`;
      try {
        const errBody = JSON.parse(text) as { error?: string } | null;
        if (errBody?.error) msg = errBody.error;
      } catch {
        if (text.trim()) msg = text.trim();
      }
      return NextResponse.json({ error: msg }, { status: ticketRes.status });
    }

    const payload = (await ticketRes.json().catch(() => null)) as
      | { ticket?: string }
      | null;
    const ticket = payload?.ticket?.trim() ?? "";
    if (!ticket) {
      return NextResponse.json(
        { error: "Engine did not return a terminal ticket." },
        { status: 502 },
      );
    }

    const parsed = new URL(env.API_URL);
    parsed.protocol = parsed.protocol === "https:" ? "wss:" : "ws:";
    const base = parsed.pathname.replace(/\/+$/, "");
    parsed.pathname =
      kind === "node"
        ? `${base}/v1/nodes/${encodeURIComponent(nodeId)}/exec`
        : `${base}/v1/services/${encodeURIComponent(serviceId)}/${kind}`;
    parsed.search = `?ticket=${encodeURIComponent(ticket)}`;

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
