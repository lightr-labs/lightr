import fs from "node:fs";
import { z } from "zod";

const emptyToUndefined = (val: unknown) =>
  typeof val === "string" && val.trim() === "" ? undefined : val;

const normalizedUrl = z.preprocess(
  emptyToUndefined,
  z
    .string()
    .url()
    .transform((u) => u.replace(/\/+$/, ""))
    .optional(),
);

const serverEnvSchema = z.object({
  PANEL_URL: normalizedUrl,
  API_URL: normalizedUrl,
  API_KEY: z.preprocess(emptyToUndefined, z.string().min(1).optional()),
  LIGHTR_INTERNAL_SOCKET: z.preprocess(emptyToUndefined, z.string().min(1).optional()),
});

export type ServerEnv = z.infer<typeof serverEnvSchema> & {
  internalSocket?: string;
};

export interface ServerEnvCheck {
  env: ServerEnv;
  missing: Array<"PANEL_URL" | "API_URL" | "API_KEY">;
  issues: string[];
  configured: boolean;
}

const DEFAULT_INTERNAL_SOCKET = "/run/lightr/internal.sock";

function assertServerSide() {
  if (typeof window !== "undefined") {
    throw new Error("getServerEnv() must only be called on the server.");
  }
}

function detectInternalSocket(explicit?: string): string | undefined {
  const candidate = explicit || DEFAULT_INTERNAL_SOCKET;
  try {
    if (fs.existsSync(/*turbopackIgnore: true*/ candidate)) {
      return candidate;
    }
  } catch {
    // Ignore permission errors and fall back to HTTP loopback.
  }
  return undefined;
}

/**
 * Resolves unified appliance transport strictly on the server:
 * 1. Keyless host-local Unix domain socket (/run/lightr/internal.sock) when present.
 * 2. Loopback API_URL fallback (defaulting to http://127.0.0.1:9090 in dev mode).
 * Zero API_KEY is required for internal panel-to-engine communication.
 */
export function getServerEnv(): ServerEnvCheck {
  assertServerSide();

  const raw = {
    PANEL_URL: process.env.PANEL_URL,
    API_URL: process.env.API_URL,
    API_KEY: process.env.API_KEY,
    LIGHTR_INTERNAL_SOCKET: process.env.LIGHTR_INTERNAL_SOCKET,
  };

  const parsed = serverEnvSchema.safeParse(raw);
  if (!parsed.success) {
    const issues = parsed.error.issues.map((i) => {
      const key = i.path.join(".") || "env";
      return `${key}: ${i.message}`;
    });
    return {
      env: {},
      missing: [],
      issues,
      configured: false,
    };
  }

  const internalSocket = detectInternalSocket(parsed.data.LIGHTR_INTERNAL_SOCKET);
  const effectiveApiUrl = parsed.data.API_URL || "http://127.0.0.1:9090";

  const missing: Array<"PANEL_URL" | "API_URL" | "API_KEY"> = [];
  if (!parsed.data.PANEL_URL) missing.push("PANEL_URL");
  if (!parsed.data.API_URL && !internalSocket) missing.push("API_URL");
  if (!parsed.data.API_KEY && !internalSocket) missing.push("API_KEY");

  return {
    env: {
      ...parsed.data,
      API_URL: effectiveApiUrl,
      internalSocket,
    },
    missing,
    issues: [],
    configured: Boolean(internalSocket || effectiveApiUrl),
  };
}
