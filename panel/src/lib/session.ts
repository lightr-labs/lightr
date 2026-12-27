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
): Promise<T | null> {
  try {
    const { data } = await pooledJson<T>(`${baseUrl}${path}`, {
      bearer,
      timeoutMs: 3500,
    });
    return data;
  } catch {
    return null;
  }
}

export async function getSessionSnapshot(): Promise<SessionSnapshot> {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL || !env.API_KEY) {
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

  const jar = await cookies();
  const sessionToken = jar.get(SESSION_COOKIE)?.value?.trim() || "";
  const preferredOrgSlug = jar.get(ORG_COOKIE)?.value?.trim() || "";

  const [status, authStatus, capabilities, user, orgsRes] = await Promise.all([
    getEngineStatus(),
    fetchEngineJson<Schemas["AuthStatus"]>(env.API_URL, "/v1/auth/status"),
    fetchEngineJson<Schemas["AuthCapabilities"]>(env.API_URL, "/v1/auth/capabilities"),
    sessionToken
      ? fetchEngineJson<Schemas["PrincipalDTO"]>(env.API_URL, "/v1/auth/me", sessionToken)
      : Promise.resolve(null),
    sessionToken
      ? fetchEngineJson<{ orgs: Schemas["OrgDTO"][] }>(env.API_URL, "/v1/orgs", sessionToken)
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
    authStatus,
    capabilities,
    user: user && (user.id || user.role) ? user : null,
    orgs,
    activeOrg,
    authenticated: Boolean(user && (user.id || user.role)),
  };
}
