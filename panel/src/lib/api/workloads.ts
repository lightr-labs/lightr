"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

export const WORKLOAD_KEYS = {
  projects: ["projects"] as const,
  services: (kind?: string, projectId?: string) =>
    ["services", kind ?? "all", projectId ?? "all"] as const,
  service: (id: string) => ["service", id] as const,
  builds: (id: string) => ["builds", id] as const,
  envs: (serviceId?: string, projectId?: string) =>
    ["envs", serviceId ?? "", projectId ?? ""] as const,
  jobs: (serviceId: string) => ["jobs", serviceId] as const,
  domains: (serviceId?: string) => ["domains", serviceId ?? "all"] as const,
  rules: (domainId?: string) => ["rules", domainId ?? "global"] as const,
  previewDomain: ["preview-domain"] as const,
};

export function useProjects() {
  return useQuery<S["ProjectDTO"][], ApiError>({
    queryKey: WORKLOAD_KEYS.projects,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/projects", {
        params: { query: { limit: 100 } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.projects;
    },
    staleTime: 30_000,
  });
}

export function useServices(kind?: string, projectId?: string, q?: string) {
  return useQuery<S["ServiceDTO"][], ApiError>({
    queryKey: [...WORKLOAD_KEYS.services(kind, projectId), q ?? ""],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/services", {
        params: {
          query: {
            kind: kind || undefined,
            project_id: projectId || undefined,
            q: q || undefined,
            limit: 100,
          },
        },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.services;
    },
    staleTime: 10_000,
  });
}

export function useCreateService() {
  const qc = useQueryClient();
  return useMutation<
    S["ServiceDTO"] | { service: S["ServiceDTO"]; domain?: S["DomainDTO"] },
    ApiError,
    {
      project_id: string;
      kind: string;
      engine: string;
      name: string;
      environment?: string;
      port?: number;
      auto_port?: boolean;
      image?: string;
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
    onSuccess: (_, vars) => {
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
    onSuccess: () => {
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
  return useMutation<Record<string, unknown>, ApiError, string>({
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
    onSuccess: () => {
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
    onSuccess: () => {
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
  });
}

export function useEnvs(serviceId?: string, projectId?: string) {
  return useQuery<S["EnvView"][], ApiError>({
    queryKey: WORKLOAD_KEYS.envs(serviceId, projectId),
    enabled: Boolean(serviceId || projectId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/envs", {
        params: {
          query: {
            service_id: serviceId || undefined,
            project_id: !serviceId ? projectId || undefined : undefined,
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
      project_id?: string;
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
      project_id?: string;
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
    onSuccess: () => {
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
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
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
    },
  });
}

export function useDNSCheck() {
  return useMutation<S["DNSResult"], ApiError, string>({
    mutationFn: async (hostname) => {
      const { data, error, response } = await engineClient.POST("/v1/dns/check", {
        body: { hostname },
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
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["rules"] });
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
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["rules"] });
    },
  });
}

export function usePreviewDomain() {
  return useQuery<S["PreviewDomain"], ApiError>({
    queryKey: WORKLOAD_KEYS.previewDomain,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/preview/domain");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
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
    onSuccess: () => {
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
    },
  });
}
