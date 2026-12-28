import { NextResponse, type NextRequest } from "next/server";
import { z } from "zod";

import { getServerEnv } from "@/lib/env";
import { pooledRequest } from "@/lib/http";
import { getEngineStatus } from "@/lib/status";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

const probeSchema = z.object({
  apiUrl: z
    .string()
    .trim()
    .url("Enter a valid engine API URL (e.g. https://api.example.com)")
    .optional()
    .or(z.literal("")),
  frontendVersion: z.string().trim().optional(),
});

export async function GET() {
  const status = await getEngineStatus();
  return NextResponse.json(status, {
    headers: { "Cache-Control": "no-store" },
  });
}

export async function POST(request: NextRequest) {
  const rawBody = (await request.json().catch(() => ({}))) as unknown;
  const parsed = probeSchema.safeParse(rawBody);
  if (!parsed.success) {
    return NextResponse.json(
      { error: parsed.error.issues[0]?.message || "Invalid pairing payload." },
      { status: 400 },
    );
  }

  const { env } = getServerEnv();
  const customUrl = parsed.data.apiUrl
    ? parsed.data.apiUrl.replace(/\/+$/, "")
    : undefined;
  const targetUrl = customUrl || env.API_URL;

  if (!targetUrl) {
    return NextResponse.json(
      {
        reachable: false,
        authenticated: false,
        error: "No API_URL configured on the server or provided for probe.",
      },
      { status: 200, headers: { "Cache-Control": "no-store" } },
    );
  }

  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 5000);

  try {
    // Only forward server-side API_KEY to the configured API_URL (never to arbitrary user-entered URLs).
    const sameAsConfigured =
      Boolean(env.API_URL) &&
      targetUrl.toLowerCase() === env.API_URL!.toLowerCase();

    if (sameAsConfigured && env.API_KEY) {
      const panelVersion = parsed.data.frontendVersion || getPanelVersion();
      const [infoRes, hsRes] = await Promise.all([
        pooledRequest(`${targetUrl}/v1/system/info`, {
          method: "GET",
          headers: { Authorization: `Bearer ${env.API_KEY}`, Accept: "application/json" },
          signal: controller.signal,
          socketPath: env.internalSocket,
        }),
        pooledRequest(
          `${targetUrl}/v1/release/handshake?frontend_version=${encodeURIComponent(panelVersion)}`,
          {
            method: "GET",
            headers: { Authorization: `Bearer ${env.API_KEY}`, Accept: "application/json" },
            signal: controller.signal,
            socketPath: env.internalSocket,
          },
        ),
      ]);

      if (infoRes.status === 401 || infoRes.status === 403) {
        return NextResponse.json(
          {
            reachable: true,
            authenticated: false,
            error: "Engine reachable, but API_KEY was rejected.",
          },
          { status: 200, headers: { "Cache-Control": "no-store" } },
        );
      }

      if (infoRes.status >= 200 && infoRes.status < 300) {
        const info = await infoRes
          .json<{ version?: string; hostname?: string }>()
          .catch(() => null);
        const handshake =
          hsRes.status >= 200 && hsRes.status < 300
            ? await hsRes.json<unknown>().catch(() => undefined)
            : undefined;
        return NextResponse.json(
          {
            reachable: true,
            authenticated: true,
            engineVersion: info?.version,
            hostname: info?.hostname,
            handshake,
          },
          { status: 200, headers: { "Cache-Control": "no-store" } },
        );
      }

      return NextResponse.json(
        {
          reachable: false,
          authenticated: false,
          error: `Health check returned HTTP ${infoRes.status}.`,
        },
        { status: 200, headers: { "Cache-Control": "no-store" } },
      );
    }

    const healthRes = await pooledRequest(`${targetUrl}/healthz`, {
      method: "GET",
      signal: controller.signal,
    });
    if (healthRes.status < 200 || healthRes.status >= 300) {
      return NextResponse.json(
        {
          reachable: false,
          authenticated: false,
          error: `Health check returned HTTP ${healthRes.status}.`,
        },
        { status: 200, headers: { "Cache-Control": "no-store" } },
      );
    }

    return NextResponse.json(
      {
        reachable: true,
        authenticated: false,
        error: sameAsConfigured
          ? "API_KEY is missing in the server environment."
          : "Endpoint is reachable. Set API_URL and API_KEY in the server environment to pair.",
      },
      { status: 200, headers: { "Cache-Control": "no-store" } },
    );
  } catch (err) {
    return NextResponse.json(
      {
        reachable: false,
        authenticated: false,
        error:
          err instanceof Error && err.name === "AbortError"
            ? "Connection timed out after 5s."
            : "Could not reach engine API URL.",
      },
      { status: 200, headers: { "Cache-Control": "no-store" } },
    );
  } finally {
    clearTimeout(timer);
  }
}
