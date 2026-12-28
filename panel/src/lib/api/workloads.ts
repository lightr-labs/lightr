"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

export const WORKLOAD_KEYS = {
  services: (kind?: string, orgId?: string) =>
    ["services", kind ?? "all", orgId ?? "all"] as const,
  service: (id: string) => ["service", id] as const,
  builds: (id: string) => ["builds", id] as const,
  envs: (serviceId?: string, orgId?: string) =>
    ["envs", serviceId ?? "", orgId ?? ""] as const,
  jobs: (serviceId: string) => ["jobs", serviceId] as const,
  domains: (serviceId?: string) => ["domains", serviceId ?? "all"] as const,
  rules: (domainId?: string) => ["rules", domainId ?? "global"] as const,
  previewDomain: ["preview-domain"] as const,
};

export function useServices(kind?: string, orgId?: string, q?: string) {
  return useQuery<S["ServiceDTO"][], ApiError>({
    queryKey: [...WORKLOAD_KEYS.services(kind, orgId), q ?? ""],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/services", {
        params: {
          query: {
            kind: kind || undefined,
            org_id: orgId || undefined,
            q: q || undefined,
            limit: 100,
          },
        },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.services;
    },
    staleTime: 20_000,
    refetchInterval: (query) => {
      const list = query.state.data ?? [];
      return list.some(
        (sv) =>
          sv.state === "queued" ||
          sv.state === "building" ||
          sv.state === "deploying" ||
          (sv.queue_position ?? 0) > 0,
      )
        ? 3_000
        : false;
    },
  });
}

export function useService(id: string) {
  return useQuery<S["ServiceDTO"], ApiError>({
    queryKey: WORKLOAD_KEYS.service(id),
    enabled: Boolean(id),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/services/{id}", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: 15_000,
    refetchInterval: (query) => {
      const sv = query.state.data;
      if (!sv) return false;
      return sv.state === "queued" ||
        sv.state === "building" ||
        sv.state === "deploying" ||
        (sv.queue_position ?? 0) > 0
        ? 3_000
        : false;
    },
  });
}

export function useCreateService() {
  const qc = useQueryClient();
  return useMutation<
    S["ServiceDTO"] | { service: S["ServiceDTO"]; domain?: S["DomainDTO"] },
    ApiError,
    {
      org_id?: string;
      kind: string;
      engine: string;
      name: string;
      environment?: string;
      port?: number;
      auto_port?: boolean;
      image?: string;
      provider_id?: string;
      registry_id?: string;
      spec_json?: string;
      magic_domain?: boolean;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/services", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useUpdateService() {
  const qc = useQueryClient();
  return useMutation<
    S["ServiceDTO"],
    ApiError,
    {
      id: string;
      name?: string;
      environment?: string;
      engine?: string;
      port?: number;
      auto_port?: boolean;
      image?: string;
    }
  >({
    mutationFn: async ({ id, ...body }) => {
      const { data, error, response } = await engineClient.PATCH("/v1/services/{id}", {
        params: { path: { id } },
        body,
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async (vars) => {
      await qc.cancelQueries({ queryKey: ["services"] });
      const previous = qc.getQueriesData<S["ServiceDTO"][]>({ queryKey: ["services"] });
      qc.setQueriesData<S["ServiceDTO"][]>({ queryKey: ["services"] }, (old) =>
        old?.map((s) => (s.id === vars.id ? { ...s, ...vars } : s)),
      );
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: Array<[readonly unknown[], S["ServiceDTO"][] | undefined]> } | undefined)?.previous;
      prev?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: (_, __, vars) => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.service(vars.id) });
    },
  });
}

export function useDeleteService() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/services/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["services"] });
      const previous = qc.getQueriesData<S["ServiceDTO"][]>({ queryKey: ["services"] });
      qc.setQueriesData<S["ServiceDTO"][]>({ queryKey: ["services"] }, (old) =>
        old?.filter((s) => s.id !== id),
      );
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: Array<[readonly unknown[], S["ServiceDTO"][] | undefined]> } | undefined)?.previous;
      prev?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["domains"] });
    },
  });
}

export function useServiceAction() {
  const qc = useQueryClient();
  return useMutation<S["ServiceDTO"], ApiError, { id: string; action: "start" | "stop" | "restart" }>({
    mutationFn: async ({ id, action }) => {
      const path =
        action === "start"
          ? "/v1/services/{id}/start"
          : action === "stop"
            ? "/v1/services/{id}/stop"
            : "/v1/services/{id}/restart";
      const { data, error, response } = await engineClient.POST(path, {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
    },
  });
}

export function useDeployService() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, { id: string; noCache?: boolean }>({
    mutationFn: async ({ id, noCache }) => {
      const { data, error, response } = await engineClient.POST("/v1/services/{id}/deploy", {
        params: { path: { id } },
        body: { no_cache: Boolean(noCache) },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.builds(vars.id) });
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.jobs(vars.id) });
    },
  });
}

export function useDetectService() {
  return useMutation<S["DetectionResult"], ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.POST("/v1/services/{id}/detect", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useRotateHook() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.POST("/v1/services/{id}/hook", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
    },
  });
}

export function useAssignMagicDomain() {
  const qc = useQueryClient();
  return useMutation<S["DomainDTO"], ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.POST("/v1/services/{id}/magicdomain", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: (_, id) => {
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.domains(id) });
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.domains() });
      void qc.invalidateQueries({ queryKey: ["domains-meta", id] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useBuilds(serviceId: string) {
  return useQuery<{ builds: S["BuildRecord"][]; policy: S["BuildPolicy"] }, ApiError>({
    queryKey: WORKLOAD_KEYS.builds(serviceId),
    enabled: Boolean(serviceId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/services/{id}/builds", {
        params: { path: { id: serviceId }, query: { limit: 50 } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return { builds: data.builds, policy: data.policy };
    },
    staleTime: 15_000,
  });
}

export function useActivateBuild(serviceId: string) {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, string>({
    mutationFn: async (jobId) => {
      const { data, error, response } = await engineClient.POST(
        "/v1/services/{id}/builds/{job}/activate",
        { params: { path: { id: serviceId, job: jobId } } },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.builds(serviceId) });
      void qc.invalidateQueries({ queryKey: ["services"] });
    },
  });
}

export function usePinBuild(serviceId: string) {
  const qc = useQueryClient();
  return useMutation<S["BuildPolicy"], ApiError, { jobId: string; pinned: boolean }>({
    mutationFn: async ({ jobId, pinned }) => {
      const { data, error, response } = await engineClient.POST(
        "/v1/services/{id}/builds/{job}/pin",
        { params: { path: { id: serviceId, job: jobId } }, body: { pinned } },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async ({ jobId, pinned }) => {
      const key = WORKLOAD_KEYS.builds(serviceId);
      await qc.cancelQueries({ queryKey: key });
      const previous = qc.getQueryData<{ builds: S["BuildRecord"][]; policy: S["BuildPolicy"] }>(key);
      if (previous) {
        qc.setQueryData(key, {
          ...previous,
          builds: previous.builds.map((b) => (b.job_id === jobId ? { ...b, pinned } : b)),
        });
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: { builds: S["BuildRecord"][]; policy: S["BuildPolicy"] } } | undefined)?.previous;
      if (prev) qc.setQueryData(WORKLOAD_KEYS.builds(serviceId), prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.builds(serviceId) });
    },
  });
}

export function useBuildRetention(serviceId: string) {
  const qc = useQueryClient();
  return useMutation<S["BuildPolicy"], ApiError, { auto_prune?: boolean; image_retention?: number }>({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.PATCH(
        "/v1/services/{id}/builds/retention",
        { params: { path: { id: serviceId } }, body },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async (body) => {
      const key = WORKLOAD_KEYS.builds(serviceId);
      await qc.cancelQueries({ queryKey: key });
      const previous = qc.getQueryData<{ builds: S["BuildRecord"][]; policy: S["BuildPolicy"] }>(key);
      if (previous) {
        qc.setQueryData(key, {
          ...previous,
          policy: { ...previous.policy, ...body },
        });
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: { builds: S["BuildRecord"][]; policy: S["BuildPolicy"] } } | undefined)?.previous;
      if (prev) qc.setQueryData(WORKLOAD_KEYS.builds(serviceId), prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.builds(serviceId) });
    },
  });
}

export function useServiceJobs(serviceId: string) {
  return useQuery<S["JobDTO"][], ApiError>({
    queryKey: WORKLOAD_KEYS.jobs(serviceId),
    enabled: Boolean(serviceId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/jobs", {
        params: { query: { service_id: serviceId, limit: 25 } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.jobs;
    },
    staleTime: 10_000,
    refetchInterval: (query) => {
      const list = query.state.data ?? [];
      return list.some((j) => j.status === "queued" || j.status === "running") ? 3_000 : false;
    },
  });
}

export function useEnvs(serviceId?: string, orgId?: string) {
  return useQuery<S["EnvView"][], ApiError>({
    queryKey: WORKLOAD_KEYS.envs(serviceId, orgId),
    enabled: Boolean(serviceId || orgId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/envs", {
        params: {
          query: {
            service_id: serviceId || undefined,
            org_id: !serviceId ? orgId || undefined : undefined,
          },
        },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.envs;
    },
  });
}

export function useUpsertEnv() {
  const qc = useQueryClient();
  return useMutation<
    S["EnvView"],
    ApiError,
    {
      service_id?: string;
      org_id?: string;
      environment?: string;
      key: string;
      value: string;
      encrypted: boolean;
      build_arg: boolean;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/envs", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["envs"] });
    },
  });
}

export function useBulkEnvs() {
  const qc = useQueryClient();
  return useMutation<
    S["EnvView"][],
    ApiError,
    {
      service_id?: string;
      org_id?: string;
      raw: string;
      encrypted: boolean;
      build_arg: boolean;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/envs/bulk", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.envs;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["envs"] });
    },
  });
}

export function useRevealEnv() {
  return useMutation<{ id: string; key: string; value: string; encrypted: boolean }, ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.GET("/v1/envs/{id}/reveal", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useDeleteEnv() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/envs/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["envs"] });
      const previous = qc.getQueriesData<S["EnvView"][]>({ queryKey: ["envs"] });
      qc.setQueriesData<S["EnvView"][]>({ queryKey: ["envs"] }, (old) =>
        old?.filter((e) => e.id !== id),
      );
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: Array<[readonly unknown[], S["EnvView"][] | undefined]> } | undefined)?.previous;
      prev?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["envs"] });
    },
  });
}

export function useUpgradePreflight() {
  return useMutation<S["UpgradePlan"], ApiError, { id: string; targetVersion: string }>({
    mutationFn: async ({ id, targetVersion }) => {
      const { data, error, response } = await engineClient.POST(
        "/v1/services/{id}/upgrade/preflight",
        { params: { path: { id } }, body: { target_version: targetVersion } },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useUpgradeService() {
  const qc = useQueryClient();
  return useMutation<
    { job: S["JobDTO"]; plan: S["UpgradePlan"] },
    ApiError,
    { id: string; targetVersion: string }
  >({
    mutationFn: async ({ id, targetVersion }) => {
      const { data, error, response } = await engineClient.POST("/v1/services/{id}/upgrade", {
        params: { path: { id } },
        body: { target_version: targetVersion },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.jobs(vars.id) });
    },
  });
}

export interface DomainsTargetData {
  domains: S["DomainDTO"][];
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
}

export function useDomains(serviceId?: string) {
  return useQuery<S["DomainDTO"][], ApiError>({
    queryKey: WORKLOAD_KEYS.domains(serviceId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/domains", {
        params: { query: { service_id: serviceId || undefined } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.domains;
    },
  });
}

export function useDomainsWithTarget(serviceId?: string) {
  return useQuery<DomainsTargetData, ApiError>({
    queryKey: ["domains-meta", serviceId ?? "all"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/domains", {
        params: { query: { service_id: serviceId || undefined } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return {
        domains: data.domains,
        serverIpv4: data.server_ipv4,
        serverIpv6: data.server_ipv6,
        serverHostname: data.server_hostname,
      };
    },
    staleTime: 15_000,
  });
}

export function useCreateDomain() {
  const qc = useQueryClient();
  return useMutation<
    S["DomainDTO"],
    ApiError,
    { service_id: string; hostname: string; port?: number; https?: boolean }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/domains", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useDeleteDomain() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/domains/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["domains"] });
      await qc.cancelQueries({ queryKey: ["domains-meta"] });
      const previous = qc.getQueriesData<S["DomainDTO"][]>({ queryKey: ["domains"] });
      const previousMeta = qc.getQueriesData<DomainsTargetData>({ queryKey: ["domains-meta"] });
      qc.setQueriesData<S["DomainDTO"][]>({ queryKey: ["domains"] }, (old) =>
        old?.filter((d) => d.id !== id),
      );
      qc.setQueriesData<DomainsTargetData>({ queryKey: ["domains-meta"] }, (old) =>
        old ? { ...old, domains: old.domains.filter((d) => d.id !== id) } : old,
      );
      return { previous, previousMeta };
    },
    onError: (_, __, ctx) => {
      const c = ctx as {
        previous?: Array<[readonly unknown[], S["DomainDTO"][] | undefined]>;
        previousMeta?: Array<[readonly unknown[], DomainsTargetData | undefined]>;
      } | undefined;
      c?.previous?.forEach(([key, data]) => qc.setQueryData(key, data));
      c?.previousMeta?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useVerifyDomain() {
  const qc = useQueryClient();
  return useMutation<S["DNSResult"], ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.POST("/v1/domains/{id}/verify", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useUpdateDomainTLS() {
  const qc = useQueryClient();
  return useMutation<
    S["DomainDTO"],
    ApiError,
    {
      id: string;
      tls_mode: string;
      cert_pem?: string;
      key_pem?: string;
      dns_provider_id?: string;
    }
  >({
    mutationFn: async ({ id, ...body }) => {
      const { data, error, response } = await engineClient.POST("/v1/domains/{id}/tls", {
        params: { path: { id } },
        body,
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useDNSCheck() {
  return useMutation<
    S["DNSResult"],
    ApiError,
    string | { hostname: string; dns_provider_id?: string; org_id?: string }
  >({
    mutationFn: async (input) => {
      const body =
        typeof input === "string"
          ? { hostname: input }
          : {
              hostname: input.hostname,
              ...(input.dns_provider_id ? { dns_provider_id: input.dns_provider_id } : {}),
              ...(input.org_id ? { org_id: input.org_id } : {}),
            };
      const { data, error, response } = await engineClient.POST("/v1/dns/check", {
        body: body as { hostname: string },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useRules(domainId?: string) {
  return useQuery<S["RuleView"][], ApiError>({
    queryKey: WORKLOAD_KEYS.rules(domainId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/rules", {
        params: { query: { domain_id: domainId || undefined } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.rules;
    },
  });
}

export function useCreateRule() {
  const qc = useQueryClient();
  return useMutation<
    S["RuleView"],
    ApiError,
    {
      domain_id?: string;
      kind: string;
      name: string;
      config: string;
      encrypted: boolean;
      priority: number;
      enabled: boolean;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/rules", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["rules"] });
    },
  });
}

export function useUpdateRule() {
  const qc = useQueryClient();
  return useMutation<
    S["RuleView"],
    ApiError,
    {
      id: string;
      name?: string;
      config?: string;
      encrypted?: boolean;
      priority?: number;
      enabled?: boolean;
    }
  >({
    mutationFn: async ({ id, ...body }) => {
      const { data, error, response } = await engineClient.PUT("/v1/rules/{id}", {
        params: { path: { id } },
        body,
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async (vars) => {
      await qc.cancelQueries({ queryKey: ["rules"] });
      const previous = qc.getQueriesData<S["RuleView"][]>({ queryKey: ["rules"] });
      qc.setQueriesData<S["RuleView"][]>({ queryKey: ["rules"] }, (old) =>
        old?.map((r) => (r.id === vars.id ? { ...r, ...vars } : r)),
      );
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: Array<[readonly unknown[], S["RuleView"][] | undefined]> } | undefined)?.previous;
      prev?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["rules"] });
    },
  });
}

export function useRevealRule() {
  return useMutation<{ id: string; config: string }, ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.GET("/v1/rules/{id}/reveal", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useDeleteRule() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/rules/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["rules"] });
      const previous = qc.getQueriesData<S["RuleView"][]>({ queryKey: ["rules"] });
      qc.setQueriesData<S["RuleView"][]>({ queryKey: ["rules"] }, (old) =>
        old?.filter((r) => r.id !== id),
      );
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: Array<[readonly unknown[], S["RuleView"][] | undefined]> } | undefined)?.previous;
      prev?.forEach(([key, data]) => qc.setQueryData(key, data));
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["rules"] });
    },
  });
}

export function usePreviewDomain(options?: { check?: boolean }) {
  const wantCheck = Boolean(options?.check);
  return useQuery<S["PreviewDomain"], ApiError>({
    queryKey: wantCheck ? [...WORKLOAD_KEYS.previewDomain, "check"] : WORKLOAD_KEYS.previewDomain,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/preview/domain", {
        params: wantCheck ? { query: { check: "1" } } : undefined,
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: wantCheck ? 15_000 : 60_000,
  });
}

export function useSetPreviewDomain() {
  const qc = useQueryClient();
  return useMutation<
    S["PreviewDomain"],
    ApiError,
    { wildcard_domain: string; dns_provider_id?: string }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.PUT("/v1/preview/domain", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: (data) => {
      qc.setQueryData(WORKLOAD_KEYS.previewDomain, data);
      void qc.invalidateQueries({ queryKey: WORKLOAD_KEYS.previewDomain });
    },
  });
}

export function useCreatePreview() {
  const qc = useQueryClient();
  return useMutation<
    S["PreviewResult"],
    ApiError,
    { serviceId: string; branch?: string; pr_number?: number; commit_sha?: string }
  >({
    mutationFn: async ({ serviceId, ...body }) => {
      const { data, error, response } = await engineClient.POST(
        "/v1/services/{id}/preview",
        { params: { path: { id: serviceId } }, body },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}

export function useDeletePreview() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, { serviceId: string; previewId: string }>({
    mutationFn: async ({ serviceId, previewId }) => {
      const { error, response } = await engineClient.DELETE(
        "/v1/services/{id}/preview/{pid}",
        { params: { path: { id: serviceId, pid: previewId } } },
      );
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
    },
  });
}
