import type { EngineConnectionState } from "@/lib/engine-status";
import { cn } from "@/lib/utils";

const STATE_STYLES: Record<EngineConnectionState, { dot: string; label: string }> = {
  connected: {
    dot: "bg-status-connected",
    label: "Connected",
  },
  unconfigured: {
    dot: "bg-status-unconfigured",
    label: "Unconfigured",
  },
  unreachable: {
    dot: "bg-status-unreachable",
    label: "Unreachable",
  },
};

export function getStatusLabel(state: EngineConnectionState): string {
  return STATE_STYLES[state].label;
}

export function StatusDot({
  state,
  className,
}: {
  state: EngineConnectionState;
  className?: string;
}) {
  return (
    <span
      className={cn("relative inline-flex size-2 shrink-0 items-center justify-center", className)}
      aria-hidden="true"
    >
      {state === "connected" && (
        <span className="absolute inline-flex size-full animate-ping rounded-full bg-status-connected opacity-40 motion-reduce:hidden" />
      )}
      <span className={cn("relative inline-flex size-2 rounded-full", STATE_STYLES[state].dot)} />
    </span>
  );
}
