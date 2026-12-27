"use client";

import { useMemo } from "react";

import { StateBadge } from "@/components/shared/badge";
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
import type { components } from "@/lib/api/schema";
import { useStream } from "@/lib/stream";

type TelemetryFrame = components["schemas"]["TelemetryFrame"];

function formatBytes(bytes: number | undefined): string {
  if (typeof bytes !== "number" || !Number.isFinite(bytes) || bytes < 0) return "—";
  if (bytes < 1024) return `${bytes.toFixed(0)} B`;
  const units = ["KB", "MB", "GB", "TB"];
  let val = bytes / 1024;
  let idx = 0;
  while (val >= 1024 && idx < units.length - 1) {
    val /= 1024;
    idx += 1;
  }
  return `${val.toFixed(val >= 10 ? 1 : 2)} ${units[idx]}`;
}

function Meter({ pct }: { pct: number | undefined }) {
  const clamped = typeof pct === "number" && Number.isFinite(pct)
    ? Math.max(0, Math.min(100, pct))
    : 0;
  return (
    <div className="h-1.5 w-full overflow-hidden rounded-full bg-muted">
      <div
        className="h-full rounded-full bg-foreground transition-[width] duration-300 ease-[var(--ease-out-ui)]"
        style={{ width: `${clamped}%` }}
      />
    </div>
  );
}

export function TelemetryPanel() {
  const { items, state, error, retry } = useStream<TelemetryFrame>({
    url: "/api/engine/v1/system/stream",
    maxItems: 30,
    reconnect: true,
  });
  const { data: snapshot } = useHostMetrics({
    enabled: state !== "live",
    poll: state === "error" || state === "closed",
  });

  const latest = items[items.length - 1] ?? null;

  const cpuPct = latest?.cpu ?? snapshot?.cpu_percent;
  const mem = latest?.mem ?? snapshot?.memory;
  const disk = latest?.disk ?? snapshot?.disk;
  const net = latest?.net;

  const containers = latest?.containers ?? [];
  const services = latest?.services ?? [];
  const activeJobs = latest?.active_jobs ?? [];

  const streamTone = useMemo(() => {
    if (state === "live") return "running";
    if (state === "connecting" || state === "reconnecting") return "pending";
    if (state === "error") return "error";
    return "idle";
  }, [state]);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <StateBadge state={streamTone} label={state} />
          {latest?.ts && (
            <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
              {latest.ts.slice(11, 19)} UTC
            </span>
          )}
        </div>
        {(state === "error" || state === "closed") && (
          <Button variant="secondary" size="sm" onClick={retry}>
            Reconnect
          </Button>
        )}
      </div>

      {error && state === "error" && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
          {error}
        </div>
      )}

      {!latest && !snapshot && state === "connecting" ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Skeleton className="h-28 w-full rounded-lg" />
          <Skeleton className="h-28 w-full rounded-lg" />
          <Skeleton className="h-28 w-full rounded-lg" />
          <Skeleton className="h-28 w-full rounded-lg" />
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Card className="gap-3 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">CPU</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 px-4">
              <span className="font-mono text-xl font-semibold tabular-nums text-foreground">
                {typeof cpuPct === "number" ? `${cpuPct.toFixed(1)}%` : "—"}
              </span>
              <Meter pct={cpuPct} />
              {snapshot?.load && (
                <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                  load {snapshot.load.load1.toFixed(2)} / {snapshot.load.load5.toFixed(2)}
                </span>
              )}
            </CardContent>
          </Card>

          <Card className="gap-3 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Memory</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 px-4">
              <span className="font-mono text-xl font-semibold tabular-nums text-foreground">
                {mem ? `${mem.pct.toFixed(1)}%` : "—"}
              </span>
              <Meter pct={mem?.pct} />
              <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                {mem ? `${formatBytes(mem.used)} / ${formatBytes(mem.total)}` : "—"}
              </span>
            </CardContent>
          </Card>

          <Card className="gap-3 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Disk</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 px-4">
              <span className="font-mono text-xl font-semibold tabular-nums text-foreground">
                {disk ? `${disk.pct.toFixed(1)}%` : "—"}
              </span>
              <Meter pct={disk?.pct} />
              <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                {disk ? `${formatBytes(disk.used)} / ${formatBytes(disk.total)}` : "—"}
              </span>
            </CardContent>
          </Card>

          <Card className="gap-3 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Network</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 px-4">
              <div className="flex items-baseline justify-between gap-2">
                <span className="font-mono text-xs text-muted-foreground">RX</span>
                <span className="font-mono text-sm font-semibold tabular-nums text-foreground">
                  {net ? `${formatBytes(net.rx_rate)}/s` : "—"}
                </span>
              </div>
              <div className="flex items-baseline justify-between gap-2">
                <span className="font-mono text-xs text-muted-foreground">TX</span>
                <span className="font-mono text-sm font-semibold tabular-nums text-foreground">
                  {net ? `${formatBytes(net.tx_rate)}/s` : "—"}
                </span>
              </div>
              {net && (
                <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
                  {formatBytes(net.rx_bytes)} in · {formatBytes(net.tx_bytes)} out
                </span>
              )}
            </CardContent>
          </Card>
        </div>
      )}

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <div className="rounded-lg border bg-card shadow-card">
          <div className="flex items-center justify-between border-b px-3 py-2">
            <span className="text-xs font-semibold text-foreground">Active jobs</span>
            <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
              {activeJobs.length}
            </span>
          </div>
          {activeJobs.length === 0 ? (
            <div className="py-8 text-center text-xs text-muted-foreground">Idle</div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">Job</TableHead>
                  <TableHead className="h-8 text-xs">Kind</TableHead>
                  <TableHead className="h-8 text-xs">Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {activeJobs.map((j) => (
                  <TableRow key={j.id}>
                    <TableCell className="py-2 font-mono text-xs">{j.id.slice(0, 8)}</TableCell>
                    <TableCell className="py-2 font-mono text-xs text-muted-foreground">{j.kind}</TableCell>
                    <TableCell className="py-2"><StateBadge state={j.status} /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>

        <div className="rounded-lg border bg-card shadow-card">
          <div className="flex items-center justify-between border-b px-3 py-2">
            <span className="text-xs font-semibold text-foreground">
              {containers.length > 0 ? "Containers" : "Services"}
            </span>
            <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
              {containers.length > 0 ? containers.length : services.length}
            </span>
          </div>
          {containers.length > 0 ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">ID</TableHead>
                  <TableHead className="h-8 text-xs">State</TableHead>
                  <TableHead className="h-8 text-xs">Status</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {containers.slice(0, 12).map((c) => (
                  <TableRow key={c.id}>
                    <TableCell className="py-2 font-mono text-xs">{c.id.slice(0, 12)}</TableCell>
                    <TableCell className="py-2"><StateBadge state={c.state} /></TableCell>
                    <TableCell className="max-w-[160px] truncate py-2 font-mono text-xs text-muted-foreground">
                      {c.status}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : services.length > 0 ? (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">Service</TableHead>
                  <TableHead className="h-8 text-xs">Code</TableHead>
                  <TableHead className="h-8 text-xs">State</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {services.slice(0, 12).map((s) => (
                  <TableRow key={s.id}>
                    <TableCell className="py-2 text-xs font-medium">{s.name}</TableCell>
                    <TableCell className="py-2 font-mono text-xs text-muted-foreground">{s.code}</TableCell>
                    <TableCell className="py-2"><StateBadge state={s.state} /></TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          ) : (
            <div className="py-8 text-center text-xs text-muted-foreground">None</div>
          )}
        </div>
      </div>
    </div>
  );
}
