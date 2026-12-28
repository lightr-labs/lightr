import type { NextRequest } from "next/server";

function firstHeaderValue(raw: string | null): string {
  if (!raw) return "";
  return raw.split(",")[0]?.trim() ?? "";
}

function normalizeOrigin(raw: string): string {
  try {
    return new URL(raw).origin.toLowerCase();
  } catch {
    return raw.trim().toLowerCase().replace(/\/+$/, "");
  }
}

export function isHttpsRequest(request: NextRequest, panelUrl?: string): boolean {
  const fwdProto = firstHeaderValue(request.headers.get("x-forwarded-proto")).toLowerCase();
  if (fwdProto === "https") return true;
  if (fwdProto === "http") return false;
  if (request.nextUrl.protocol === "https:") return true;
  return Boolean(panelUrl?.toLowerCase().startsWith("https://"));
}

function isLoopbackHost(raw: string): boolean {
  const host = raw.split(":")[0]?.trim().toLowerCase() ?? "";
  return host === "" || host === "localhost" || host === "127.0.0.1" || host === "[::1]";
}

function isLoopbackOriginUrl(raw: string): boolean {
  try {
    return isLoopbackHost(new URL(raw).hostname);
  } catch {
    return isLoopbackHost(raw);
  }
}

/**
 * Resolves the real public origin seen by the browser behind Caddy / reverse proxies.
 * Uses X-Forwarded-Proto + X-Forwarded-Host, falling back to Host, PANEL_URL, or nextUrl.origin.
 */
export function getPublicOrigin(request: NextRequest, panelUrl?: string): string {
  const proto = isHttpsRequest(request, panelUrl) ? "https" : "http";
  const cleanPanel = panelUrl ? normalizeOrigin(panelUrl) : "";
  const panelIsPublic = Boolean(cleanPanel && !isLoopbackOriginUrl(cleanPanel));
  const fwdHost = firstHeaderValue(request.headers.get("x-forwarded-host"));
  if (fwdHost && !isLoopbackHost(fwdHost)) {
    return normalizeOrigin(`${proto}://${fwdHost}`);
  }
  const host = firstHeaderValue(request.headers.get("host"));
  if (host && !isLoopbackHost(host)) {
    return normalizeOrigin(`${proto}://${host}`);
  }
  if (panelIsPublic) {
    return cleanPanel;
  }
  if (fwdHost) {
    return normalizeOrigin(`${proto}://${fwdHost}`);
  }
  if (host) {
    return normalizeOrigin(`${proto}://${host}`);
  }
  if (cleanPanel) {
    return cleanPanel;
  }
  return normalizeOrigin(request.nextUrl.origin);
}

/**
 * Validates same-origin CSRF protection accurately behind reverse proxies (Caddy).
 * Allows the browser Origin when it matches the forwarded public origin, Host header origin,
 * configured PANEL_URL, or nextUrl.origin — while strictly blocking foreign cross-site origins.
 */
export function isSameOrigin(request: NextRequest, panelUrl?: string): boolean {
  if (
    request.method === "GET" ||
    request.method === "HEAD" ||
    request.method === "OPTIONS"
  ) {
    return true;
  }
  const originHeader = request.headers.get("origin");
  if (!originHeader) return true;
  const origin = normalizeOrigin(originHeader);

  const allowed = new Set<string>();
  allowed.add(normalizeOrigin(request.nextUrl.origin));
  if (panelUrl) {
    allowed.add(normalizeOrigin(panelUrl));
  }

  const fwdHost = firstHeaderValue(request.headers.get("x-forwarded-host"));
  const host = firstHeaderValue(request.headers.get("host"));
  const fwdProto = firstHeaderValue(request.headers.get("x-forwarded-proto")).toLowerCase();

  for (const h of [fwdHost, host]) {
    if (!h) continue;
    if (fwdProto === "https" || fwdProto === "http") {
      allowed.add(normalizeOrigin(`${fwdProto}://${h}`));
    }
    allowed.add(normalizeOrigin(`https://${h}`));
    allowed.add(normalizeOrigin(`http://${h}`));
  }

  return allowed.has(origin);
}
