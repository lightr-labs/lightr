"use client";

import { useQuery } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

export function useHostMetrics(opts?: { enabled?: boolean; poll?: boolean }) {
  return useQuery<S["HostMetrics"], ApiError>({
    queryKey: ["system-metrics"],
    enabled: opts?.enabled ?? true,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/system/metrics");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    refetchInterval: opts?.poll ? 10_000 : false,
    refetchIntervalInBackground: false,
    staleTime: 15_000,
  });
}

export function useServiceStats(serviceId: string | null) {
  return useQuery<Record<string, unknown>, ApiError>({
    queryKey: ["service-stats", serviceId ?? ""],
    enabled: Boolean(serviceId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/services/{id}/stats", {
        params: { path: { id: serviceId ?? "" } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    refetchInterval: 5_000,
    refetchIntervalInBackground: false,
    staleTime: 4_000,
  });
}

export interface WsTarget {
  url: string;
}

export async function resolveWsTarget(
  kind: "exec" | "console" | "node",
  targetId: string,
): Promise<WsTarget> {
  const qs =
    kind === "node"
      ? new URLSearchParams({ kind, node_id: targetId || "local" })
      : new URLSearchParams({ kind, service_id: targetId });
  const res = await fetch(`/api/ws?${qs.toString()}`, {
    method: "GET",
    cache: "no-store",
  });
  const payload = (await res.json()) as { url?: string; error?: string };
  if (!res.ok || !payload.url) {
    throw new Error(payload.error || `HTTP ${res.status}`);
  }
  return { url: payload.url };
}
