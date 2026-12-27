import { Badge } from "@/components/ui/badge";
import { cn } from "@/lib/utils";

type Tone = "ok" | "warn" | "err" | "idle";

const DOT_CLASS: Record<Tone, string> = {
  ok: "bg-status-connected",
  warn: "bg-status-unconfigured",
  err: "bg-status-unreachable",
  idle: "bg-muted-foreground/50",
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
    s === "unconfigured" ||
    s === "cloudflare_proxied"
  ) {
    return "warn";
  }
  if (
    s === "failed" ||
    s === "error" ||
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
  className,
}: {
  state: string;
  label?: string;
  className?: string;
}) {
  const tone = toneForState(state);
  return (
    <Badge
      variant="outline"
      className={cn("h-6 gap-1.5 px-2 font-mono text-[11px] font-normal", className)}
    >
      <span
        className={cn("size-1.5 shrink-0 rounded-full", DOT_CLASS[tone])}
        aria-hidden="true"
      />
      <span>{label ?? state}</span>
    </Badge>
  );
}
