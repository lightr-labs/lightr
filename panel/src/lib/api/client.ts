import createClient from "openapi-fetch";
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
