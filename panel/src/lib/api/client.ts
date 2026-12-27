import createClient from "openapi-fetch";
import { getServerEnv } from "@/lib/env";
import type { paths } from "./schema";

/**
 * Browser-safe API client targeting the local server-side BFF proxy.
 * Never receives or transmits API_KEY in client JavaScript.
 */
export function createBrowserEngineClient() {
  return createClient<paths>({
    baseUrl: "/api/engine",
    credentials: "same-origin",
  });
}

/**
 * Server-only authenticated client forwarding API_KEY directly to the engine.
 */
export function createServerEngineClient() {
  const { env, issues } = getServerEnv();
  if (issues.length > 0 || !env.API_URL || !env.API_KEY) {
    throw new Error("Server engine credentials (API_URL, API_KEY) are not configured.");
  }
  return createClient<paths>({
    baseUrl: env.API_URL,
    headers: {
      Authorization: `Bearer ${env.API_KEY}`,
    },
  });
}
