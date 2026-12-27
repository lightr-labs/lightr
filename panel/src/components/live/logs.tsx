"use client";

import {
  Delete02Icon,
  PauseIcon,
  PlayIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useEffect, useMemo, useRef, useState } from "react";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Segment } from "@/components/ui/segment";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import type { components } from "@/lib/api/schema";
import { useServiceJobs, useServices } from "@/lib/api/workloads";
import { useStream } from "@/lib/stream";
import { cn } from "@/lib/utils";

type LogLine = components["schemas"]["LogLine"];

type SourceKind = "service" | "job";
type Channel = "all" | "stdout" | "stderr";

export function LogsPanel({
  initialServiceId,
  initialJobId,
}: {
  initialServiceId?: string;
  initialJobId?: string;
}) {
  const { data: services = [] } = useServices();
  const [source, setSource] = useState<SourceKind>(initialJobId ? "job" : "service");
  const [serviceId, setServiceId] = useState(initialServiceId ?? "");
  const [jobId, setJobId] = useState(initialJobId ?? "");
  const [channel, setChannel] = useState<Channel>("all");
  const [tail, setTail] = useState("200");
  const [search, setSearch] = useState("");
  const [following, setFollowing] = useState(true);

  const effectiveServiceId = serviceId || services[0]?.id || "";
  const { data: jobs = [] } = useServiceJobs(effectiveServiceId);
  const effectiveJobId = jobId || jobs[0]?.id || "";

  const url = useMemo(() => {
    if (source === "job") {
      if (!effectiveJobId) return null;
      return `/api/engine/v1/jobs/${encodeURIComponent(effectiveJobId)}/stream`;
    }
    if (!effectiveServiceId) return null;
    const qs = new URLSearchParams({
      tail,
      follow: following ? "true" : "false",
      stream: channel,
    });
    if (search.trim()) qs.set("search", search.trim());
    return `/api/engine/v1/services/${encodeURIComponent(effectiveServiceId)}/logs?${qs.toString()}`;
  }, [source, effectiveServiceId, effectiveJobId, tail, following, channel, search]);

  const { items, state, error, clear, retry } = useStream<LogLine>({
    url,
    enabled: Boolean(url),
    maxItems: 1000,
    reconnect: following && source === "service",
  });

  const rows = useMemo(() => {
    return items.filter((item) => {
      if (item.event === "heartbeat") return false;
      if (channel !== "all" && item.stream && item.stream !== channel) return false;
      if (source === "job" && search.trim()) {
        return (item.line ?? "").toLowerCase().includes(search.trim().toLowerCase());
      }
      return true;
    });
  }, [items, channel, source, search]);

  const scrollRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!following || !scrollRef.current) return;
    scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
  }, [rows.length, following]);

  const statusTone =
    state === "live"
      ? "running"
      : state === "connecting" || state === "reconnecting"
        ? "pending"
        : state === "error"
          ? "error"
          : "idle";

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-2">
          <Segment
            ariaLabel="Log source"
            value={source}
            onValueChange={setSource}
            options={[
              { value: "service", label: "Container" },
              { value: "job", label: "Build job" },
            ]}
          />

          <Select value={effectiveServiceId} onValueChange={(v) => { setServiceId(v); setJobId(""); }}>
            <SelectTrigger className="h-9 w-full text-xs sm:w-[180px]">
              <SelectValue placeholder="Select service" />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {services.map((s) => (
                  <SelectItem key={s.id} value={s.id}>
                    {s.name}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>

          {source === "job" && (
            <Select value={effectiveJobId} onValueChange={setJobId}>
              <SelectTrigger className="h-9 w-full font-mono text-xs sm:w-[180px]">
                <SelectValue placeholder="Select job" />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {jobs.map((j) => (
                    <SelectItem key={j.id} value={j.id} className="font-mono text-xs">
                      {j.id.slice(0, 8)} · {j.status}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          )}

          {source === "service" && (
            <Select value={tail} onValueChange={setTail}>
              <SelectTrigger className="h-9 w-[100px] font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="50" className="font-mono text-xs">50</SelectItem>
                  <SelectItem value="200" className="font-mono text-xs">200</SelectItem>
                  <SelectItem value="500" className="font-mono text-xs">500</SelectItem>
                  <SelectItem value="1000" className="font-mono text-xs">1000</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          )}
        </div>

        <div className="flex items-center gap-2">
          <StateBadge state={statusTone} label={state} />
          <Button
            variant="secondary"
            size="sm"
            onClick={() => setFollowing((f) => !f)}
          >
            <HugeiconsIcon
              icon={following ? PauseIcon : PlayIcon}
              data-icon="inline-start"
              strokeWidth={1.75}
            />
            {following ? "Pause" : "Follow"}
          </Button>
          <Button variant="ghost" size="icon-sm" aria-label="Clear logs" onClick={clear}>
            <HugeiconsIcon icon={Delete02Icon} strokeWidth={1.75} />
          </Button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Segment
          ariaLabel="Log stream filter"
          value={channel}
          onValueChange={setChannel}
          options={[
            { value: "all", label: "all" },
            { value: "stdout", label: "stdout" },
            { value: "stderr", label: "stderr" },
          ]}
        />
        <div className="relative min-w-[200px] flex-1">
          <HugeiconsIcon
            icon={Search01Icon}
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
            strokeWidth={1.75}
          />
          <Input
            placeholder="Filter regex or text"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="h-9 pl-8 font-mono text-xs"
          />
        </div>
        {(state === "error" || state === "closed") && (
          <Button variant="secondary" size="sm" onClick={retry}>
            Retry
          </Button>
        )}
      </div>

      {error && state === "error" && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
          {error}
        </div>
      )}

      <div
        ref={scrollRef}
        className="h-[52vh] min-h-[280px] max-h-[520px] overflow-auto rounded-lg border bg-card p-3 font-mono text-[11px] leading-5 shadow-card sm:h-[440px]"
      >
        {rows.length === 0 ? (
          <div className="flex h-full items-center justify-center text-muted-foreground">
            {url ? "Waiting for output" : "Select a target"}
          </div>
        ) : (
          <div className="flex flex-col">
            {rows.map((row, idx) => (
              <div
                key={`${row.seq ?? idx}-${row.ts}`}
                className="flex items-start gap-2.5 border-b border-transparent py-0.5 hover:bg-muted/40"
              >
                <span className="shrink-0 tabular-nums text-muted-foreground">
                  {row.ts ? row.ts.slice(11, 19) : "--:--:--"}
                </span>
                {row.stage && (
                  <span className="shrink-0 text-muted-foreground">[{row.stage}]</span>
                )}
                <span
                  className={cn(
                    "shrink-0 w-10 uppercase",
                    row.stream === "stderr" ? "text-status-unreachable" : "text-muted-foreground",
                  )}
                >
                  {row.stream === "stderr" ? "err" : "out"}
                </span>
                <span className="min-w-0 flex-1 whitespace-pre-wrap break-all text-foreground">
                  {row.line}
                </span>
              </div>
            ))}
          </div>
        )}
      </div>
    </div>
  );
}
