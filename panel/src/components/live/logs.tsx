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
const ERR_RE =
  /\b(fatal|panic|crit(?:ical)?|error|exception|operation not permitted|permission denied)\b|\bexit(?:ed)?\s+(?:with\s+)?(?:code|status)\s+[1-9]\d*\b|^err\b|\berr:/i;
const WARN_RE = /\b(warn|warning)\b/i;
const INFO_RE = /\b(log|info|notice|hint|debug)\s*:/i;

function normalizeLogLine(row: LogLine): { time: string; message: string } {
  const raw = row.line ?? "";
  const m = LEADING_TS_RE.exec(raw);
  const effectiveTs = m ? (m[1] ?? "") : (row.ts ?? "");
  const message = m ? (m[2] ?? "") : raw;
  const time = effectiveTs && effectiveTs.length >= 19 ? effectiveTs.slice(11, 19) : "--:--:--";
  return { time, message };
}

function classifySeverity(
  stream: string | undefined,
  message: string,
): { level: "error" | "warn" | "info"; badge: string; badgeClass: string; textClass: string } {
  if (ERR_RE.test(message)) {
    return { level: "error", badge: "ERR", badgeClass: "text-rose-400", textClass: "text-rose-400" };
  }
  if (WARN_RE.test(message)) {
    return { level: "warn", badge: "WARN", badgeClass: "text-amber-400", textClass: "text-amber-300" };
  }
  if (INFO_RE.test(message)) {
    return { level: "info", badge: "LOG", badgeClass: "text-zinc-500", textClass: "text-zinc-200" };
  }
  if (stream === "stderr") {
    return { level: "info", badge: "LOG", badgeClass: "text-zinc-400", textClass: "text-zinc-200" };
  }
  return { level: "info", badge: "OUT", badgeClass: "text-zinc-500", textClass: "text-zinc-200" };
}

export function LogsPanel({
  initialServiceId,
  initialJobId,
  hasContainer,
  serviceState,
  onRetryDeploy,
  retryDeployPending,
}: {
  initialServiceId?: string;
  initialJobId?: string;
  hasContainer?: boolean;
  serviceState?: string;
  onRetryDeploy?: () => void;
  retryDeployPending?: boolean;
}) {
  const { data: services = [] } = useServices();
  const [pickedSource, setPickedSource] = useState<SourceKind | null>(null);
  const [serviceId, setServiceId] = useState(initialServiceId ?? "");
  const [pickedJobId, setPickedJobId] = useState("");
  const [channel, setChannel] = useState<Channel>("all");
  const [tail, setTail] = useState("200");
  const [search, setSearch] = useState("");
  const [following, setFollowing] = useState(true);
  const [wrap, setWrap] = useState(true);
  const [showTimestamps, setShowTimestamps] = useState(true);

  const effectiveServiceId = initialServiceId || serviceId || services[0]?.id || "";
  const { data: jobs = [] } = useServiceJobs(effectiveServiceId);
  const autoPreferJob =
    Boolean(initialJobId) ||
    (jobs.length > 0 &&
      (hasContainer === false ||
        serviceState === "queued" ||
        serviceState === "building" ||
        serviceState === "deploying" ||
        serviceState === "failed"));
  const source: SourceKind = pickedSource ?? (autoPreferJob ? "job" : "service");
  const effectiveJobId = pickedJobId || initialJobId || jobs[0]?.id || "";
  const selectedJob = jobs.find((j) => j.id === effectiveJobId);

  const url = useMemo(() => {
    if (source === "job") {
      if (!effectiveJobId) return null;
      return `/api/engine/v1/jobs/${encodeURIComponent(effectiveJobId)}/stream`;
    }
    if (!effectiveServiceId) return null;
    if (hasContainer === false) return null;
    const qs = new URLSearchParams({
      tail,
      follow: following ? "true" : "false",
      stream: "all",
    });
    if (search.trim()) qs.set("search", search.trim());
    return `/api/engine/v1/services/${encodeURIComponent(effectiveServiceId)}/logs?${qs.toString()}`;
  }, [source, effectiveServiceId, effectiveJobId, hasContainer, tail, following, search]);

  const { items, state, error, clear, retry } = useStream<LogLine>({
    url,
    enabled: Boolean(url),
    maxItems: 1000,
    reconnect:
      following &&
      (source === "service" ||
        !selectedJob ||
        selectedJob.status === "running" ||
        selectedJob.status === "queued"),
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
      const { message } = normalizeLogLine(item);
      if (channel !== "all") {
        const sev = classifySeverity(item.stream, message);
        if (channel === "stderr" && sev.level !== "error") return false;
        if (channel === "stdout" && sev.level === "error") return false;
      }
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
        const sev = classifySeverity(row.stream, message);
        const prefix = showTimestamps ? `${time} ` : "";
        return `${prefix}[${sev.badge}] ${message}`;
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
    !following
      ? "idle"
      : source === "job" && state === "closed"
        ? "idle"
        : state === "live" || state === "paused"
          ? "running"
          : state === "connecting" || state === "reconnecting"
            ? "pending"
            : state === "error"
              ? "error"
              : "idle";

  const statusLabel =
    !following
      ? "Paused"
      : source === "job" && state === "closed"
        ? "Complete"
        : state === "live" || state === "paused"
          ? "Live"
          : state;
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
            onValueChange={(next) => {
              setPickedSource(next as SourceKind);
            }}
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
                setPickedJobId("");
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
            <Select value={effectiveJobId} onValueChange={setPickedJobId}>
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
            <StateBadge state={statusTone} label={statusLabel} />
            {(state === "error" || state === "closed") && (
              <Button
                variant="outline"
                size="xs"
                onClick={() => {
                  if (source === "job" && selectedJob?.status === "failed" && onRetryDeploy) {
                    onRetryDeploy();
                    return;
                  }
                  if (source === "service" && hasContainer === false && jobs.length > 0) {
                    setPickedSource("job");
                    return;
                  }
                  retry();
                }}
              >
                {source === "job" && selectedJob?.status === "failed" && onRetryDeploy
                  ? "Retry deploy"
                  : "Retry"}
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
              {following ? "Pause" : "Resume"}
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

      {((error && state === "error") ||
        (source === "service" && hasContainer === false) ||
        (source === "job" && selectedJob?.status === "failed")) && (
        <div className="flex flex-wrap items-center justify-between gap-2 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
          <span className="font-mono break-words">
            {source === "service" && hasContainer === false
              ? "No active container yet. Switch to Build job logs to inspect the latest deploy output."
              : source === "job" && selectedJob?.status === "failed"
                ? `Build job ${selectedJob.id.slice(0, 8)} failed. Inspect error output below or retry deploy.`
                : error}
          </span>
          <div className="flex items-center gap-1.5">
            {source === "service" && jobs.length > 0 && (
              <Button
                variant="outline"
                size="xs"
                onClick={() => {
                  setPickedSource("job");
                }}
              >
                View build logs
              </Button>
            )}
            {onRetryDeploy && (
              <Button
                variant="outline"
                size="xs"
                disabled={retryDeployPending}
                onClick={onRetryDeploy}
              >
                Retry deploy
              </Button>
            )}
          </div>
        </div>
      )}

      <div
        ref={scrollRef}
        className="h-[52vh] min-h-[280px] max-h-[560px] overflow-auto rounded-lg border border-zinc-800 bg-[#09090b] p-3 font-mono text-[11.5px] leading-5 text-zinc-200 shadow-card sm:h-[460px]"
      >
        {rows.length === 0 ? (
          <div className="flex h-full flex-col items-center justify-center gap-2 text-zinc-500">
            <span>
              {source === "job" && selectedJob?.status === "queued"
                ? `Queued${selectedJob.queue_position ? ` (#${selectedJob.queue_position})` : ""} — waiting for active deploy to finish`
                : source === "service" && hasContainer === false
                  ? jobs.length > 0
                    ? "No active container yet — build logs are available under Build job."
                    : "No active container yet. Click Deploy or Start to run the initial build."
                  : url
                    ? "Waiting for output"
                    : "No active build or container logs yet"}
            </span>
          </div>
        ) : (
          <div className="flex flex-col">
            {rows.map((row, idx) => {
              const { time, message } = normalizeLogLine(row);
              const sev = classifySeverity(row.stream, message);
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
                      "w-10 shrink-0 select-none text-[10.5px] font-medium uppercase",
                      sev.badgeClass,
                    )}
                  >
                    {sev.badge}
                  </span>
                  <span
                    className={cn(
                      "min-w-0 flex-1",
                      wrap ? "whitespace-pre-wrap break-words" : "whitespace-pre",
                      sev.textClass,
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
