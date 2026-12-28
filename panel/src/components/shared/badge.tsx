import { cn } from "@/lib/utils";

type Tone = "ok" | "warn" | "err" | "idle";

const DOT_CLASS: Record<Tone, string> = {
  ok: "bg-status-connected",
  warn: "bg-status-unconfigured",
  err: "bg-status-unreachable",
  idle: "bg-muted-foreground/45",
};

const TEXT_CLASS: Record<Tone, string> = {
  ok: "text-foreground",
  warn: "text-status-unconfigured",
  err: "text-status-unreachable",
  idle: "text-muted-foreground",
};

function toneForState(state: string): Tone {
  const s = state.toLowerCase();
  if (
    s === "running" ||
    s === "succeeded" ||
    s === "verified" ||
    s === "active" ||
    s === "connected" ||
    s === "ok"
  ) {
    return "ok";
  }
  if (
    s === "queued" ||
    s === "pending" ||
    s === "building" ||
    s === "deploying" ||
    s === "redeploying" ||
    s === "restarting" ||
    s === "issuing" ||
    s === "unconfigured" ||
    s === "cloudflare_proxied"
  ) {
    return "warn";
  }
  if (
    s === "failed" ||
    s === "error" ||
    s === "crashloop" ||
    s === "oom_killed" ||
    s === "unreachable" ||
    s === "mismatch" ||
    s === "nxdomain" ||
    s === "caa_blocked"
  ) {
    return "err";
  }
  return "idle";
}

export function StateBadge({
  state,
  label,
  queuePosition,
  className,
}: {
  state: string;
  label?: string;
  queuePosition?: number;
  className?: string;
}) {
  const tone = toneForState(state);
  const resolvedLabel =
    label ??
    (state.toLowerCase() === "queued" && queuePosition && queuePosition > 0
      ? `Queued (#${queuePosition})`
      : state);
  const sLower = state.toLowerCase();
  const isBusy =
    sLower === "building" ||
    sLower === "deploying" ||
    sLower === "redeploying" ||
    sLower === "restarting" ||
    sLower === "issuing";
  return (
    <span
      className={cn(
        "inline-flex w-fit shrink-0 items-center gap-1.5 text-xs font-medium capitalize whitespace-nowrap tabular-nums",
        TEXT_CLASS[tone],
        className,
      )}
    >
      <span
        className={cn("size-1.5 shrink-0 rounded-full", DOT_CLASS[tone], isBusy && "animate-pulse")}
        aria-hidden="true"
      />
      <span>{resolvedLabel}</span>
    </span>
  );
}
