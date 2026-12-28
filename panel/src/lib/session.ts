import { cookies } from "next/headers";

import type { components } from "@/lib/api/schema";
import { getServerEnv } from "@/lib/env";
import { pooledJson } from "@/lib/http";
import { ORG_COOKIE } from "@/lib/org";
import { getEngineStatus, type EngineStatus } from "@/lib/status";

export const SESSION_COOKIE = "lightr_session";

type Schemas = components["schemas"];

export interface SessionSnapshot {
  status: EngineStatus;
  initialized: boolean | null;
  hostnameConfigured?: boolean;
  configuredHostname?: string;
  authStatus: Schemas["AuthStatus"] | null;
  capabilities: Schemas["AuthCapabilities"] | null;
  user: Schemas["PrincipalDTO"] | null;
  orgs: Schemas["OrgDTO"][];
  activeOrg: Schemas["OrgDTO"] | null;
  authenticated: boolean;
}

async function fetchEngineJson<T>(
  baseUrl: string,
  path: string,
  bearer?: string,
  socketPath?: string,
): Promise<T | null> {
  try {
    const { status, data } = await pooledJson<T>(`${baseUrl}${path}`, {
      bearer,
      timeoutMs: 3500,
      socketPath,
    });
    if (status < 200 || status >= 300) return null;
    return data;
  } catch {
    return null;
  }
}

export async function getSessionSnapshot(): Promise<SessionSnapshot> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || (!env.internalSocket && !env.API_URL)) {
    const status = await getEngineStatus();
    return {
      status,
      initialized: null,
      authStatus: null,
      capabilities: null,
      user: null,
      orgs: [],
      activeOrg: null,
      authenticated: false,
    };
  }

  const baseUrl = env.API_URL || "http://127.0.0.1:9090";
  const jar = await cookies();
  const sessionToken = jar.get(SESSION_COOKIE)?.value?.trim() || "";
  const preferredOrgSlug = jar.get(ORG_COOKIE)?.value?.trim() || "";

  const [status, hostRes, authStatus, capabilities, user, orgsRes] = await Promise.all([
    getEngineStatus(),
    fetchEngineJson<{ configured?: boolean; hostname?: string }>(
      baseUrl,
      "/v1/system/hostname",
      sessionToken || undefined,
      env.internalSocket,
    ),
    fetchEngineJson<Schemas["AuthStatus"]>(
      baseUrl,
      "/v1/auth/status",
      undefined,
      env.internalSocket,
    ),
    fetchEngineJson<Schemas["AuthCapabilities"]>(
      baseUrl,
      "/v1/auth/capabilities",
      undefined,
      env.internalSocket,
    ),
    sessionToken
      ? fetchEngineJson<Schemas["PrincipalDTO"]>(
          baseUrl,
          "/v1/auth/me",
          sessionToken,
          env.internalSocket,
        )
      : Promise.resolve(null),
    sessionToken
      ? fetchEngineJson<{ orgs: Schemas["OrgDTO"][] }>(
          baseUrl,
          "/v1/orgs",
          sessionToken,
          env.internalSocket,
        )
      : Promise.resolve(null),
  ]);

  const orgs = orgsRes?.orgs ?? [];
  const activeOrg =
    orgs.find((o) => o.slug === preferredOrgSlug || o.id === preferredOrgSlug) ??
    orgs[0] ??
    null;

  return {
    status,
    initialized: authStatus ? authStatus.initialized : null,
    hostnameConfigured: hostRes ? Boolean(hostRes.configured) : undefined,
    configuredHostname: hostRes?.hostname || undefined,
    authStatus,
    capabilities,
    user: user && (user.id || user.role) ? user : null,
    orgs,
    activeOrg,
    authenticated: Boolean(user && (user.id || user.role)),
  };
}
