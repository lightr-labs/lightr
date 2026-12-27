import type { SessionSnapshot } from "@/lib/session";

export type TargetRoute = "/connect" | "/setup" | "/login" | "/overview";

/**
 * Resolves the canonical route for a given connection and session snapshot.
 * Prevents redirect loops and keeps unconfigured/uninitialized/unauthenticated states clean.
 */
export function resolveEntryRoute(snapshot: SessionSnapshot): TargetRoute {
  if (snapshot.status.state !== "connected") {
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
