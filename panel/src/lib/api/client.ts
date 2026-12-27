import createClient from "openapi-fetch";
import type { paths } from "./schema";

export interface EngineClientOptions {
  baseUrl: string;
  token?: string;
}

export function createEngineClient({ baseUrl, token }: EngineClientOptions) {
  const normalized = baseUrl.replace(/\/+$/, "");
  return createClient<paths>({
    baseUrl: normalized,
    credentials: "include",
    headers: token ? { Authorization: `Bearer ${token}` } : undefined,
  });
}
