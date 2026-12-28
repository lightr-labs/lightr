"use client";

import { useQueryClient } from "@tanstack/react-query";

import { useStream } from "@/lib/stream";

interface BusEventFrame {
  id?: string;
  org_id?: string;
  type?: string;
  resource?: string;
  resource_id?: string;
  status?: string;
  meta?: Record<string, unknown>;
}

/**
 * Maintains one persistent NDJSON event stream per active organization over the
 * local server connection and invalidates React Query caches immediately when
 * engine state changes — zero polling latency.
 */
export function LiveEventBridge({ orgId }: { orgId?: string }) {
  const qc = useQueryClient();

  useStream<BusEventFrame>({
    url: orgId
      ? `/api/engine/v1/events/stream?org_id=${encodeURIComponent(orgId)}`
      : "/api/engine/v1/events/stream",
    enabled: true,
    maxItems: 1,
    reconnect: true,
    resetOnReconnect: false,
    onItem: (evt) => {
      const kind = (evt.type || "").toLowerCase();
      if (!kind || kind === "heartbeat" || kind === "ping") return;

      if (kind.startsWith("service.") || kind.startsWith("container.")) {
        void qc.invalidateQueries({ queryKey: ["services"] });
        void qc.invalidateQueries({ queryKey: ["service"] });
        void qc.invalidateQueries({ queryKey: ["service-connection"] });
        void qc.invalidateQueries({ queryKey: ["domains"] });
        void qc.invalidateQueries({ queryKey: ["domains-meta"] });
        return;
      }
      if (kind.startsWith("job.")) {
        void qc.invalidateQueries({ queryKey: ["jobs"] });
        void qc.invalidateQueries({ queryKey: ["service-jobs"] });
        void qc.invalidateQueries({ queryKey: ["builds"] });
        void qc.invalidateQueries({ queryKey: ["services"] });
        void qc.invalidateQueries({ queryKey: ["service"] });
        void qc.invalidateQueries({ queryKey: ["domains"] });
        void qc.invalidateQueries({ queryKey: ["domains-meta"] });
        return;
      }
      if (kind.startsWith("domain.")) {
        void qc.invalidateQueries({ queryKey: ["domains"] });
        void qc.invalidateQueries({ queryKey: ["domains-meta"] });
        void qc.invalidateQueries({ queryKey: ["preview-domain"] });
        void qc.invalidateQueries({ queryKey: ["database-domain"] });
        void qc.invalidateQueries({ queryKey: ["service-connection"] });
        return;
      }
      if (kind.startsWith("backup.")) {
        void qc.invalidateQueries({ queryKey: ["backups"] });
        void qc.invalidateQueries({ queryKey: ["jobs"] });
        return;
      }
      if (kind.startsWith("schedule.")) {
        void qc.invalidateQueries({ queryKey: ["schedules"] });
        void qc.invalidateQueries({ queryKey: ["jobs"] });
        return;
      }
      if (kind.startsWith("node.")) {
        void qc.invalidateQueries({ queryKey: ["nodes"] });
        return;
      }
      if (kind.startsWith("monitor.")) {
        void qc.invalidateQueries({ queryKey: ["monitor"] });
      }
    },
  });

  return null;
}
