"use client";

import {
  AlertCircleIcon,
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
  PlayIcon,
  RefreshIcon,
  Rocket01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useEffect, useMemo, useState } from "react";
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
import { Safari, type SafariViewport } from "@/components/ui/safari";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useAssignMagicDomain, usePreviewDomain } from "@/lib/api/workloads";
import { cn } from "@/lib/utils";

type Domain = components["schemas"]["DomainDTO"];
type Service = components["schemas"]["ServiceDTO"];

type PreviewTransport = "auto" | "direct" | "proxy";

interface ProxyProbeState {
  status: "idle" | "checking" | "ok" | "error";
  httpStatus?: number;
  message?: string;
}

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
  const [viewport, setViewport] = useState<SafariViewport>("desktop");
  const [transport, setTransport] = useState<PreviewTransport>("auto");
  const [reloadKey, setReloadKey] = useState(0);
  const [frameError, setFrameError] = useState(false);
  const [probe, setProbe] = useState<ProxyProbeState>({ status: "idle" });

  // Strictly keep preview URLs separate from production custom domains.
  // Never fall back to domains[0] / kind !== "preview".
  const previews = useMemo(
    () => domains.filter((d) => d.kind === "preview"),
    [domains],
  );
  const activePreview = useMemo(
    () => previews[previews.length - 1] ?? null,
    [previews],
  );
  const wildcardConfigured = Boolean(wildcardCfg?.wildcard_domain?.trim());

  const directUrl = activePreview ? `https://${activePreview.hostname}` : null;
  const proxyUrl = `/api/preview/${encodeURIComponent(serviceId)}`;

  const state = (service?.state || "stopped").toLowerCase();
  const isRunning = state === "running";
  const isBuilding = state === "building" || state === "deploying" || state === "queued";

  // Auto mode defaults strictly to the authenticated server-side Proxy inside the Safari
  // iframe so apps with X-Frame-Options / CSP frame-ancestors never fail with "refused to connect".
  const useDirect = Boolean(directUrl && !frameError && transport === "direct");
  const frameSrc = useDirect && directUrl ? directUrl : proxyUrl;
  const displayUrl = directUrl || (wildcardConfigured ? "Assigning preview URL..." : "Wildcard preview domain not configured");
  const modeLabel = useDirect ? "Direct HTTPS" : "Proxy";
  const openHref = directUrl || undefined;

  useEffect(() => {
    if (!isRunning || useDirect) {
      return;
    }
    const controller = new AbortController();
    let cancelled = false;
    fetch(proxyUrl, {
      method: "GET",
      credentials: "same-origin",
      cache: "no-store",
      signal: controller.signal,
    })
      .then(async (res) => {
        if (cancelled) return;
        if (res.status >= 400) {
          let detail = `Preview upstream returned HTTP ${res.status}.`;
          try {
            const payload = (await res.json()) as { error?: string };
            if (payload?.error) detail = payload.error;
          } catch {
            // Keep default HTTP status message.
          }
          setProbe({ status: "error", httpStatus: res.status, message: detail });
          return;
        }
        setProbe({ status: "ok", httpStatus: res.status });
      })
      .catch(() => {
        if (cancelled) return;
        setProbe({
          status: "error",
          message: "Could not reach the preview proxy. Check that the engine and project container are running.",
        });
      });
    return () => {
      cancelled = true;
      controller.abort();
    };
  }, [isRunning, useDirect, proxyUrl, reloadKey]);

  const handleReload = () => {
    setFrameError(false);
    setProbe({ status: "checking" });
    setReloadKey((k) => k + 1);
  };

  return (
    <div className="flex flex-col gap-4">
      <Safari
        url={displayUrl}
        externalHref={openHref}
        secure={Boolean(directUrl)}
        modeLabel={isRunning ? modeLabel : undefined}
        viewport={viewport}
        onViewportChange={setViewport}
        onReload={isRunning ? handleReload : undefined}
      >
        {isRunning ? (
          !useDirect && probe.status === "error" ? (
            <div className="flex size-full flex-col items-center justify-center gap-3 px-6 text-center">
              <div className="flex size-10 items-center justify-center rounded-full border border-destructive/30 bg-destructive/10">
                <HugeiconsIcon
                  icon={AlertCircleIcon}
                  className="size-5 text-destructive"
                  strokeWidth={1.75}
                />
              </div>
              <div className="flex flex-col gap-1">
                <p className="text-sm font-medium text-foreground">
                  Preview unavailable{probe.httpStatus ? ` (HTTP ${probe.httpStatus})` : ""}
                </p>
                <p className="max-w-md text-xs text-muted-foreground">
                  {probe.message || "The running container did not return a valid preview response."}
                </p>
              </div>
              <div className="flex items-center gap-2">
                <Button size="sm" variant="outline" onClick={handleReload}>
                  <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                  Retry
                </Button>
                {directUrl && (
                  <Button size="sm" asChild>
                    <a href={directUrl} target="_blank" rel="noreferrer">
                      Open preview URL
                    </a>
                  </Button>
                )}
              </div>
            </div>
          ) : (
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
          )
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

      {isRunning && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-border bg-card px-3 py-2 text-xs">
          <span className="text-muted-foreground">
            {useDirect
              ? "Embedding live HTTPS preview domain directly. Switch to Auto or Proxy if the app blocks iframe embedding."
              : frameError
                ? "Direct preview domain refused iframe embedding — switched automatically to authenticated proxy."
                : "Rendering via authenticated preview proxy (/api/preview) with SAMEORIGIN framing and root-relative asset rewriting."}
          </span>
          <div className="flex items-center gap-1 rounded-md border border-border/70 bg-muted/40 p-0.5">
            {(directUrl ? (["auto", "direct", "proxy"] as const) : (["auto", "proxy"] as const)).map((m) => (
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
                {m === "auto" ? "Auto (Proxy)" : m}
              </button>
            ))}
          </div>
        </div>
      )}

      {!activePreview && !wildcardConfigured && (
        <Card className="gap-0 border-dashed py-0">
          <CardHeader className="flex flex-wrap items-center justify-between gap-3 py-4">
            <div>
              <CardTitle className="text-sm font-semibold">No wildcard preview domain configured</CardTitle>
              <CardDescription className="text-xs">
                Production custom domains are never used as preview URLs. Configure a wildcard preview domain (e.g. *.preview.example.com) so every build automatically rotates a private 6-character preview URL.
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
              Private 6-character preview URLs (&lt;6char&gt;.preview) auto-rotate on every build, block search indexing (noindex + robots.txt), and require an active org session.
            </CardDescription>
          </div>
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
