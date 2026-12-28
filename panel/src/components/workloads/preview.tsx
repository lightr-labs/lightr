"use client";

import {
  AlertCircleIcon,
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
  PlayIcon,
  Rocket01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useMemo, useState } from "react";
import { toast } from "sonner";

import { isDnsVerified } from "@/components/domains/check";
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
import { Safari, type SafariViewport } from "@/components/ui/safari";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useAssignMagicDomain } from "@/lib/api/workloads";
import { cn } from "@/lib/utils";

type Domain = components["schemas"]["DomainDTO"];
type Service = components["schemas"]["ServiceDTO"];

type PreviewTransport = "auto" | "direct" | "proxy";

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
  const [viewport, setViewport] = useState<SafariViewport>("desktop");
  const [transport, setTransport] = useState<PreviewTransport>("auto");
  const [reloadKey, setReloadKey] = useState(0);
  const [frameError, setFrameError] = useState(false);

  const previews = domains.filter((d) => d.kind === "preview");
  const activeDomain = useMemo(() => {
    const readyCustom = domains.find(
      (d) =>
        d.kind !== "preview" &&
        isDnsVerified(d.dns_status || "") &&
        d.ssl_status === "active",
    );
    if (readyCustom) return readyCustom;
    const readyPreview = previews.find(
      (d) => isDnsVerified(d.dns_status || "") && d.ssl_status === "active",
    );
    if (readyPreview) return readyPreview;
    return previews[0] ?? domains[0] ?? null;
  }, [domains, previews]);

  const directReady = Boolean(
    activeDomain &&
      isDnsVerified(activeDomain.dns_status || "") &&
      activeDomain.ssl_status === "active",
  );
  const directUrl = activeDomain ? `https://${activeDomain.hostname}` : null;
  const proxyUrl = `/api/preview/${encodeURIComponent(serviceId)}`;

  const state = (service?.state || "stopped").toLowerCase();
  const isRunning = state === "running";
  const isBuilding = state === "building" || state === "deploying" || state === "queued";

  const useDirect = Boolean(
    directUrl &&
      !frameError &&
      (transport === "direct" || (transport === "auto" && directReady)),
  );
  const frameSrc = useDirect && directUrl ? directUrl : proxyUrl;
  const displayUrl = directUrl || `${service?.code || service?.name || "app"}.internal`;
  const modeLabel = useDirect ? "Live HTTPS" : "Proxy";
  const openHref = useDirect && directUrl ? directUrl : proxyUrl;

  const handleReload = () => {
    setFrameError(false);
    setReloadKey((k) => k + 1);
  };

  return (
    <div className="flex flex-col gap-4">
      <Safari
        url={displayUrl}
        externalHref={isRunning ? openHref : undefined}
        secure={useDirect}
        modeLabel={isRunning ? modeLabel : undefined}
        viewport={viewport}
        onViewportChange={setViewport}
        onReload={isRunning ? handleReload : undefined}
      >
        {isRunning ? (
          <iframe
            key={`${frameSrc}:${reloadKey}`}
            src={frameSrc}
            title={`Live preview for ${service?.name || service?.code || "project"}`}
            sandbox="allow-same-origin allow-scripts allow-forms allow-popups allow-modals"
            className="size-full border-0 bg-white"
            onError={() => {
              if (useDirect) {
                setFrameError(true);
              }
            }}
          />
        ) : isBuilding ? (
          <div className="flex size-full flex-col items-center justify-center gap-3 px-6 text-center">
            <div className="flex size-10 items-center justify-center rounded-full border border-border bg-muted/60">
              <HugeiconsIcon
                icon={Rocket01Icon}
                className="size-5 animate-pulse text-foreground"
                strokeWidth={1.75}
              />
            </div>
            <div className="flex flex-col gap-1">
              <p className="text-sm font-medium text-foreground">
                {state === "queued"
                  ? `Deploy queued${service?.queue_position ? ` (#${service.queue_position})` : ""}`
                  : state === "deploying"
                    ? "Deploying container..."
                    : "Building project..."}
              </p>
              <p className="max-w-sm text-xs text-muted-foreground">
                The live preview will render here automatically once the container is running.
              </p>
            </div>
            <StateBadge state={state} queuePosition={service?.queue_position} />
          </div>
        ) : (
          <div className="flex size-full flex-col items-center justify-center gap-3 px-6 text-center">
            <div className="flex size-10 items-center justify-center rounded-full border border-border bg-muted/60">
              <HugeiconsIcon
                icon={state === "failed" ? AlertCircleIcon : Globe02Icon}
                className={cn(
                  "size-5",
                  state === "failed" ? "text-destructive" : "text-muted-foreground",
                )}
                strokeWidth={1.75}
              />
            </div>
            <div className="flex flex-col gap-1">
              <p className="text-sm font-medium text-foreground">
                {state === "failed"
                  ? "Latest deploy failed"
                  : "Project is currently stopped"}
              </p>
              <p className="max-w-sm text-xs text-muted-foreground">
                {state === "failed"
                  ? "Review the build logs or trigger a new deploy to bring the live preview online."
                  : "Start or deploy this project to preview the live application in this frame."}
              </p>
            </div>
            <div className="flex flex-wrap items-center justify-center gap-2">
              {onStart && state !== "failed" && (
                <Button size="sm" loading={startPending} onClick={onStart}>
                  <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                  Start
                </Button>
              )}
              {onDeploy && (
                <Button
                  size="sm"
                  variant={state === "failed" || !onStart ? "default" : "outline"}
                  loading={deployPending}
                  onClick={onDeploy}
                >
                  <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                  Deploy
                </Button>
              )}
            </div>
          </div>
        )}
      </Safari>

      {isRunning && directUrl && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-card px-3 py-2 text-xs">
          <span className="text-muted-foreground">
            {useDirect
              ? "Embedding live HTTPS domain directly."
              : frameError
                ? "Direct domain refused iframe embedding — switched automatically to authenticated proxy."
                : !directReady
                  ? "TLS certificate is not active yet — rendering via authenticated preview proxy."
                  : "Rendering via authenticated preview proxy (frame-blocking headers stripped)."}
          </span>
          <div className="flex items-center gap-1 rounded-md border border-border/70 bg-muted/40 p-0.5">
            {(["auto", "direct", "proxy"] as const).map((m) => (
              <button
                key={m}
                type="button"
                onClick={() => {
                  setFrameError(false);
                  setTransport(m);
                }}
                className={cn(
                  "rounded px-2 py-0.5 text-[11px] font-medium capitalize transition-colors",
                  transport === m
                    ? "bg-background text-foreground shadow-xs"
                    : "text-muted-foreground hover:text-foreground",
                )}
              >
                {m}
              </button>
            ))}
          </div>
        </div>
      )}

      <Card className="gap-0 py-0">
        <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
          <div>
            <CardTitle className="text-sm font-semibold">Authenticated previews</CardTitle>
            <CardDescription className="text-xs">
              Preview URLs require an active signed-in workspace session and run under your wildcard preview domain.
            </CardDescription>
          </div>
          <Button
            size="sm"
            loading={magic.isPending}
            onClick={() => {
              void magic
                .mutateAsync(serviceId)
                .then((d) => toast.success(`Assigned ${d.hostname}`))
                .catch((err) => toast.error(errorMessage(err)));
            }}
          >
            <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Assign preview URL
          </Button>
        </CardHeader>
        <CardContent className="py-4">
          {previews.length === 0 ? (
            <div className="flex flex-col items-center gap-2 rounded-md border border-dashed py-8 text-xs text-muted-foreground">
              <HugeiconsIcon icon={Link01Icon} className="size-4" strokeWidth={1.5} />
              <span>No preview URLs assigned yet</span>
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
