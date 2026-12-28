import { getServerEnv } from "@/lib/env";
import { pooledJson } from "@/lib/http";

export type EngineConnectionState =
  | "connected"
  | "unconfigured"
  | "unreachable";

export interface EngineStatus {
  state: EngineConnectionState;
  panelUrlSet: boolean;
  apiUrlSet: boolean;
  apiKeySet: boolean;
  internalSocket?: boolean;
  missing: Array<"PANEL_URL" | "API_URL" | "API_KEY">;
  issues: string[];
  engineHost?: string;
  engineVersion?: string;
  uptimeSec?: number;
  authenticated: boolean;
  reason?: string;
  checkedAt: string;
}

function safeHost(rawUrl: string | undefined): string | undefined {
  if (!rawUrl) return undefined;
  try {
    return new URL(rawUrl).host;
  } catch {
    return undefined;
  }
}

export async function getEngineStatus(): Promise<EngineStatus> {
  const checkedAt = new Date().toISOString();
  const check = getServerEnv();
  const apiBase = check.env.API_URL || "http://127.0.0.1:9090";
  const base: EngineStatus = {
    state: "unconfigured",
    panelUrlSet: Boolean(check.env.PANEL_URL),
    apiUrlSet: Boolean(check.env.API_URL),
    apiKeySet: Boolean(check.env.API_KEY),
    internalSocket: Boolean(check.env.internalSocket),
    missing: check.missing,
    issues: check.issues,
    engineHost: check.env.internalSocket ? "unix:/run/lightr/internal.sock" : safeHost(apiBase),
    authenticated: false,
    checkedAt,
  };

  if (check.issues.length > 0) {
    return {
      ...base,
      reason: "Invalid server environment configuration.",
    };
  }

  try {
    const { status: healthStatus } = await pooledJson(`${apiBase}/healthz`, {
      timeoutMs: 3000,
      socketPath: check.env.internalSocket,
    });

    if (healthStatus < 200 || healthStatus >= 300) {
      return {
        ...base,
        state: "unreachable",
        reason: `Engine health check returned HTTP ${healthStatus}.`,
      };
    }

    let engineVersion: string | undefined;
    let uptimeSec: number | undefined;
    if (check.env.API_KEY) {
      try {
        const { status: infoStatus, data: info } = await pooledJson<{
          version?: string;
          uptime_sec?: number;
        }>(`${apiBase}/v1/system/info`, {
          bearer: check.env.API_KEY,
          timeoutMs: 3000,
          socketPath: check.env.internalSocket,
        });
        if (infoStatus >= 200 && infoStatus < 300) {
          engineVersion = typeof info?.version === "string" ? info.version : undefined;
          uptimeSec = typeof info?.uptime_sec === "number" ? info.uptime_sec : undefined;
        }
      } catch {
        // Keyless appliance mode still reports connected via /healthz.
      }
    }

    return {
      ...base,
      state: "connected",
      authenticated: true,
      engineVersion,
      uptimeSec,
    };
  } catch (err) {
    const message =
      err instanceof Error && err.name === "AbortError"
        ? "Engine health check timed out."
        : "Engine endpoint is unreachable from the panel server.";
    return {
      ...base,
      state: "unreachable",
      reason: message,
    };
  }
}
