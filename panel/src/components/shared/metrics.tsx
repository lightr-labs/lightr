"use client";

import { PauseIcon, PlayIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useMemo, useState } from "react";

import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Segment } from "@/components/ui/segment";
import { Skeleton } from "@/components/ui/skeleton";
import { useServiceMetrics, type MetricPointDTO } from "@/lib/api/platform";
import { useStream } from "@/lib/stream";
import { cn } from "@/lib/utils";

type RangeOpt = "15m" | "1h" | "6h" | "24h";

const MAX_LIVE_POINTS = 120;

function fmtBytes(n: number): string {
  if (!Number.isFinite(n) || n <= 0) return "0 B";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let v = n;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  return `${v >= 100 || i === 0 ? v.toFixed(0) : v.toFixed(1)} ${units[i]}`;
}

function MiniChart({
  title,
  valueLabel,
  series,
  color,
  maxHint,
}: {
  title: string;
  valueLabel: string;
  series: number[];
  color: string;
  maxHint?: number;
}) {
  const w = 320;
  const h = 88;
  const maxVal = Math.max(maxHint ?? 0, ...series, 1);
  const pts =
    series.length >= 2
      ? series
          .map((v, i) => {
            const x = (i / (series.length - 1)) * w;
            const y = h - 6 - (Math.min(Math.max(v, 0), maxVal) / maxVal) * (h - 14);
            return `${x.toFixed(1)},${y.toFixed(1)}`;
          })
          .join(" ")
      : "";
  const area = pts ? `0,${h} ${pts} ${w},${h}` : "";

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="flex flex-row items-center justify-between border-b px-4 py-3">
        <CardTitle className="text-xs font-medium text-muted-foreground">
          {title}
        </CardTitle>
        <span className="font-mono text-xs font-semibold tabular-nums text-foreground">
          {valueLabel}
        </span>
      </CardHeader>
      <CardContent className="p-3">
        {series.length < 2 ? (
          <div className="flex h-[88px] items-center justify-center rounded border border-dashed text-[11px] text-muted-foreground">
            Streaming live samples...
          </div>
        ) : (
          <svg
            viewBox={`0 0 ${w} ${h}`}
            className="h-[88px] w-full overflow-visible"
            preserveAspectRatio="none"
            aria-label={title}
          >
            <polygon points={area} fill={color} fillOpacity="0.12" />
            <polyline
              points={pts}
              fill="none"
              stroke={color}
              strokeWidth="1.75"
              strokeLinejoin="round"
              strokeLinecap="round"
              vectorEffect="non-scaling-stroke"
            />
          </svg>
        )}
      </CardContent>
    </Card>
  );
}

export function ResourceMetrics({ serviceId }: { serviceId: string }) {
  const [range, setRange] = useState<RangeOpt>("1h");
  const [live, setLive] = useState(true);
  const { data, isLoading } = useServiceMetrics(serviceId, range, false);
  const stream = useStream<MetricPointDTO>({
    url: `/api/engine/v1/services/${encodeURIComponent(serviceId)}/stats?stream=1`,
    enabled: live,
    maxItems: MAX_LIVE_POINTS,
    reconnect: true,
    resetOnReconnect: false,
  });

  const points: MetricPointDTO[] = useMemo(() => {
    const base = data?.points ?? [];
    if (stream.items.length === 0) return base;
    const merged = [...base, ...stream.items];
    return merged.length > MAX_LIVE_POINTS
      ? merged.slice(merged.length - MAX_LIVE_POINTS)
      : merged;
  }, [data?.points, stream.items]);

  const last = points[points.length - 1];
  const updatedLabel = last?.ts
    ? new Date(last.ts).toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      })
    : null;
  const streamLabel = !live
    ? "Paused"
    : stream.state === "live"
      ? "Live stream"
      : stream.state === "reconnecting"
        ? "Reconnecting"
        : stream.state === "error"
          ? "Offline"
          : "Connecting";

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <Segment
          ariaLabel="Metrics range"
          value={range}
          onValueChange={(v) => setRange(v as RangeOpt)}
          options={[
            { value: "15m", label: "15m" },
            { value: "1h", label: "1h" },
            { value: "6h", label: "6h" },
            { value: "24h", label: "24h" },
          ]}
        />
        <div className="flex items-center gap-2.5">
          <span className="inline-flex items-center gap-1.5 font-mono text-[11px] text-muted-foreground tabular-nums">
            <span
              className={cn(
                "size-1.5 rounded-full",
                live && stream.state === "live"
                  ? "animate-pulse bg-emerald-500"
                  : live && stream.state === "error"
                    ? "bg-destructive"
                    : live
                      ? "bg-amber-500"
                      : "bg-muted-foreground/45",
              )}
              aria-hidden="true"
            />
            {streamLabel}
            {updatedLabel ? ` · ${updatedLabel}` : ""}
          </span>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setLive((v) => !v)}
          >
            <HugeiconsIcon
              icon={live ? PauseIcon : PlayIcon}
              data-icon="inline-start"
              className="size-3.5"
              strokeWidth={1.75}
            />
            {live ? "Pause" : "Resume"}
          </Button>
        </div>
      </div>

      {isLoading && points.length === 0 ? (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <Skeleton className="h-36 w-full rounded-lg" />
          <Skeleton className="h-36 w-full rounded-lg" />
          <Skeleton className="h-36 w-full rounded-lg" />
          <Skeleton className="h-36 w-full rounded-lg" />
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
          <MiniChart
            title="CPU usage"
            valueLabel={last ? `${last.cpu_pct.toFixed(1)}%` : "0.0%"}
            series={points.map((p) => p.cpu_pct)}
            color="#3b82f6"
            maxHint={100}
          />
          <MiniChart
            title="Memory usage"
            valueLabel={
              last
                ? `${fmtBytes(last.mem_used)}${last.mem_limit > 0 ? ` / ${fmtBytes(last.mem_limit)}` : ""}`
                : "0 B"
            }
            series={points.map((p) => p.mem_used)}
            color="#10b981"
            maxHint={last?.mem_limit || undefined}
          />
          <MiniChart
            title="Network RX / TX"
            valueLabel={last ? `${fmtBytes(last.net_rx)} / ${fmtBytes(last.net_tx)}` : "0 B"}
            series={points.map((p) => p.net_rx_rate + p.net_tx_rate)}
            color="#f59e0b"
          />
          <MiniChart
            title="Disk I/O"
            valueLabel={last ? `${fmtBytes(last.block_read)} / ${fmtBytes(last.block_write)}` : "0 B"}
            series={points.map((p) => p.block_read + p.block_write)}
            color="#8b5cf6"
          />
        </div>
      )}
    </div>
  );
}
