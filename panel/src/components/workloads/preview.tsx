"use client";

import {
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
  PlayIcon,
  Rocket01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useMemo } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useAssignMagicDomain, usePreviewDomain } from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];
type Service = components["schemas"]["ServiceDTO"];

export function WorkloadPreview({
  serviceId,
  service,
  domains,
  onDeploy,
  deployPending,
  onStart,
  startPending,
}: {
  serviceId: string;
  service?: Service;
  domains: Domain[];
  onDeploy?: () => void;
  deployPending?: boolean;
  onStart?: () => void;
  startPending?: boolean;
}) {
  const { href } = useOrgContext();
  const magic = useAssignMagicDomain();
  const { data: wildcardCfg } = usePreviewDomain();

  // Strictly keep preview URLs separate from production custom domains.
  const previews = useMemo(
    () => domains.filter((d) => d.kind === "preview"),
    [domains],
  );
  const activePreview = useMemo(
    () => previews[previews.length - 1] ?? null,
    [previews],
  );
  const wildcardConfigured = Boolean(wildcardCfg?.wildcard_domain?.trim());

  const state = (service?.state || "stopped").toLowerCase();
  const isRunning = state === "running" || state === "redeploying";
  const isBuilding = state === "building" || state === "deploying" || state === "queued";

  return (
    <div className="flex flex-col gap-4">
      {!activePreview && !wildcardConfigured && (
        <Card className="gap-0 border-dashed py-0">
          <CardHeader className="flex flex-wrap items-center justify-between gap-3 py-4">
            <div>
              <CardTitle className="text-sm font-semibold">No wildcard preview domain configured</CardTitle>
              <CardDescription className="text-xs">
                Production custom domains are never used as preview URLs. Configure a wildcard preview domain (e.g. *.preview.example.com) so every build gets a private preview URL automatically.
              </CardDescription>
            </div>
            <Button size="sm" asChild>
              <Link href={href("/domains/preview")}>Configure wildcard domain</Link>
            </Button>
          </CardHeader>
        </Card>
      )}

      <Card className="gap-0 py-0">
        <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
          <div>
            <CardTitle className="text-sm font-semibold">Authenticated previews</CardTitle>
            <CardDescription className="text-xs">
              Private preview URLs rotate on every build, block search indexing, and require an active session.
            </CardDescription>
          </div>
          <div className="flex items-center gap-2">
            {!isRunning && !isBuilding && onStart && state !== "failed" && (
              <Button size="sm" variant="outline" loading={startPending} onClick={onStart}>
                <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Start
              </Button>
            )}
            {!isRunning && !isBuilding && onDeploy && (
              <Button size="sm" variant="outline" loading={deployPending} onClick={onDeploy}>
                <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Deploy
              </Button>
            )}
            <Button
              size="sm"
              loading={magic.isPending}
              disabled={!wildcardConfigured}
              onClick={() => {
                void magic
                  .mutateAsync(serviceId)
                  .then((d) => toast.success(`Assigned ${d.hostname}`))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
              {previews.length > 0 ? "Generate new preview URL" : "Assign preview URL"}
            </Button>
          </div>
        </CardHeader>
        <CardContent className="py-4">
          {previews.length === 0 ? (
            <div className="flex flex-col items-center gap-2 rounded-md border border-dashed py-8 text-xs text-muted-foreground">
              <HugeiconsIcon icon={Link01Icon} className="size-4" strokeWidth={1.5} />
              <span>
                {wildcardConfigured
                  ? "No preview URL assigned yet — click Assign preview URL or redeploy."
                  : "Configure a wildcard preview domain to enable automatic preview URLs."}
              </span>
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {previews.map((d) => (
                <div
                  key={d.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 py-2.5 text-xs"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <a
                      href={`https://${d.hostname}`}
                      target="_blank"
                      rel="noreferrer"
                      className="truncate font-mono font-medium text-foreground hover:underline"
                    >
                      https://{d.hostname}
                    </a>
                    <button
                      type="button"
                      aria-label="Copy preview URL"
                      onClick={() => {
                        void navigator.clipboard.writeText(`https://${d.hostname}`);
                        toast.success("Copied.");
                      }}
                    >
                      <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                    </button>
                  </div>
                  <div className="flex items-center gap-2">
                    <StateBadge state={d.dns_status || "pending"} />
                    <StateBadge state={d.ssl_status || "pending"} />
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button variant="outline" size="sm" asChild>
            <Link href={href("/domains/preview")}>Configure wildcard domain</Link>
          </Button>
        </CardFooter>
      </Card>
    </div>
  );
}
