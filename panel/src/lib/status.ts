import { getServerEnv } from "@/lib/env";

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

  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 4000);

  try {
    const healthRes = await fetch(`${check.env.API_URL}/healthz`, {
      method: "GET",
      cache: "no-store",
      signal: controller.signal,
    });

    if (!healthRes.ok) {
      return {
        ...base,
        state: "unreachable",
        reason: `Engine health check returned HTTP ${healthRes.status}.`,
      };
    }

    const infoRes = await fetch(`${check.env.API_URL}/v1/system/info`, {
      method: "GET",
      headers: {
        Authorization: `Bearer ${check.env.API_KEY}`,
        Accept: "application/json",
      },
      cache: "no-store",
      signal: controller.signal,
    });

    if (infoRes.status === 401 || infoRes.status === 403) {
      return {
        ...base,
        state: "unreachable",
        authenticated: false,
        reason: "Engine is reachable, but API_KEY was rejected.",
      };
    }

    if (!infoRes.ok) {
      return {
        ...base,
        state: "connected",
        authenticated: true,
        reason: `Engine reachable (info HTTP ${infoRes.status}).`,
      };
    }

    const info = (await infoRes.json()) as {
      version?: string;
      uptime_sec?: number;
    };

    return {
      ...base,
      state: "connected",
      authenticated: true,
      engineVersion:
        typeof info.version === "string" ? info.version : undefined,
      uptimeSec:
        typeof info.uptime_sec === "number" ? info.uptime_sec : undefined,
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
  } finally {
    clearTimeout(timeout);
  }
}
