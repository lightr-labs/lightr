"use client";

import {
  Copy01Icon,
  Delete02Icon,
  Download04Icon,
  PauseIcon,
  PlayIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useEffect, useMemo, useRef, useState } from "react";
import { toast } from "sonner";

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

const LEADING_TS_RE = /^(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(?:\.\d+)?Z)\s+(.*)$/;
const WARN_RE = /\b(warn|warning)\b/i;
const ERR_RE = /\b(err|error|fatal|panic|operation not permitted|permission denied|exception)\b/i;

function normalizeLogLine(row: LogLine): { time: string; message: string } {
  const raw = row.line ?? "";
  const m = LEADING_TS_RE.exec(raw);
  const effectiveTs = m ? (m[1] ?? "") : (row.ts ?? "");
  const message = m ? (m[2] ?? "") : raw;
  const time = effectiveTs && effectiveTs.length >= 19 ? effectiveTs.slice(11, 19) : "--:--:--";
  return { time, message };
}

function lineToneClass(stream: string | undefined, message: string): string {
  if (ERR_RE.test(message)) return "text-rose-400";
  if (WARN_RE.test(message)) return "text-amber-300";
  if (stream === "stderr") return "text-rose-300/90";
  return "text-zinc-200";
}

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
  const [wrap, setWrap] = useState(true);
  const [showTimestamps, setShowTimestamps] = useState(true);

  const effectiveServiceId = initialServiceId || serviceId || services[0]?.id || "";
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
    resetOnReconnect: true,
    dedupeKey: (item) => {
      if (item.event === "heartbeat") return null;
      return `${item.seq ?? ""}|${item.ts ?? ""}|${item.stream ?? ""}|${item.line ?? ""}`;
    },
  });

  const rows = useMemo(() => {
    const needle = search.trim().toLowerCase();
    return items.filter((item) => {
      if (item.event === "heartbeat") return false;
      if (channel !== "all" && item.stream && item.stream !== channel) return false;
      if (source === "job" && needle) {
        return (item.line ?? "").toLowerCase().includes(needle);
      }
      return true;
    });
  }, [items, channel, source, search]);

  const scrollRef = useRef<HTMLDivElement | null>(null);
  useEffect(() => {
    if (!following || !scrollRef.current) return;
    scrollRef.current.scrollTop = scrollRef.current.scrollHeight;
  }, [rows.length, following]);

  const buildPlainText = () =>
    rows
      .map((row) => {
        const { time, message } = normalizeLogLine(row);
        const prefix = showTimestamps ? `${time} ` : "";
        return `${prefix}[${row.stream === "stderr" ? "ERR" : "OUT"}] ${message}`;
      })
      .join("\n");

  const copyLogs = async () => {
    try {
      await navigator.clipboard.writeText(buildPlainText());
      toast.success("Logs copied.");
    } catch {
      toast.error("Copy failed.");
    }
  };

  const downloadLogs = () => {
    const blob = new Blob([buildPlainText()], { type: "text/plain;charset=utf-8" });
    const dlUrl = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = dlUrl;
    a.download = `${effectiveServiceId || "logs"}-${source}.log`;
    a.click();
    URL.revokeObjectURL(dlUrl);
  };

  const statusTone =
    state === "live"
      ? "running"
      : state === "connecting" || state === "reconnecting"
        ? "pending"
        : state === "error"
          ? "error"
          : "idle";

  const showServicePicker = !initialServiceId && services.length > 0;
  const showJobPicker = source === "job" && jobs.length > 0;

  return (
    <div className="flex flex-col gap-3">
      {/* Unified responsive toolbar */}
      <div className="flex flex-col gap-2 rounded-lg border border-border bg-card px-3 py-2.5 shadow-card xl:flex-row xl:items-center xl:justify-between">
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

          <Segment
            ariaLabel="Log stream filter"
            value={channel}
            onValueChange={setChannel}
            options={[
              { value: "all", label: "all" },
              { value: "stdout", label: "out" },
              { value: "stderr", label: "err" },
            ]}
          />

          {showServicePicker && (
            <Select
              value={effectiveServiceId}
              onValueChange={(v) => {
                setServiceId(v);
                setJobId("");
              }}
            >
              <SelectTrigger className="h-8 w-full text-xs sm:w-[170px]">
                <SelectValue placeholder="Select service" />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {services.map((s) => (
                    <SelectItem key={s.id} value={s.id} className="text-xs">
                      {s.name || s.code}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          )}

          {showJobPicker && (
            <Select value={effectiveJobId} onValueChange={setJobId}>
              <SelectTrigger className="h-8 w-full font-mono text-xs sm:w-[165px]">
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
              <SelectTrigger className="h-8 w-[84px] font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="100" className="font-mono text-xs">100</SelectItem>
                  <SelectItem value="200" className="font-mono text-xs">200</SelectItem>
                  <SelectItem value="500" className="font-mono text-xs">500</SelectItem>
                  <SelectItem value="1000" className="font-mono text-xs">1000</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          )}

          <div className="relative min-w-[160px] flex-1 sm:w-[180px] sm:flex-none">
            <HugeiconsIcon
              icon={Search01Icon}
              className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
              strokeWidth={1.75}
            />
            <Input
              placeholder="Filter regex or text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              className="h-8 pl-8 font-mono text-xs"
            />
          </div>
        </div>

        <div className="flex flex-wrap items-center justify-between gap-2 xl:justify-end">
          <div className="flex items-center gap-2">
            <StateBadge state={statusTone} label={state} />
            {(state === "error" || state === "closed") && (
              <Button variant="outline" size="xs" onClick={retry}>
                Retry
              </Button>
            )}
          </div>
          <div className="flex items-center gap-1">
            <Button
              variant="secondary"
              size="sm"
              className="h-8"
              onClick={() => setFollowing((f) => !f)}
            >
              <HugeiconsIcon
                icon={following ? PauseIcon : PlayIcon}
                data-icon="inline-start"
                strokeWidth={1.75}
              />
              {following ? "Pause" : "Follow"}
            </Button>
            <Button
              variant={wrap ? "secondary" : "ghost"}
              size="sm"
              className="h-8"
              onClick={() => setWrap((w) => !w)}
            >
              Wrap
            </Button>
            <Button
              variant={showTimestamps ? "secondary" : "ghost"}
              size="sm"
              className="h-8"
              onClick={() => setShowTimestamps((t) => !t)}
            >
              Time
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Copy logs" onClick={() => void copyLogs()}>
              <HugeiconsIcon icon={Copy01Icon} strokeWidth={1.75} />
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Download logs" onClick={downloadLogs}>
              <HugeiconsIcon icon={Download04Icon} strokeWidth={1.75} />
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Clear logs" onClick={clear}>
              <HugeiconsIcon icon={Delete02Icon} strokeWidth={1.75} />
            </Button>
          </div>
        </div>
      </div>

      {error && state === "error" && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
          {error}
        </div>
      )}

      <div
        ref={scrollRef}
        className="h-[52vh] min-h-[280px] max-h-[560px] overflow-auto rounded-lg border border-zinc-800 bg-[#09090b] p-3 font-mono text-[11.5px] leading-5 text-zinc-200 shadow-card sm:h-[460px]"
      >
        {rows.length === 0 ? (
          <div className="flex h-full items-center justify-center text-zinc-500">
            {url ? "Waiting for output" : "No active target selected"}
          </div>
        ) : (
          <div className="flex flex-col">
            {rows.map((row, idx) => {
              const { time, message } = normalizeLogLine(row);
              return (
                <div
                  key={`${row.seq ?? idx}-${time}-${idx}`}
                  className="flex items-start gap-2.5 rounded-sm px-1 py-0.5 hover:bg-zinc-900/80"
                >
                  {showTimestamps && (
                    <span className="shrink-0 select-none tabular-nums text-zinc-500">
                      {time}
                    </span>
                  )}
                  {row.stage && (
                    <span className="shrink-0 text-sky-400/90">[{row.stage}]</span>
                  )}
                  <span
                    className={cn(
                      "w-8 shrink-0 select-none text-[10.5px] font-medium uppercase",
                      row.stream === "stderr" ? "text-rose-400" : "text-zinc-500",
                    )}
                  >
                    {row.stream === "stderr" ? "ERR" : "OUT"}
                  </span>
                  <span
                    className={cn(
                      "min-w-0 flex-1",
                      wrap ? "whitespace-pre-wrap break-words" : "whitespace-pre",
                      lineToneClass(row.stream, message),
                    )}
                  >
                    {message}
                  </span>
                </div>
              );
            })}
          </div>
        )}
      </div>
    </div>
  );
}
