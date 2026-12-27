"use client";

import { cn } from "@/lib/utils";

const DB_LABELS: Record<string, string> = {
  postgres: "PostgreSQL",
  pgvector: "pgvector",
  mysql: "MySQL",
  mariadb: "MariaDB",
  redis: "Redis",
  valkey: "Valkey",
  mongo: "MongoDB",
  clickhouse: "ClickHouse",
};

const KNOWN_DB_LOGOS = new Set([
  "postgres",
  "pgvector",
  "mysql",
  "mariadb",
  "redis",
  "valkey",
  "mongo",
  "clickhouse",
]);

const KNOWN_STORAGE_LOGOS = new Set([
  "r2",
  "s3",
  "local",
  "cloudflare",
]);

const KNOWN_PROVIDER_LOGOS = new Set([
  "github",
  "gitlab",
  "bitbucket",
  "gitea",
  "google",
  "oidc",
  "cloudflare",
  "r2",
  "s3",
  "local",
]);

const KNOWN_RUNTIME_LOGOS = new Set([
  "auto",
  "docker",
  "dockerfile",
  "nodejs",
  "go",
  "python",
  "static",
  "nixpacks",
  "buildpacks",
  "railpack",
  "template",
]);

const INVERT_IN_DARK = new Set(["github", "railpack", "auto"]);

function LogoBox({
  src,
  alt,
  size = "sm",
  invertDark = false,
  className,
}: {
  src: string;
  alt: string;
  size?: "xs" | "sm" | "md";
  invertDark?: boolean;
  className?: string;
}) {
  const boxDims =
    size === "xs"
      ? "size-5 rounded p-0.5"
      : size === "md"
        ? "size-8 rounded-md p-1.5"
        : "size-6 rounded-md p-1";

  return (
    <span
      title={alt}
      className={cn(
        "inline-flex shrink-0 items-center justify-center border border-border/70 bg-white dark:bg-neutral-900/90",
        boxDims,
        className,
      )}
    >
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img
        src={src}
        alt={alt}
        className={cn(
          "size-full object-contain",
          invertDark && "dark:invert",
        )}
      />
    </span>
  );
}

export function DatabaseMark({
  engine,
  size = "sm",
  className,
}: {
  engine: string;
  size?: "xs" | "sm" | "md";
  className?: string;
}) {
  const key = engine.toLowerCase();
  const logoKey = KNOWN_DB_LOGOS.has(key) ? key : "docker";
  const label = DB_LABELS[key] ?? engine;
  return (
    <LogoBox
      src={`/logos/${logoKey}.svg`}
      alt={label}
      size={size}
      className={className}
    />
  );
}

export function StorageMark({
  driver,
  size = "sm",
  className,
}: {
  driver: string;
  size?: "xs" | "sm" | "md";
  className?: string;
}) {
  const raw = driver.toLowerCase();
  const logoKey =
    raw === "cloudflare-r2" || raw === "r2"
      ? "r2"
      : raw === "aws-s3" || raw === "s3" || raw === "remote"
        ? "s3"
        : raw === "cloudflare"
          ? "cloudflare"
          : KNOWN_STORAGE_LOGOS.has(raw)
            ? raw
            : "local";
  const label =
    logoKey === "r2"
      ? "Cloudflare R2"
      : logoKey === "s3"
        ? "Amazon S3"
        : logoKey === "cloudflare"
          ? "Cloudflare"
          : "Local storage";
  return (
    <LogoBox
      src={`/logos/${logoKey}.svg`}
      alt={label}
      size={size}
      className={className}
    />
  );
}

export function ProviderMark({
  provider,
  size = "sm",
  className,
}: {
  provider: string;
  size?: "xs" | "sm" | "md";
  className?: string;
}) {
  const raw = provider.toLowerCase();
  const logoKey = KNOWN_PROVIDER_LOGOS.has(raw) ? raw : "oidc";
  return (
    <LogoBox
      src={`/logos/${logoKey}.svg`}
      alt={provider}
      size={size}
      invertDark={INVERT_IN_DARK.has(logoKey)}
      className={className}
    />
  );
}

export function RuntimeMark({
  runtime,
  size = "sm",
  className,
}: {
  runtime: string;
  size?: "xs" | "sm" | "md";
  className?: string;
}) {
  const raw = runtime.toLowerCase();
  const logoKey =
    raw === "image"
      ? "docker"
      : raw === "node"
        ? "nodejs"
        : KNOWN_RUNTIME_LOGOS.has(raw)
          ? raw
          : "auto";
  return (
    <LogoBox
      src={`/logos/${logoKey}.svg`}
      alt={runtime}
      size={size}
      invertDark={INVERT_IN_DARK.has(logoKey)}
      className={className}
    />
  );
}

export function formatDbVersion(
  engine: string,
  tag: string,
  defaultTag?: string,
): { title: string; meta: string; isDefault: boolean } {
  const name = DB_LABELS[engine.toLowerCase()] ?? engine;
  const match = tag.match(/^(?:pg)?(\d+(?:\.\d+)?)/);
  const major = match?.[1] ?? tag;
  const isDefault = Boolean(defaultTag && tag === defaultTag);
  return {
    title: `${name} ${major}`,
    meta: tag,
    isDefault,
  };
}
