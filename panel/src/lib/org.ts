export const ORG_COOKIE = "lightr_org";

export const RESERVED_PATHS = new Set([
  "api",
  "audit",
  "backups",
  "blueprints",
  "brand",
  "callback",
  "connect",
  "databases",
  "domains",
  "firewall",
  "git",
  "jobs",
  "live",
  "login",
  "migration",
  "monitor",
  "nodes",
  "notify",
  "org",
  "overview",
  "projects",
  "security",
  "settings",
  "setup",
  "storage",
  "team",
  "workloads",
  "_next",
  "favicon.ico",
]);

/**
 * Extracts the org slug from a /<slug>/... pathname, ignoring reserved top-level routes.
 */
export function parseOrgSlug(pathname: string): string | null {
  const first = pathname.split("/").filter(Boolean)[0];
  if (!first || RESERVED_PATHS.has(first)) {
    return null;
  }
  return decodeURIComponent(first);
}

/**
 * Removes the leading /<slug> segment so active navigation matching works uniformly.
 */
export function stripOrgPrefix(pathname: string): string {
  const parts = pathname.split("/").filter(Boolean);
  const first = parts[0];
  if (!first || RESERVED_PATHS.has(first)) {
    return pathname === "/" ? "/overview" : pathname;
  }
  const rest = parts.slice(1);
  return rest.length > 0 ? `/${rest.join("/")}` : "/overview";
}

/**
 * Builds a clean org-scoped href (/<slug> for overview, /<slug>/<path> for subroutes).
 */
export function orgHref(slug: string | null | undefined, path: string): string {
  const clean = path.startsWith("/") ? path : `/${path}`;
  if (!slug) return clean;
  const encoded = encodeURIComponent(slug);
  if (clean === "/" || clean === "/overview") {
    return `/${encoded}`;
  }
  return `/${encoded}${clean}`;
}
