"use client";

import { Delete02Icon, PauseIcon, PlayIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useMemo, useState } from "react";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import type { components } from "@/lib/api/schema";
import { useStream } from "@/lib/stream";

type BusEvent = components["schemas"]["BusEvent"];

const EVENT_TYPES = [
  "all",
  "service.state",
  "job.started",
  "job.finished",
  "container.event",
  "domain.dns",
  "domain.ssl",
  "monitor.alert",
  "node.status",
] as const;

export function EventsPanel() {
  const [paused, setPaused] = useState(false);
  const [filterType, setFilterType] = useState<string>("all");

  const { items, state, error, clear, retry } = useStream<BusEvent>({
    url: "/api/engine/v1/events/stream",
    enabled: !paused,
    maxItems: 250,
    reconnect: true,
  });

  const events = useMemo(() => {
    const clean = items.filter((it) => it.event !== "heartbeat" && it.event !== "connected");
    const filtered = filterType === "all"
      ? clean
      : clean.filter((it) => it.type === filterType);
    return [...filtered].reverse();
  }, [items, filterType]);

  const statusTone = paused
    ? "idle"
    : state === "live"
      ? "running"
      : state === "connecting" || state === "reconnecting"
        ? "pending"
        : state === "error"
          ? "error"
          : "idle";

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          <Select value={filterType} onValueChange={setFilterType}>
            <SelectTrigger className="h-8 w-[180px] font-mono text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {EVENT_TYPES.map((et) => (
                  <SelectItem key={et} value={et} className="font-mono text-xs">
                    {et}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <StateBadge state={statusTone} label={paused ? "paused" : state} />
        </div>

        <div className="flex items-center gap-2">
          {state === "error" && (
            <Button variant="secondary" size="sm" onClick={retry}>
              Retry
            </Button>
          )}
          <Button variant="secondary" size="sm" onClick={() => setPaused((p) => !p)}>
            <HugeiconsIcon
              icon={paused ? PlayIcon : PauseIcon}
              data-icon="inline-start"
              strokeWidth={1.75}
            />
            {paused ? "Resume" : "Pause"}
          </Button>
          <Button variant="ghost" size="icon-sm" aria-label="Clear events" onClick={clear}>
            <HugeiconsIcon icon={Delete02Icon} strokeWidth={1.75} />
          </Button>
        </div>
      </div>

      {error && state === "error" && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
          {error}
        </div>
      )}

      <div className="rounded-lg border bg-card shadow-card">
        {events.length === 0 ? (
          <div className="py-12 text-center text-xs text-muted-foreground">
            No events
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 w-24 text-xs">Time</TableHead>
                <TableHead className="h-8 text-xs">Type</TableHead>
                <TableHead className="h-8 text-xs">Resource</TableHead>
                <TableHead className="h-8 text-xs">Status</TableHead>
                <TableHead className="h-8 text-xs">Message</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {events.map((evt, idx) => (
                <TableRow key={evt.id ?? `${evt.ts}-${idx}`}>
                  <TableCell className="py-2 font-mono text-[11px] tabular-nums text-muted-foreground">
                    {evt.ts ? evt.ts.slice(11, 19) : "--:--:--"}
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs">{evt.type ?? "—"}</TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {evt.resource
                      ? `${evt.resource}${evt.resource_id ? `:${evt.resource_id.slice(0, 6)}` : ""}`
                      : "—"}
                  </TableCell>
                  <TableCell className="py-2">
                    {evt.status ? <StateBadge state={evt.status} /> : "—"}
                  </TableCell>
                  <TableCell className="max-w-[360px] truncate py-2 font-mono text-xs text-muted-foreground">
                    {evt.message ?? "—"}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  );
}
