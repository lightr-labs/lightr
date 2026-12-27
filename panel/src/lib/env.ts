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
});

export type ServerEnv = z.infer<typeof serverEnvSchema>;

export interface ServerEnvCheck {
  env: ServerEnv;
  missing: Array<"PANEL_URL" | "API_URL" | "API_KEY">;
  issues: string[];
  configured: boolean;
}

function assertServerSide() {
  if (typeof window !== "undefined") {
    throw new Error("getServerEnv() must only be called on the server.");
  }
}

/**
 * Reads and validates PANEL_URL, API_URL, and API_KEY strictly on the server.
 * Gracefully reports missing keys during build time without crashing static compilation.
 */
export function getServerEnv(): ServerEnvCheck {
  assertServerSide();

  const raw = {
    PANEL_URL: process.env.PANEL_URL,
    API_URL: process.env.API_URL,
    API_KEY: process.env.API_KEY,
  };

  const parsed = serverEnvSchema.safeParse(raw);
  if (!parsed.success) {
    const issues = parsed.error.issues.map((i) => {
      const key = i.path.join(".") || "env";
      return `${key}: ${i.message}`;
    });
    return {
      env: {},
      missing: [
        ...(raw.PANEL_URL?.trim() ? [] : (["PANEL_URL"] as const)),
        ...(raw.API_URL?.trim() ? [] : (["API_URL"] as const)),
        ...(raw.API_KEY?.trim() ? [] : (["API_KEY"] as const)),
      ],
      issues,
      configured: false,
    };
  }

  const missing: Array<"PANEL_URL" | "API_URL" | "API_KEY"> = [];
  if (!parsed.data.PANEL_URL) missing.push("PANEL_URL");
  if (!parsed.data.API_URL) missing.push("API_URL");
  if (!parsed.data.API_KEY) missing.push("API_KEY");

  return {
    env: parsed.data,
    missing,
    issues: [],
    configured: Boolean(parsed.data.API_URL && parsed.data.API_KEY),
  };
}
