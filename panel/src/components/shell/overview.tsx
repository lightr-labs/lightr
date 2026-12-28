"use client";

import {
  Add01Icon,
  ArrowRight01Icon,
  CloudUploadIcon,
  Database01Icon,
  GitBranchIcon,
  Globe02Icon,
  Layers01Icon,
  Settings02Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useQuery } from "@tanstack/react-query";
import Link from "next/link";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { DatabaseMark } from "@/components/shared/marks";
import { StatusDot } from "@/components/shell/dot";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { useHostMetrics } from "@/lib/api/live";
import { useStream } from "@/lib/stream";
import {
  useJobs,
  useMonitorAlerts,
  useNodes,
  useProviders,
} from "@/lib/api/platform";
import { useDomains, useServices } from "@/lib/api/workloads";
import type { EngineStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

interface NestedUsage {
  used?: number;
  total?: number;
  pct?: number;
}

interface EngineMetricsShape {
  cpu_percent?: number;
  memory?: NestedUsage;
  disk?: NestedUsage;
  load?: { load1?: number; load5?: number; load15?: number };
}

function formatUptime(sec: number | undefined): string {
  if (typeof sec !== "number" || sec <= 0) return "—";
  const d = Math.floor(sec / 86400);
  const h = Math.floor((sec % 86400) / 3600);
  const m = Math.floor((sec % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  return `${m}m`;
}

function formatDuration(start?: string, end?: string): string {
  if (!start || !end) return "—";
  const ms = Date.parse(end) - Date.parse(start);
  if (!Number.isFinite(ms) || ms < 0) return "—";
  if (ms < 1000) return `${ms}ms`;
  const s = Math.round(ms / 1000);
  if (s < 60) return `${s}s`;
  return `${Math.floor(s / 60)}m ${s % 60}s`;
}

function formatGB(bytes: number | undefined): string {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes <= 0) return "—";
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(1)}`;
}

function MeterBar({ pct }: { pct: number | undefined }) {
  const safe = typeof pct === "number" && Number.isFinite(pct) ? Math.min(Math.max(pct, 0), 100) : 0;
  const barTone =
    safe >= 90
      ? "bg-status-unreachable"
      : safe >= 75
        ? "bg-status-unconfigured"
        : "bg-foreground/80";
  return (
    <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-muted">
      <div
        className={cn("h-full rounded-full transition-[width] duration-300", barTone)}
        style={{ width: `${safe}%` }}
      />
    </div>
  );
}

function usePingLatency(enabled: boolean) {
  return useQuery<number>({
    queryKey: ["engine-latency"],
    enabled,
    queryFn: async () => {
      const t0 = performance.now();
      await fetch("/api/status", { cache: "no-store" });
      return Math.round(performance.now() - t0);
    },
    staleTime: 30_000,
    refetchInterval: 60_000,
    refetchIntervalInBackground: false,
  });
}

interface LiveTelemetryFrame {
  cpu?: number;
  load?: { load1?: number; load5?: number; load15?: number };
  uptime_sec?: number;
  docker_active?: boolean;
  mem?: { used?: number; total?: number; pct?: number };
  disk?: { used?: number; total?: number; pct?: number };
}

export function OverviewView({
  initialStatus,
}: {
  initialStatus: EngineStatus;
}) {
  const { activeOrg, href } = useOrgContext();

  const isConnected = initialStatus.state === "connected";
  const { data: rawMetrics, isLoading: metricsLoading } = useHostMetrics({
    enabled: isConnected,
    poll: false,
  });
  const liveStream = useStream<LiveTelemetryFrame>({
    url: "/api/engine/v1/system/stream",
    enabled: isConnected,
    maxItems: 1,
    reconnect: true,
    resetOnReconnect: false,
  });
  const live = liveStream.items[liveStream.items.length - 1];
  const { data: latency } = usePingLatency(isConnected);
  const { data: workloads = [], isLoading: workloadsLoading } = useServices("app", activeOrg?.id);
  const { data: databases = [], isLoading: dbsLoading } = useServices("database", activeOrg?.id);
  const { data: domains = [] } = useDomains();
  const { data: jobs = [] } = useJobs();
  const { data: nodes = [] } = useNodes();
  const { data: gitProviders = [] } = useProviders("git", activeOrg?.id);
  const { data: storageProviders = [] } = useProviders("storage", activeOrg?.id);
  const { data: alerts } = useMonitorAlerts();

  const metrics = (rawMetrics ?? {}) as EngineMetricsShape;
  const cpuVal =
    typeof live?.cpu === "number"
      ? live.cpu
      : typeof metrics.cpu_percent === "number"
        ? metrics.cpu_percent
        : undefined;
  const load1 =
    typeof live?.load?.load1 === "number"
      ? live.load.load1
      : typeof metrics.load?.load1 === "number"
        ? metrics.load.load1
        : undefined;
  const memPct =
    typeof live?.mem?.pct === "number"
      ? live.mem.pct
      : typeof metrics.memory?.pct === "number"
        ? metrics.memory.pct
        : undefined;
  const memUsed = live?.mem?.used ?? metrics.memory?.used;
  const memTotal = live?.mem?.total ?? metrics.memory?.total;
  const diskPct =
    typeof live?.disk?.pct === "number"
      ? live.disk.pct
      : typeof metrics.disk?.pct === "number"
        ? metrics.disk.pct
        : undefined;
  const diskUsed = live?.disk?.used ?? metrics.disk?.used;
  const diskTotal = live?.disk?.total ?? metrics.disk?.total;
  const dockerActive =
    typeof live?.docker_active === "boolean" ? live.docker_active : isConnected;
  const uptimeSec =
    typeof live?.uptime_sec === "number" ? live.uptime_sec : initialStatus.uptimeSec;

  const wRunning = workloads.filter((s) => s.state === "running").length;
  const wBuilding = workloads.filter((s) => s.state === "building" || s.state === "deploying").length;
  const wFailed = workloads.filter((s) => s.state === "failed" || s.state === "error").length;

  const dOnline = databases.filter((s) => s.state === "running").length;
  const dStopped = databases.length - dOnline;

  const domValid = domains.filter((d) => d.ssl_status === "valid" || d.ssl_status === "active").length;
  const domPending = domains.filter((d) => !d.ssl_status || d.ssl_status === "pending").length;
  const domFailing = domains.filter((d) => d.ssl_status === "failed" || d.ssl_status === "error").length;

  const activeAlerts = alerts?.active ?? [];
  const recentJobs = jobs.slice(0, 6);

  const showNodes = nodes.length > 1;
  const showGit = gitProviders.length > 0;

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      {/* Grounded Header — never renders engine hostname/version under org name */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="min-w-0">
          <h1 className="text-xl font-semibold tracking-tight text-foreground">
            Overview
          </h1>
          {activeOrg?.name && (
            <p className="text-xs text-muted-foreground">{activeOrg.name}</p>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button variant="outline" size="sm" asChild>
            <Link href={href("/databases/new")}>
              <HugeiconsIcon icon={Database01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Create database
            </Link>
          </Button>
          <Button size="sm" asChild>
            <Link href={href("/projects/new")}>
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Deploy project
            </Link>
          </Button>
        </div>
      </div>

      {/* Host Health Strip */}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-12">
        <Card className="gap-0 py-0 md:col-span-3">
          <CardContent className="px-4 py-3.5">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-xs font-medium text-muted-foreground">CPU</span>
              {metricsLoading ? (
                <Skeleton className="h-5 w-12" />
              ) : (
                <span className="text-base font-semibold tabular-nums text-foreground">
                  {cpuVal !== undefined ? `${cpuVal.toFixed(1)}%` : "—"}
                </span>
              )}
            </div>
            <MeterBar pct={cpuVal} />
            <span className="mt-1.5 block text-[11px] text-muted-foreground tabular-nums">
              {typeof load1 === "number"
                ? `Load ${load1.toFixed(2)}`
                : "Utilization"}
            </span>
          </CardContent>
        </Card>

        <Card className="gap-0 py-0 md:col-span-3">
          <CardContent className="px-4 py-3.5">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-xs font-medium text-muted-foreground">Memory</span>
              {metricsLoading ? (
                <Skeleton className="h-5 w-12" />
              ) : (
                <span className="text-base font-semibold tabular-nums text-foreground">
                  {memPct !== undefined ? `${memPct.toFixed(0)}%` : "—"}
                </span>
              )}
            </div>
            <MeterBar pct={memPct} />
            <span className="mt-1.5 block text-[11px] text-muted-foreground tabular-nums">
              {memUsed && memTotal ? `${formatGB(memUsed)} / ${formatGB(memTotal)} GB` : "Host RAM"}
            </span>
          </CardContent>
        </Card>

        <Card className="gap-0 py-0 md:col-span-3">
          <CardContent className="px-4 py-3.5">
            <div className="flex items-baseline justify-between gap-2">
              <span className="text-xs font-medium text-muted-foreground">Disk</span>
              {metricsLoading ? (
                <Skeleton className="h-5 w-12" />
              ) : (
                <span className="text-base font-semibold tabular-nums text-foreground">
                  {diskPct !== undefined ? `${diskPct.toFixed(0)}%` : "—"}
                </span>
              )}
            </div>
            <MeterBar pct={diskPct} />
            <span className="mt-1.5 block text-[11px] text-muted-foreground tabular-nums">
              {diskUsed && diskTotal ? `${formatGB(diskUsed)} / ${formatGB(diskTotal)} GB` : "Root volume"}
            </span>
          </CardContent>
        </Card>

        <Card className="gap-0 py-0 md:col-span-3">
          <CardContent className="flex h-full flex-col justify-between gap-2 px-4 py-3.5 text-xs">
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Docker</span>
              <span className="inline-flex items-center gap-1.5 font-medium text-foreground">
                <StatusDot state={dockerActive ? "connected" : "unreachable"} />
                {dockerActive ? "Active" : "Offline"}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Uptime</span>
              <span className="font-medium tabular-nums text-foreground">
                {formatUptime(uptimeSec)}
              </span>
            </div>
            <div className="flex items-center justify-between">
              <span className="text-muted-foreground">Latency</span>
              <span className="font-medium tabular-nums text-foreground">
                {typeof latency === "number" ? `${latency} ms` : "—"}
              </span>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Resource Health Cards */}
      <div className="grid grid-cols-1 gap-3 md:grid-cols-3">
        <Link
          href={href("/projects")}
          className="flex flex-col gap-2.5 rounded-lg border bg-card p-4 shadow-card transition-colors hover:bg-accent/50"
        >
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon icon={Layers01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
              Projects
            </span>
            <HugeiconsIcon icon={ArrowRight01Icon} className="size-3.5 text-muted-foreground" strokeWidth={1.75} />
          </div>
          {workloadsLoading ? (
            <Skeleton className="h-7 w-28" />
          ) : (
            <div className="flex items-baseline justify-between gap-3">
              <span className="text-2xl font-semibold tracking-tight tabular-nums text-foreground">
                {workloads.length}
              </span>
              <span className="truncate whitespace-nowrap text-xs text-muted-foreground tabular-nums">
                {workloads.length === 0
                  ? "No projects yet"
                  : `${wRunning} running · ${wBuilding} building${wFailed > 0 ? ` · ${wFailed} failed` : ""}`}
              </span>
            </div>
          )}
        </Link>

        <Link
          href={href("/databases")}
          className="flex flex-col gap-2.5 rounded-lg border bg-card p-4 shadow-card transition-colors hover:bg-accent/50"
        >
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon icon={Database01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
              Databases
            </span>
            <HugeiconsIcon icon={ArrowRight01Icon} className="size-3.5 text-muted-foreground" strokeWidth={1.75} />
          </div>
          {dbsLoading ? (
            <Skeleton className="h-7 w-28" />
          ) : (
            <div className="flex items-baseline justify-between gap-3">
              <span className="text-2xl font-semibold tracking-tight tabular-nums text-foreground">
                {databases.length}
              </span>
              <span className="flex items-center gap-1.5 truncate whitespace-nowrap text-xs text-muted-foreground tabular-nums">
                {databases.length === 0 ? (
                  "No instances yet"
                ) : (
                  <>
                    {databases[0] && <DatabaseMark engine={databases[0].engine} size="xs" />}
                    <span>
                      {dOnline} online{dStopped > 0 ? ` · ${dStopped} stopped` : ""}
                    </span>
                  </>
                )}
              </span>
            </div>
          )}
        </Link>

        <Link
          href={href("/domains")}
          className="flex flex-col gap-2.5 rounded-lg border bg-card p-4 shadow-card transition-colors hover:bg-accent/50"
        >
          <div className="flex items-center justify-between">
            <span className="inline-flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon icon={Globe02Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
              Domains
            </span>
            <HugeiconsIcon icon={ArrowRight01Icon} className="size-3.5 text-muted-foreground" strokeWidth={1.75} />
          </div>
          <div className="flex items-baseline justify-between gap-3">
            <span className="text-2xl font-semibold tracking-tight tabular-nums text-foreground">
              {domains.length}
            </span>
            <span className="truncate whitespace-nowrap text-xs text-muted-foreground tabular-nums">
              {domains.length === 0
                ? "No domains bound"
                : `${domValid} active · ${domPending} pending${domFailing > 0 ? ` · ${domFailing} failing` : ""}`}
            </span>
          </div>
        </Link>
      </div>

      {/* Active alerts (only rendered when firing) */}
      {activeAlerts.length > 0 && (
        <Card className="gap-0 border-destructive/30 py-0">
          <CardHeader className="flex flex-row items-center justify-between border-b py-3">
            <CardTitle className="text-sm text-destructive">Active alerts</CardTitle>
            <Button variant="ghost" size="sm" asChild className="h-7 text-xs">
              <Link href={href("/monitor")}>Open monitoring</Link>
            </Button>
          </CardHeader>
          <CardContent className="flex flex-col divide-y py-0">
            {activeAlerts.slice(0, 4).map((a, idx) => (
              <div key={String(a.id ?? idx)} className="flex items-center justify-between gap-3 py-2.5 text-xs">
                <span className="truncate font-medium text-foreground">
                  {String(a.rule ?? a.metric ?? a.message ?? "alert")}
                </span>
                <StateBadge state={String(a.severity ?? "error")} />
              </div>
            ))}
          </CardContent>
        </Card>
      )}

      {/* Two-column Operational Section */}
      <div className="grid grid-cols-1 gap-4 lg:grid-cols-12">
        <div className="rounded-lg border bg-card shadow-card lg:col-span-7">
          <div className="flex items-center justify-between border-b px-4 py-3">
            <span className="text-sm font-semibold text-foreground">Recent activity</span>
            <Link
              href={href("/jobs")}
              className="text-xs text-muted-foreground transition-colors hover:text-foreground"
            >
              View all
            </Link>
          </div>
          {recentJobs.length === 0 ? (
            <div className="flex flex-col items-start gap-1 px-4 py-8">
              <span className="text-sm font-medium text-foreground">No deployments yet</span>
              <span className="text-xs text-muted-foreground">
                Build history and background tasks will appear here.
              </span>
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">Job</TableHead>
                  <TableHead className="h-8 text-xs">Type</TableHead>
                  <TableHead className="h-8 text-xs">Status</TableHead>
                  <TableHead className="h-8 text-xs">Duration</TableHead>
                  <TableHead className="h-8 w-14 text-right text-xs" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {recentJobs.map((j) => (
                  <TableRow key={j.id}>
                    <TableCell className="py-2 font-mono text-xs">{j.id.slice(0, 8)}</TableCell>
                    <TableCell className="py-2 text-xs capitalize text-muted-foreground">{j.kind}</TableCell>
                    <TableCell className="py-2"><StateBadge state={j.status} /></TableCell>
                    <TableCell className="py-2 text-xs tabular-nums text-muted-foreground">
                      {formatDuration(j.started_at, j.finished_at)}
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      {j.service_id ? (
                        <Link
                          href={href(`/monitor?tab=logs&service=${j.service_id}`)}
                          className="text-xs text-muted-foreground hover:text-foreground"
                        >
                          Logs
                        </Link>
                      ) : null}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>

        <Card className="gap-0 py-0 lg:col-span-5">
          <CardHeader className="border-b py-3">
            <CardTitle className="text-sm">Workspace setup</CardTitle>
          </CardHeader>
          <CardContent className="flex flex-col divide-y py-0">
            <Link
              href={href("/git")}
              className="flex items-center justify-between gap-3 py-3 text-xs transition-colors hover:text-foreground"
            >
              <span className="inline-flex items-center gap-2.5 text-foreground">
                <HugeiconsIcon icon={GitBranchIcon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                <span className="font-medium">Git providers</span>
              </span>
              <span className="tabular-nums text-muted-foreground">
                {gitProviders.length > 0 ? `${gitProviders.length} connected` : "Configure"}
              </span>
            </Link>
            <Link
              href={href("/backups/destinations")}
              className="flex items-center justify-between gap-3 py-3 text-xs transition-colors hover:text-foreground"
            >
              <span className="inline-flex items-center gap-2.5 text-foreground">
                <HugeiconsIcon icon={CloudUploadIcon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                <span className="font-medium">Backup storage</span>
              </span>
              <span className="tabular-nums text-muted-foreground">
                {storageProviders.length > 0 ? `${storageProviders.length} remote` : "Local only"}
              </span>
            </Link>
            <Link
              href={href("/domains/preview")}
              className="flex items-center justify-between gap-3 py-3 text-xs transition-colors hover:text-foreground"
            >
              <span className="inline-flex items-center gap-2.5 text-foreground">
                <HugeiconsIcon icon={Globe02Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                <span className="font-medium">Wildcard previews</span>
              </span>
              <span className="text-muted-foreground">Manage</span>
            </Link>
            {(showNodes || showGit) && (
              <Link
                href={href("/nodes")}
                className="flex items-center justify-between gap-3 py-3 text-xs transition-colors hover:text-foreground"
              >
                <span className="inline-flex items-center gap-2.5 text-foreground">
                  <HugeiconsIcon icon={Settings02Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                  <span className="font-medium">Cluster nodes</span>
                </span>
                <span className="tabular-nums text-muted-foreground">
                  {nodes.length} node{nodes.length === 1 ? "" : "s"}
                </span>
              </Link>
            )}
            <Link
              href={href("/settings")}
              className="flex items-center justify-between gap-3 py-3 text-xs transition-colors hover:text-foreground"
            >
              <span className="inline-flex items-center gap-2.5 text-foreground">
                <HugeiconsIcon icon={Add01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                <span className="font-medium">Workspace settings</span>
              </span>
              <HugeiconsIcon icon={ArrowRight01Icon} className="size-3.5 text-muted-foreground" strokeWidth={1.75} />
            </Link>
          </CardContent>
        </Card>
      </div>
    </FadeIn>
  );
}
