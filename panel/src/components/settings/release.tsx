"use client";

import { CheckmarkCircle02Icon, Copy01Icon, RefreshIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { apiJson } from "@/lib/api/platform";

interface ReleaseManifest {
  version: string;
  channel: string;
  released_at: string;
  commit: string;
  min_upgrade_version?: string;
  tarball_url: string;
  sha256: string;
  size_bytes: number;
  highlights?: {
    added?: string[];
    fixed?: string[];
    security?: string[];
    notes?: string[];
  };
}

interface ManifestResp {
  current_version: string;
  channel: string;
  configured: boolean;
  base_url?: string;
  error?: string;
  manifest?: ReleaseManifest;
}

function formatBytes(bytes: number): string {
  if (!bytes || bytes <= 0) return "—";
  const mb = bytes / (1024 * 1024);
  return `${mb.toFixed(1)} MiB`;
}

export function ReleaseCard() {
  const [channel, setChannel] = useState<"stable" | "rc">("stable");
  const { data, isFetching, refetch } = useQuery<ManifestResp>({
    queryKey: ["release-manifest", channel],
    queryFn: () => apiJson<ManifestResp>(`/v1/release/manifest?channel=${channel}`),
    staleTime: 60_000,
  });

  const m = data?.manifest;
  const upgradeCmd = data?.base_url
    ? `RELEASE_BASE_URL="${data.base_url}" CHANNEL=${channel} bash install.sh`
    : `CHANNEL=${channel} bash install.sh`;

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="flex flex-wrap items-center justify-between gap-3 border-b py-3.5">
        <div>
          <CardTitle className="text-sm font-semibold">Release and updates</CardTitle>
          <CardDescription className="text-xs">
            Manual-only verified release bundles with SHA-256 checksums.
          </CardDescription>
        </div>
        <div className="flex items-center gap-2">
          <div className="flex items-center gap-0.5 rounded-md border bg-muted/40 p-0.5">
            {(["rc", "stable"] as const).map((ch) => (
              <button
                key={ch}
                type="button"
                onClick={() => setChannel(ch)}
                className={`rounded px-2 py-0.5 text-[11px] font-medium uppercase transition-colors ${
                  channel === ch
                    ? "bg-background text-foreground shadow-xs"
                    : "text-muted-foreground hover:text-foreground"
                }`}
              >
                {ch}
              </button>
            ))}
          </div>
          <Button
            size="sm"
            variant="outline"
            loading={isFetching}
            onClick={() => void refetch()}
          >
            <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Check
          </Button>
        </div>
      </CardHeader>

      <CardContent className="flex flex-col gap-3 py-4 text-xs">
        <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
          <div className="flex flex-col gap-0.5">
            <span className="text-muted-foreground">Installed</span>
            <span className="font-mono font-medium text-foreground">
              v{data?.current_version || "—"}
            </span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-muted-foreground">Latest ({channel})</span>
            <span className="font-mono font-medium text-foreground">
              {m ? `v${m.version}` : "—"}
            </span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-muted-foreground">Commit</span>
            <span className="font-mono text-foreground">
              {m?.commit ? m.commit.slice(0, 7) : "—"}
            </span>
          </div>
          <div className="flex flex-col gap-0.5">
            <span className="text-muted-foreground">Bundle size</span>
            <span className="font-mono tabular-nums text-foreground">
              {m ? formatBytes(m.size_bytes) : "—"}
            </span>
          </div>
        </div>

        {m && (
          <>
            <div className="flex flex-wrap items-center gap-2 border-t pt-3">
              <StateBadge state="active" label={m.channel.toUpperCase()} />
              <span className="inline-flex items-center gap-1 rounded border border-emerald-500/30 bg-emerald-500/10 px-2 py-0.5 font-mono text-[10.5px] text-emerald-700 dark:text-emerald-300">
                <HugeiconsIcon icon={CheckmarkCircle02Icon} className="size-3" strokeWidth={1.75} />
                SHA-256 verified manifest
              </span>
              {m.released_at && (
                <span className="font-mono text-[11px] text-muted-foreground">
                  {m.released_at.slice(0, 10)}
                </span>
              )}
              {m.min_upgrade_version && (
                <span className="text-[11px] text-muted-foreground">
                  Min upgrade: v{m.min_upgrade_version}
                </span>
              )}
            </div>

            {m.highlights && (
              <div className="grid grid-cols-1 gap-2 rounded-md border bg-muted/30 p-3 sm:grid-cols-2">
                {(["added", "fixed", "security", "notes"] as const).map((group) => {
                  const items = m.highlights?.[group];
                  if (!items || items.length === 0) return null;
                  return (
                    <div key={group} className="flex flex-col gap-1">
                      <span className="text-[10.5px] font-semibold uppercase tracking-wide text-muted-foreground">
                        {group}
                      </span>
                      <ul className="list-disc space-y-0.5 pl-4 text-[11px] text-foreground">
                        {items.map((item, idx) => (
                          <li key={idx}>{item}</li>
                        ))}
                      </ul>
                    </div>
                  );
                })}
              </div>
            )}
          </>
        )}

        {!data?.configured && (
          <div className="rounded-md border border-dashed px-3 py-2 text-[11px] text-muted-foreground">
            Configure <code className="font-mono">release_base_url</code> in <code className="font-mono">/etc/lightr/config.yaml</code> to fetch release manifests from your host (cPanel, R2, or GitHub Releases).
          </div>
        )}
        {data?.error && (
          <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-[11px] text-destructive">
            {data.error}
          </div>
        )}
      </CardContent>

      <CardFooter className="flex flex-wrap items-center justify-between gap-2 border-t py-3">
        <code className="min-w-0 flex-1 truncate rounded border bg-muted/40 px-2.5 py-1 font-mono text-[11px] text-foreground">
          {upgradeCmd}
        </code>
        <Button
          size="sm"
          variant="outline"
          onClick={() => {
            void navigator.clipboard.writeText(upgradeCmd);
            toast.success("Upgrade command copied.");
          }}
        >
          <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
          Copy upgrade cmd
        </Button>
      </CardFooter>
    </Card>
  );
}
