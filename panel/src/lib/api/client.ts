import createClient from "openapi-fetch";
import { getServerEnv } from "@/lib/env";
import type { paths } from "./schema";

/**
 * Browser-safe typed client routed strictly through /api/engine.
 * API_KEY is never present in client JavaScript or browser requests.
 */
export const engineClient = createClient<paths>({
  baseUrl: "/api/engine",
  credentials: "same-origin",
});

export function createBrowserEngineClient() {
  return engineClient;
}

/**
 * Server-only authenticated client forwarding API_KEY directly to API_URL.
 */
export function createServerEngineClient(bearerToken?: string) {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL) {
    throw new Error("Server engine API_URL is not configured.");
  }
  const token = bearerToken || env.API_KEY;
  if (!token) {
    throw new Error("Server engine credentials (API_KEY) are not configured.");
  }
  return createClient<paths>({
    baseUrl: env.API_URL,
    headers: {
      Authorization: `Bearer ${token}`,
    },
  });
}
