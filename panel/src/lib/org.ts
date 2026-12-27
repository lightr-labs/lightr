export const ORG_COOKIE = "lightr_org";

/**
 * Extracts the org slug from an /org/<slug>/... pathname, if present.
 */
export function parseOrgSlug(pathname: string): string | null {
  const match = pathname.match(/^\/org\/([^/]+)(?:\/|$)/);
  return match?.[1] ? decodeURIComponent(match[1]) : null;
}

/**
 * Removes the /org/<slug> prefix so active navigation matching works uniformly.
 */
export function stripOrgPrefix(pathname: string): string {
  const stripped = pathname.replace(/^\/org\/[^/]+/, "");
  return stripped.length > 0 ? stripped : "/overview";
}

/**
 * Builds an org-scoped href when an org slug is available.
 */
export function orgHref(slug: string | null | undefined, path: string): string {
  const clean = path.startsWith("/") ? path : `/${path}`;
  if (!slug) return clean;
  return `/org/${encodeURIComponent(slug)}${clean}`;
}
