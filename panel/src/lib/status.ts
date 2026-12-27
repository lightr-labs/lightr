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
  const base: EngineStatus = {
    state: "unconfigured",
    panelUrlSet: Boolean(check.env.PANEL_URL),
    apiUrlSet: Boolean(check.env.API_URL),
    apiKeySet: Boolean(check.env.API_KEY),
    missing: check.missing,
    issues: check.issues,
    engineHost: safeHost(check.env.API_URL),
    authenticated: false,
    checkedAt,
  };

  if (check.issues.length > 0) {
    return {
      ...base,
      reason: "Invalid server environment configuration.",
    };
  }

  if (!check.env.API_URL || !check.env.API_KEY) {
    return {
      ...base,
      reason: "Set API_URL and API_KEY in the panel server environment.",
    };
  }

  try {
    const { status: infoStatus, data: info } = await pooledJson<{
      version?: string;
      uptime_sec?: number;
    }>(`${check.env.API_URL}/v1/system/info`, {
      bearer: check.env.API_KEY,
      timeoutMs: 4000,
    });

    if (infoStatus === 401 || infoStatus === 403) {
      return {
        ...base,
        state: "unreachable",
        authenticated: false,
        reason: "Engine is reachable, but API_KEY was rejected.",
      };
    }

    if (infoStatus >= 200 && infoStatus < 300) {
      return {
        ...base,
        state: "connected",
        authenticated: true,
        engineVersion:
          typeof info?.version === "string" ? info.version : undefined,
        uptimeSec:
          typeof info?.uptime_sec === "number" ? info.uptime_sec : undefined,
      };
    }

    const { status: healthStatus } = await pooledJson(`${check.env.API_URL}/healthz`, {
      timeoutMs: 3000,
    });

    if (healthStatus < 200 || healthStatus >= 300) {
      return {
        ...base,
        state: "unreachable",
        reason: `Engine health check returned HTTP ${healthStatus}.`,
      };
    }

    return {
      ...base,
      state: "connected",
      authenticated: true,
      reason: `Engine reachable (info HTTP ${infoStatus}).`,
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
