import { orgHref } from "@/lib/org";
import type { SessionSnapshot } from "@/lib/session";

export type TargetRoute = "/connect" | "/setup" | "/login" | "/overview";

/**
 * Resolves the canonical route for a given connection and session snapshot.
 * Prevents redirect loops and keeps unconfigured/uninitialized/unauthenticated states clean.
 */
export function resolveEntryRoute(snapshot: SessionSnapshot): TargetRoute {
  if (snapshot.status.state !== "connected" || snapshot.hostnameConfigured === false) {
    return "/connect";
  }
  if (snapshot.initialized === false) {
    return "/setup";
  }
  if (!snapshot.authenticated) {
    return "/login";
  }
  return "/overview";
}

/**
 * Resolves a legacy top-level route to its canonical /<slug>/... URL when available.
 */
export function resolveOrgPath(snapshot: SessionSnapshot, path: string): string {
  const entry = resolveEntryRoute(snapshot);
  if (entry !== "/overview") {
    return entry;
  }
  const slug = snapshot.activeOrg?.slug ?? snapshot.orgs[0]?.slug ?? null;
  return orgHref(slug, path);
}
