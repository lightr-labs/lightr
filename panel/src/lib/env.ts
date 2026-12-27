import { z } from "zod";

const emptyToUndefined = (val: unknown) =>
  typeof val === "string" && val.trim() === "" ? undefined : val;

const publicEnvSchema = z.object({
  NEXT_PUBLIC_APP_NAME: z.preprocess(
    emptyToUndefined,
    z.string().min(1).default("lightr"),
  ),
  NEXT_PUBLIC_DEFAULT_ENGINE_URL: z.preprocess(
    emptyToUndefined,
    z
      .string()
      .url("NEXT_PUBLIC_DEFAULT_ENGINE_URL must be a valid URL")
      .optional(),
  ),
  NEXT_PUBLIC_PANEL_VERSION: z.preprocess(
    emptyToUndefined,
    z.string().min(1).default("0.0.0-dev"),
  ),
});

const serverEnvSchema = publicEnvSchema.extend({
  PANEL_MODE: z.preprocess(
    emptyToUndefined,
    z.enum(["decoupled", "single-engine"]).default("decoupled"),
  ),
});

export type PublicEnv = z.infer<typeof publicEnvSchema>;
export type ServerEnv = z.infer<typeof serverEnvSchema>;

export function getPublicEnv(): PublicEnv {
  return publicEnvSchema.parse({
    NEXT_PUBLIC_APP_NAME: process.env.NEXT_PUBLIC_APP_NAME,
    NEXT_PUBLIC_DEFAULT_ENGINE_URL: process.env.NEXT_PUBLIC_DEFAULT_ENGINE_URL,
    NEXT_PUBLIC_PANEL_VERSION: process.env.NEXT_PUBLIC_PANEL_VERSION,
  });
}

export function getServerEnv(): ServerEnv {
  return serverEnvSchema.parse({
    NEXT_PUBLIC_APP_NAME: process.env.NEXT_PUBLIC_APP_NAME,
    NEXT_PUBLIC_DEFAULT_ENGINE_URL: process.env.NEXT_PUBLIC_DEFAULT_ENGINE_URL,
    NEXT_PUBLIC_PANEL_VERSION: process.env.NEXT_PUBLIC_PANEL_VERSION,
    PANEL_MODE: process.env.PANEL_MODE,
  });
}
