import { cookies } from "next/headers";

import type { components } from "@/lib/api/schema";
import { getServerEnv } from "@/lib/env";
import { getEngineStatus, type EngineStatus } from "@/lib/status";

export const SESSION_COOKIE = "lightr_session";

type Schemas = components["schemas"];

export interface SessionSnapshot {
  status: EngineStatus;
  initialized: boolean | null;
  authStatus: Schemas["AuthStatus"] | null;
  capabilities: Schemas["AuthCapabilities"] | null;
  user: Schemas["PrincipalDTO"] | null;
  authenticated: boolean;
}

async function fetchEngineJson<T>(
  baseUrl: string,
  path: string,
  bearer?: string,
): Promise<T | null> {
  const controller = new AbortController();
  const timeout = setTimeout(() => controller.abort(), 3500);
  try {
    const res = await fetch(`${baseUrl}${path}`, {
      method: "GET",
      headers: bearer
        ? { Authorization: `Bearer ${bearer}`, Accept: "application/json" }
        : { Accept: "application/json" },
      cache: "no-store",
      signal: controller.signal,
    });
    if (!res.ok) return null;
    return (await res.json()) as T;
  } catch {
    return null;
  } finally {
    clearTimeout(timeout);
  }
}

export async function getSessionSnapshot(): Promise<SessionSnapshot> {
  const status = await getEngineStatus();
  const { env } = getServerEnv();
  if (!env.API_URL || status.state === "unconfigured") {
    return {
      status,
      initialized: null,
      authStatus: null,
      capabilities: null,
      user: null,
      authenticated: false,
    };
  }

  const jar = await cookies();
  const sessionToken = jar.get(SESSION_COOKIE)?.value?.trim() || "";

  const [authStatus, capabilities, user] = await Promise.all([
    fetchEngineJson<Schemas["AuthStatus"]>(env.API_URL, "/v1/auth/status"),
    fetchEngineJson<Schemas["AuthCapabilities"]>(env.API_URL, "/v1/auth/capabilities"),
    sessionToken
      ? fetchEngineJson<Schemas["PrincipalDTO"]>(env.API_URL, "/v1/auth/me", sessionToken)
      : Promise.resolve(null),
  ]);

  return {
    status,
    initialized: authStatus ? authStatus.initialized : null,
    authStatus,
    capabilities,
    user: user && (user.id || user.role) ? user : null,
    authenticated: Boolean(user && (user.id || user.role)),
  };
}
