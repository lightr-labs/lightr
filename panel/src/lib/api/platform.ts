"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

/**
 * Browser-safe helper routed strictly through /api/engine so API_KEY remains server-side.
 */
export async function apiJson<T>(
  path: string,
  init: { method?: string; body?: unknown } = {},
): Promise<T> {
  let res: Response;
  try {
    res = await fetch(`/api/engine${path}`, {
      method: init.method ?? "GET",
      credentials: "same-origin",
      headers: init.body !== undefined ? { "Content-Type": "application/json" } : undefined,
      body: init.body !== undefined ? JSON.stringify(init.body) : undefined,
    });
  } catch (err) {
    throw new ApiError(
      err instanceof Error && err.message && err.message !== "Failed to fetch"
        ? err.message
        : "Unable to reach panel server proxy. Check container status and retry.",
      502,
      "bad_gateway",
    );
  }
  if (res.status === 204) return undefined as T;
  const text = await res.text();
  let data: unknown = null;
  if (text) {
    try {
      data = JSON.parse(text) as unknown;
    } catch {
      data = text;
    }
  }
  if (!res.ok) throw parseApiError(res.status, data, res.headers);
  return data as T;
}

/* ── Providers (Git / Notify / Storage / DNS) ─────────────────────────────── */

export interface ProviderDTO {
  id: string;
  kind: string;
  driver: string;
  name: string;
  config: string;
  encrypted: boolean;
  events_json?: string;
  enabled: boolean;
}

export function useProviders(kind?: string, orgId?: string) {
  const qs = new URLSearchParams();
  if (kind) qs.set("kind", kind);
  if (orgId) qs.set("org_id", orgId);
  const suffix = qs.toString() ? `?${qs.toString()}` : "";
  return useQuery<ProviderDTO[], ApiError>({
    queryKey: ["providers", kind ?? "all", orgId ?? "all"],
    queryFn: async () => {
      const res = await apiJson<{ providers: ProviderDTO[] }>(`/v1/providers${suffix}`);
      return res.providers ?? [];
    },
    staleTime: 30_000,
  });
}

export function useCreateProvider() {
  const qc = useQueryClient();
  return useMutation<
    ProviderDTO,
    ApiError,
    {
      org_id?: string;
      kind: string;
      driver: string;
      name: string;
      config: string;
      encrypted?: boolean;
      events_json?: string;
      enabled?: boolean;
    }
  >({
    mutationFn: (body) => apiJson("/v1/providers", { method: "POST", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["providers"] }),
  });
}

export function useUpdateProvider() {
  const qc = useQueryClient();
  return useMutation<
    ProviderDTO,
    ApiError,
    { id: string; name?: string; config?: string; enabled?: boolean; encrypted?: boolean; events_json?: string }
  >({
    mutationFn: ({ id, ...body }) =>
      apiJson(`/v1/providers/${encodeURIComponent(id)}`, { method: "PATCH", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["providers"] }),
  });
}

export function useDeleteProvider() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/providers/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["providers"] }),
  });
}

export function useTestProvider() {
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/providers/${encodeURIComponent(id)}/test`, { method: "POST" }),
  });
}

export interface GitRepoDTO {
  full_name: string;
  clone_url: string;
  default_branch?: string;
  private?: boolean;
  updated_at?: string;
}

export function useProviderRepos(providerId: string) {
  return useQuery<GitRepoDTO[], ApiError>({
    queryKey: ["provider-repos", providerId],
    enabled: Boolean(providerId),
    queryFn: async () => {
      const res = await apiJson<{ repos?: GitRepoDTO[] }>(
        `/v1/providers/${encodeURIComponent(providerId)}/repos`,
      );
      return res.repos ?? [];
    },
    staleTime: 60_000,
    retry: 1,
  });
}

export function useProviderBranches(providerId: string, repo: string) {
  return useQuery<string[], ApiError>({
    queryKey: ["provider-branches", providerId, repo],
    enabled: Boolean(providerId && repo),
    queryFn: async () => {
      const res = await apiJson<{ branches?: Array<string | { name: string }> }>(
        `/v1/providers/${encodeURIComponent(providerId)}/branches?repo=${encodeURIComponent(repo)}`,
      );
      return (res.branches ?? []).map((b) => (typeof b === "string" ? b : b.name));
    },
    staleTime: 60_000,
  });
}

/* ── Blueprints ───────────────────────────────────────────────────────────── */

export interface BlueprintPlan {
  name: string;
  project: string;
  environment: string;
  compose_yaml: string;
  envs?: Array<{ key: string; value: string; encrypted?: boolean }>;
  domains?: Array<{ hostname: string; port?: number; https?: boolean }>;
}

export function usePreviewBlueprint() {
  return useMutation<BlueprintPlan, ApiError, { yaml: string; domain?: string }>({
    mutationFn: async ({ yaml, domain }) => {
      const qs = domain ? `?domain=${encodeURIComponent(domain)}` : "";
      const res = await fetch(`/api/engine/v1/blueprints/preview${qs}`, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "text/plain" },
        body: yaml,
      });
      const data = (await res.json().catch(() => null)) as unknown;
      if (!res.ok) throw parseApiError(res.status, data, res.headers);
      return data as BlueprintPlan;
    },
  });
}

export function useDeployBlueprint() {
  const qc = useQueryClient();
  return useMutation<
    { service: S["ServiceDTO"]; plan: BlueprintPlan; job?: S["JobDTO"] },
    ApiError,
    { yaml: string; orgId?: string; domain?: string }
  >({
    mutationFn: async ({ yaml, orgId, domain }) => {
      const q = new URLSearchParams();
      if (orgId) q.set("org_id", orgId);
      if (domain) q.set("domain", domain);
      const qs = q.toString() ? `?${q.toString()}` : "";
      const res = await fetch(`/api/engine/v1/blueprints/deploy${qs}`, {
        method: "POST",
        credentials: "same-origin",
        headers: { "Content-Type": "text/plain" },
        body: yaml,
      });
      const data = (await res.json().catch(() => null)) as unknown;
      if (!res.ok) throw parseApiError(res.status, data, res.headers);
      return data as { service: S["ServiceDTO"]; plan: BlueprintPlan; job?: S["JobDTO"] };
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["domains"] });
    },
  });
}

/* ── Nodes / Cluster ──────────────────────────────────────────────────────── */

export interface NodeDTO {
  id: string;
  name: string;
  hostname: string;
  local: boolean;
  status: string;
  version?: string;
  os_info?: string;
  last_seen_at?: string;
  service_count: number;
}

export function useNodes() {
  return useQuery<NodeDTO[], ApiError>({
    queryKey: ["nodes"],
    queryFn: async () => {
      const res = await apiJson<{ nodes: NodeDTO[] }>("/v1/nodes");
      return res.nodes ?? [];
    },
    staleTime: 30_000,
  });
}

export function useJoinCommand() {
  return useQuery<{ command: string }, ApiError>({
    queryKey: ["nodes-join-command"],
    queryFn: () => apiJson("/v1/nodes/join-command"),
    staleTime: 5 * 60_000,
  });
}

export function useCreateNode() {
  const qc = useQueryClient();
  return useMutation<NodeDTO, ApiError, { name: string; hostname: string; token: string }>({
    mutationFn: (body) => apiJson("/v1/nodes", { method: "POST", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["nodes"] }),
  });
}

export function useTestNode() {
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/nodes/${encodeURIComponent(id)}/test`, { method: "POST" }),
  });
}

export function useDeleteNode() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/nodes/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["nodes"] }),
  });
}

/* ── Jobs & Schedules (Cron) ──────────────────────────────────────────────── */

export interface ScheduleDTO {
  id: string;
  service_id?: string;
  provider_id?: string;
  name: string;
  kind: string;
  cron: string;
  timezone?: string;
  command?: string;
  enabled: boolean;
  timeout?: number;
  last_run_at?: string;
  next_run_at?: string;
}

export interface QueueConfigDTO {
  concurrency: number;
  timeout_sec: number;
  max_retries: number;
  backoff_sec: number;
  retention_days: number;
  max_history: number;
}

export interface JobLogLineDTO {
  ts?: string;
  stream?: string;
  line: string;
}

export function useJobsConfig() {
  return useQuery<QueueConfigDTO, ApiError>({
    queryKey: ["jobs-config"],
    queryFn: () => apiJson<QueueConfigDTO>("/v1/jobs/config"),
    staleTime: 30_000,
  });
}

export function useUpdateJobsConfig() {
  const qc = useQueryClient();
  return useMutation<QueueConfigDTO, ApiError, QueueConfigDTO>({
    mutationFn: (body) => apiJson<QueueConfigDTO>("/v1/jobs/config", { method: "PUT", body }),
    onSuccess: (data) => {
      qc.setQueryData(["jobs-config"], data);
      void qc.invalidateQueries({ queryKey: ["jobs-config"] });
    },
  });
}

export function useJobLogs(jobId: string | null) {
  return useQuery<{ job_id: string; status?: string; lines: JobLogLineDTO[] }, ApiError>({
    queryKey: ["job-logs", jobId ?? ""],
    enabled: Boolean(jobId),
    queryFn: () =>
      apiJson<{ job_id: string; status?: string; lines: JobLogLineDTO[] }>(
        `/v1/jobs/${encodeURIComponent(jobId ?? "")}/logs`,
      ),
    staleTime: 5_000,
  });
}

export function useRetryJob() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/jobs/${encodeURIComponent(id)}/retry`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["jobs"] });
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["builds"] });
    },
  });
}

export function useJobs(serviceId?: string) {
  const qs = new URLSearchParams({ limit: "100" });
  if (serviceId) qs.set("service_id", serviceId);
  return useQuery<S["JobDTO"][], ApiError>({
    queryKey: ["jobs", serviceId ?? "all"],
    queryFn: async () => {
      const res = await apiJson<{ jobs: S["JobDTO"][] }>(`/v1/jobs?${qs.toString()}`);
      return res.jobs ?? [];
    },
    staleTime: 10_000,
    refetchInterval: (query) => {
      const list = query.state.data ?? [];
      return list.some((j) => j.status === "queued" || j.status === "running") ? 3_000 : false;
    },
  });
}

export function useCancelJob() {
  const qc = useQueryClient();
  return useMutation<unknown, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/jobs/${encodeURIComponent(id)}/cancel`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["jobs"] });
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["service"] });
      void qc.invalidateQueries({ queryKey: ["builds"] });
    },
  });
}

export function useSchedules(serviceId?: string) {
  const qs = serviceId ? `?service_id=${encodeURIComponent(serviceId)}` : "";
  return useQuery<ScheduleDTO[], ApiError>({
    queryKey: ["schedules", serviceId ?? "all"],
    queryFn: async () => {
      const res = await apiJson<{ schedules: ScheduleDTO[] }>(`/v1/schedules${qs}`);
      return res.schedules ?? [];
    },
    staleTime: 20_000,
  });
}

export function useCreateSchedule() {
  const qc = useQueryClient();
  return useMutation<ScheduleDTO, ApiError, Partial<ScheduleDTO> & { name: string; cron: string; kind: string }>({
    mutationFn: (body) => apiJson("/v1/schedules", { method: "POST", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["schedules"] }),
  });
}

export function useUpdateSchedule() {
  const qc = useQueryClient();
  return useMutation<ScheduleDTO, ApiError, { id: string; enabled?: boolean; cron?: string; name?: string; command?: string }>({
    mutationFn: ({ id, ...body }) =>
      apiJson(`/v1/schedules/${encodeURIComponent(id)}`, { method: "PATCH", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["schedules"] }),
  });
}

export function useDeleteSchedule() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/schedules/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["schedules"] }),
  });
}

export function useTriggerSchedule() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/schedules/${encodeURIComponent(id)}/trigger`, { method: "POST" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["schedules"] });
      void qc.invalidateQueries({ queryKey: ["jobs"] });
    },
  });
}

/* ── Mounts & Files ───────────────────────────────────────────────────────── */

export interface MountDTO {
  id: string;
  service_id: string;
  kind: string;
  host_path?: string;
  target_path: string;
  readonly: boolean;
  encrypted: boolean;
  mode?: string;
  created_at?: string;
}

export function useMounts(serviceId: string) {
  return useQuery<MountDTO[], ApiError>({
    queryKey: ["mounts", serviceId],
    enabled: Boolean(serviceId),
    queryFn: async () => {
      const res = await apiJson<{ mounts: MountDTO[] }>(
        `/v1/mounts?service_id=${encodeURIComponent(serviceId)}`,
      );
      return res.mounts ?? [];
    },
    staleTime: 20_000,
  });
}

export function useCreateMount() {
  const qc = useQueryClient();
  return useMutation<
    MountDTO,
    ApiError,
    {
      service_id: string;
      kind: string;
      host_path?: string;
      target_path: string;
      readonly?: boolean;
      content?: string;
      encrypted?: boolean;
      mode?: string;
    }
  >({
    mutationFn: (body) => apiJson("/v1/mounts", { method: "POST", body }),
    onSuccess: (_, vars) => void qc.invalidateQueries({ queryKey: ["mounts", vars.service_id] }),
  });
}

export function useDeleteMount() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, { id: string; serviceId: string }>({
    mutationFn: ({ id }) => apiJson(`/v1/mounts/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: (_, vars) => void qc.invalidateQueries({ queryKey: ["mounts", vars.serviceId] }),
  });
}

export interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
}

export function useFiles(dir: string) {
  return useQuery<FileEntry[], ApiError>({
    queryKey: ["files", dir],
    queryFn: async () => {
      const res = await apiJson<{ entries?: FileEntry[]; files?: FileEntry[] }>(
        `/v1/files?path=${encodeURIComponent(dir)}`,
      );
      return res.entries ?? res.files ?? [];
    },
    staleTime: 10_000,
  });
}

/* ── Docker ───────────────────────────────────────────────────────────────── */

export function useDockerOverview() {
  return useQuery<Record<string, unknown>, ApiError>({
    queryKey: ["docker-overview"],
    queryFn: () => apiJson("/v1/docker/overview"),
    staleTime: 20_000,
  });
}

export function useDockerList(resource: "containers" | "images" | "volumes" | "networks") {
  return useQuery<Array<Record<string, unknown>>, ApiError>({
    queryKey: ["docker", resource],
    queryFn: async () => {
      const res = await apiJson<Record<string, Array<Record<string, unknown>>>>(`/v1/docker/${resource}`);
      return res[resource] ?? [];
    },
    staleTime: 15_000,
  });
}

export function useDockerPrune() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, string>({
    mutationFn: (target) => apiJson("/v1/docker/prune", { method: "POST", body: { target } }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["docker"] });
      void qc.invalidateQueries({ queryKey: ["docker-overview"] });
    },
  });
}

/* ── Monitoring ───────────────────────────────────────────────────────────── */

export interface ThresholdsDTO {
  cpu_pct?: number;
  memory_pct?: number;
  disk_pct?: number;
  alert_cooldown_sec?: number;
}

export function useMonitorOverview() {
  return useQuery<Record<string, unknown>, ApiError>({
    queryKey: ["monitor-overview"],
    queryFn: () => apiJson("/v1/monitor/overview"),
    staleTime: 15_000,
  });
}

export function useMonitorAlerts() {
  return useQuery<{ active: Array<Record<string, unknown>>; transitions: Array<Record<string, unknown>> }, ApiError>({
    queryKey: ["monitor-alerts"],
    queryFn: () => apiJson("/v1/monitor/alerts"),
    staleTime: 15_000,
  });
}

export function useThresholds() {
  return useQuery<ThresholdsDTO, ApiError>({
    queryKey: ["monitor-thresholds"],
    queryFn: () => apiJson("/v1/monitor/thresholds"),
    staleTime: 60_000,
  });
}

export function useSaveThresholds() {
  const qc = useQueryClient();
  return useMutation<ThresholdsDTO, ApiError, ThresholdsDTO>({
    mutationFn: (body) => apiJson("/v1/monitor/thresholds", { method: "PUT", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["monitor-thresholds"] }),
  });
}

/* ── Team (Org Members & Invites) ─────────────────────────────────────────── */

export interface MemberDTO {
  org_id: string;
  user_id: string;
  email?: string;
  name?: string;
  avatar_url?: string;
  role: string;
  created_at?: string;
}

export interface InviteDTO {
  hash?: string;
  token_hash?: string;
  email?: string;
  role: string;
  expires_at?: string;
}

export function useMembers(orgId: string | undefined) {
  return useQuery<MemberDTO[], ApiError>({
    queryKey: ["org-members", orgId ?? ""],
    enabled: Boolean(orgId),
    queryFn: async () => {
      const res = await apiJson<{ members: MemberDTO[] }>(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/members`);
      return res.members ?? [];
    },
    staleTime: 30_000,
  });
}

export function useUpdateMemberRole(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<unknown, ApiError, { userId: string; role: string }>({
    mutationFn: ({ userId, role }) =>
      apiJson(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/members/${encodeURIComponent(userId)}`, {
        method: "PATCH",
        body: { role },
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["org-members", orgId ?? ""] }),
  });
}

export function useRemoveMember(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (userId) =>
      apiJson(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/members/${encodeURIComponent(userId)}`, {
        method: "DELETE",
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["org-members", orgId ?? ""] }),
  });
}

export function useOrgInvites(orgId: string | undefined) {
  return useQuery<InviteDTO[], ApiError>({
    queryKey: ["org-invites", orgId ?? ""],
    enabled: Boolean(orgId),
    queryFn: async () => {
      const res = await apiJson<{ invites: InviteDTO[] }>(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/invites`);
      return res.invites ?? [];
    },
    staleTime: 30_000,
  });
}

export interface InviteActionResult {
  token?: string;
  url?: string;
  invite_url?: string;
  email_status?: string;
  email_error?: string;
  email_log_id?: string;
}

export function useCreateOrgInvite(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<InviteActionResult, ApiError, { role: string; email?: string }>({
    mutationFn: (body) =>
      apiJson(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/invites`, { method: "POST", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["org-invites", orgId ?? ""] });
      void qc.invalidateQueries({ queryKey: ["email-logs"] });
    },
  });
}

export function useResendOrgInvite(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<InviteActionResult, ApiError, string>({
    mutationFn: (hash) =>
      apiJson(
        `/v1/orgs/${encodeURIComponent(orgId ?? "")}/invites/${encodeURIComponent(hash)}/resend`,
        { method: "POST" },
      ),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["org-invites", orgId ?? ""] });
      void qc.invalidateQueries({ queryKey: ["email-logs"] });
    },
  });
}

export function useRevokeOrgInvite(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (hash) =>
      apiJson(`/v1/orgs/${encodeURIComponent(orgId ?? "")}/invites/${encodeURIComponent(hash)}`, {
        method: "DELETE",
      }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["org-invites", orgId ?? ""] }),
  });
}

/* ── Auth Providers, Passkeys, API Keys, Sessions & Security Scans ────────── */

export interface AuthProviderDTO {
  kind: string;
  name: string;
  issuer_url?: string;
  auth_url?: string;
  token_url?: string;
  userinfo_url?: string;
  client_id?: string;
  client_secret?: string;
  callback_url?: string;
  authorized_origin?: string;
  enabled: boolean;
}

export function useAuthProviders() {
  return useQuery<AuthProviderDTO[], ApiError>({
    queryKey: ["auth-providers"],
    queryFn: async () => {
      const res = await apiJson<{ providers: AuthProviderDTO[] }>("/v1/auth/providers");
      return res.providers ?? [];
    },
    staleTime: 60_000,
  });
}

export function useUpsertAuthProvider() {
  const qc = useQueryClient();
  return useMutation<
    AuthProviderDTO,
    ApiError,
    {
      kind: string;
      name: string;
      issuer_url?: string;
      auth_url?: string;
      token_url?: string;
      userinfo_url?: string;
      client_id?: string;
      client_secret?: string;
      enabled: boolean;
    }
  >({
    mutationFn: ({ kind, ...body }) =>
      apiJson(`/v1/auth/providers/${encodeURIComponent(kind)}`, { method: "PUT", body }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["auth-providers"] });
      void qc.invalidateQueries({ queryKey: ["auth-capabilities"] });
    },
  });
}

export function useDeleteAuthProvider() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (kind) =>
      apiJson(`/v1/auth/providers/${encodeURIComponent(kind)}`, { method: "DELETE" }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["auth-providers"] });
      void qc.invalidateQueries({ queryKey: ["auth-capabilities"] });
    },
  });
}

export function useTestAuthProvider() {
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (kind) =>
      apiJson(`/v1/auth/providers/${encodeURIComponent(kind)}/test`, { method: "POST" }),
  });
}

export interface PasskeyDTO {
  id: string;
  name: string;
  alg?: string;
  sign_count?: number;
  created_at?: string;
}

export function usePasskeys() {
  return useQuery<PasskeyDTO[], ApiError>({
    queryKey: ["passkeys"],
    queryFn: async () => {
      const res = await apiJson<{ passkeys: PasskeyDTO[] }>("/v1/auth/passkeys");
      return res.passkeys ?? [];
    },
    staleTime: 60_000,
  });
}

export function useDeletePasskey() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) =>
      apiJson(`/v1/auth/passkeys/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["passkeys"] }),
  });
}

export interface ApiKeyDTO {
  id: string;
  name: string;
  scope?: string;
  role?: string;
  org_id?: string;
  prefix?: string;
  created_at?: string;
  used_at?: string;
  last_used_at?: string;
  expires_at?: string;
}

export function useApiKeys(orgId?: string) {
  const qs = orgId ? `?org_id=${encodeURIComponent(orgId)}` : "";
  return useQuery<ApiKeyDTO[], ApiError>({
    queryKey: ["api-keys", orgId ?? "all"],
    queryFn: async () => {
      const res = await apiJson<{ keys: ApiKeyDTO[] }>(`/v1/keys${qs}`);
      return res.keys ?? [];
    },
    staleTime: 30_000,
  });
}

export function useCreateApiKey() {
  const qc = useQueryClient();
  return useMutation<
    { key: ApiKeyDTO; token?: string; secret?: string },
    ApiError,
    { name: string; scope?: string; role?: string; org_id?: string; expires_in_days?: number; expires_at?: string }
  >({
    mutationFn: ({ role, scope, ...rest }) =>
      apiJson("/v1/keys", { method: "POST", body: { ...rest, scope: scope || role || "viewer" } }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["api-keys"] }),
  });
}

export function useDeleteApiKey() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) => apiJson(`/v1/keys/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["api-keys"] }),
  });
}

export function useSessions() {
  return useQuery<Array<Record<string, unknown>>, ApiError>({
    queryKey: ["auth-sessions"],
    queryFn: async () => {
      const res = await apiJson<{ sessions: Array<Record<string, unknown>> }>("/v1/auth/sessions");
      return res.sessions ?? [];
    },
    staleTime: 30_000,
  });
}

export function useDeleteSession() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: (id) =>
      apiJson(`/v1/auth/sessions/${encodeURIComponent(id)}`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["auth-sessions"] }),
  });
}

export function useSecurityScans() {
  return useQuery<Array<Record<string, unknown>>, ApiError>({
    queryKey: ["security-scans"],
    queryFn: async () => {
      const res = await apiJson<{ scans: Array<Record<string, unknown>> }>("/v1/security/scans");
      return res.scans ?? [];
    },
    staleTime: 30_000,
  });
}

export function useSecurityWarnings() {
  return useQuery<Array<Record<string, unknown>>, ApiError>({
    queryKey: ["security-warnings"],
    queryFn: async () => {
      const res = await apiJson<{ warnings: Array<Record<string, unknown>> }>("/v1/security/warnings");
      return res.warnings ?? [];
    },
    staleTime: 30_000,
  });
}

export function useTriggerScan() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, void>({
    mutationFn: () => apiJson("/v1/security/scans", { method: "POST", body: {} }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["security-scans"] });
      void qc.invalidateQueries({ queryKey: ["security-warnings"] });
    },
  });
}

/* Database versions & service connection */

export interface DBEngineVersionDTO {
  name: string;
  image: string;
  default_version: string;
  supported_versions: string[];
  default_port: number;
  volume_path: string;
}

export function useDatabaseVersions() {
  return useQuery<DBEngineVersionDTO[], ApiError>({
    queryKey: ["database-versions"],
    queryFn: async () => {
      try {
        const res = await fetch("/api/engine/v1/databases/versions", {
          method: "GET",
          credentials: "same-origin",
        });
        if (res.status === 404 || res.status === 405) return [];
        const data = (await res.json().catch(() => null)) as
          | { engines?: DBEngineVersionDTO[] }
          | null;
        if (!res.ok) return [];
        return data?.engines ?? [];
      } catch {
        return [];
      }
    },
    staleTime: 10 * 60_000,
    retry: false,
  });
}

export interface ServiceConnectionDTO {
  service_id?: string;
  engine?: string;
  version?: string;
  host?: string;
  internal_host?: string;
  port?: number;
  internal_port?: number;
  external_enabled?: boolean;
  external_host?: string;
  external_ip?: string;
  external_domain?: string;
  external_url?: string;
  external_uri?: string;
  external_domain_url?: string;
  external_ip_url?: string;
  external_ip_uri?: string;
  external_http_url?: string;
  external_http_uri?: string;
  internal_url?: string;
  internal_uri?: string;
  internal_http_url?: string;
  internal_http_uri?: string;
  db_name?: string;
  database?: string;
  username?: string;
  password?: string;
  tls_enabled?: boolean;
  expose_external?: boolean;
  external_port?: number;
  has_password?: boolean;
  volume_path?: string;
  network?: string;
  image?: string;
  connection_url?: string;
}

export function useServiceConnection(serviceId: string | undefined) {
  return useQuery<ServiceConnectionDTO | null, ApiError>({
    queryKey: ["service-connection", serviceId ?? ""],
    enabled: Boolean(serviceId),
    queryFn: async () => {
      try {
        const res = await fetch(
          `/api/engine/v1/services/${encodeURIComponent(serviceId ?? "")}/connection`,
          { method: "GET", credentials: "same-origin" },
        );
        if (res.status === 404 || res.status === 405) return null;
        const data = (await res.json().catch(() => null)) as unknown;
        if (!res.ok) throw parseApiError(res.status, data, res.headers);
        return data as ServiceConnectionDTO;
      } catch (err) {
        if (err instanceof ApiError && (err.status === 404 || err.status === 405)) {
          return null;
        }
        return null;
      }
    },
    staleTime: 15_000,
    retry: false,
  });
}

export function useUpdateServiceAccess() {
  const qc = useQueryClient();
  return useMutation<
    {
      service_id: string;
      expose_external: boolean;
      external_port: number;
      tls_enabled: boolean;
      restart_required?: boolean;
    },
    ApiError,
    { id: string; expose_external: boolean; external_port: number; tls_enabled: boolean }
  >({
    mutationFn: ({ id, ...body }) =>
      apiJson(`/v1/services/${encodeURIComponent(id)}/access`, {
        method: "PATCH",
        body,
      }),
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["service", vars.id] });
      void qc.invalidateQueries({ queryKey: ["service-connection", vars.id] });
      void qc.invalidateQueries({ queryKey: ["domains", vars.id] });
      void qc.invalidateQueries({ queryKey: ["domains-meta", vars.id] });
    },
  });
}

export interface RetryTLSResult {
  domain_id: string;
  hostname: string;
  dns_status: string;
  ssl_status: string;
  tls_state: string;
  last_error?: string;
}

export function useRetryDomainTLS() {
  const qc = useQueryClient();
  return useMutation<RetryTLSResult, ApiError, string>({
    mutationFn: (domainId) =>
      apiJson(`/v1/domains/${encodeURIComponent(domainId)}/tls/retry`, {
        method: "POST",
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["domains"] });
    },
  });
}

export interface MetricPointDTO {
  ts: string;
  cpu_pct: number;
  mem_used: number;
  mem_limit: number;
  net_rx: number;
  net_tx: number;
  net_rx_rate: number;
  net_tx_rate: number;
  block_read: number;
  block_write: number;
  pids: number;
  healthy: boolean;
}

export interface ServiceMetricsDTO {
  service_id: string;
  range: string;
  points: MetricPointDTO[];
}

export function useServiceMetrics(
  serviceId: string | undefined,
  range: "15m" | "1h" | "6h" | "24h",
  live: boolean,
) {
  return useQuery<ServiceMetricsDTO, ApiError>({
    queryKey: ["service-metrics", serviceId ?? "", range],
    enabled: Boolean(serviceId),
    queryFn: () =>
      apiJson<ServiceMetricsDTO>(
        `/v1/services/${encodeURIComponent(serviceId ?? "")}/metrics?range=${encodeURIComponent(range)}`,
        { method: "GET" },
      ),
    refetchInterval: live ? 10_000 : false,
    refetchIntervalInBackground: false,
    staleTime: 8_000,
    retry: false,
  });
}

export interface QueryResultDTO {
  columns: string[];
  rows: string[][];
  row_count: number;
  truncated: boolean;
  duration_ms: number;
  raw_output?: string;
  username?: string;
  database?: string;
  error?: string;
}

export function useRunServiceQuery(serviceId: string) {
  return useMutation<QueryResultDTO, ApiError, { query: string; limit?: number }>({
    mutationFn: (body) =>
      apiJson<QueryResultDTO>(
        `/v1/services/${encodeURIComponent(serviceId)}/query`,
        { method: "POST", body },
      ),
  });
}

export interface BackupRunDTO {
  id: string;
  service_id?: string;
  provider_id?: string;
  kind: string;
  status: string;
  artifact_key?: string;
  size_bytes: number;
  sha256?: string;
  created_at?: string;
  finished_at?: string;
}

export function useBackupRuns(serviceId?: string) {
  return useQuery<BackupRunDTO[], ApiError>({
    queryKey: ["backup-runs", serviceId ?? "all"],
    queryFn: async () => {
      const qs = serviceId ? `?service_id=${encodeURIComponent(serviceId)}` : "";
      const res = await apiJson<{ jobs?: BackupRunDTO[] }>(`/v1/backups/runs${qs}`, {
        method: "GET",
      });
      return res.jobs ?? [];
    },
    staleTime: 10_000,
  });
}

export function useRestoreBackupRun() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (jobId) =>
      apiJson(`/v1/backups/runs/${encodeURIComponent(jobId)}/restore`, {
        method: "POST",
        body: {},
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["backup-runs"] });
      void qc.invalidateQueries({ queryKey: ["jobs"] });
    },
  });
}

export function useVerifyBackupRun() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (jobId) =>
      apiJson(`/v1/backups/runs/${encodeURIComponent(jobId)}/verify`, {
        method: "POST",
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["backup-runs"] });
      void qc.invalidateQueries({ queryKey: ["jobs"] });
    },
  });
}

/* Profile and organization avatars */

export function useUpdateMe() {
  const qc = useQueryClient();
  return useMutation<
    Record<string, unknown>,
    ApiError,
    { name?: string; avatar_url?: string }
  >({
    mutationFn: (body) => apiJson("/v1/auth/me", { method: "PATCH", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["auth-me"] }),
  });
}

export function useUploadMyAvatar() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, File>({
    mutationFn: async (file) => {
      const form = new FormData();
      form.append("file", file);
      const res = await fetch("/api/engine/v1/auth/me/avatar", {
        method: "POST",
        credentials: "same-origin",
        body: form,
      });
      const data = (await res.json().catch(() => null)) as unknown;
      if (!res.ok) throw parseApiError(res.status, data, res.headers);
      return data as Record<string, unknown>;
    },
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["auth-me"] }),
  });
}

export function useDeleteMyAvatar() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, void>({
    mutationFn: () => apiJson("/v1/auth/me/avatar", { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["auth-me"] }),
  });
}

export function useUpdateOrg() {
  const qc = useQueryClient();
  return useMutation<
    Record<string, unknown>,
    ApiError,
    { id: string; name?: string; slug?: string; logo_url?: string }
  >({
    mutationFn: ({ id, ...body }) =>
      apiJson(`/v1/orgs/${encodeURIComponent(id)}`, { method: "PATCH", body }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["orgs"] }),
  });
}

export function useUploadOrgLogo() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, { id: string; file: File }>({
    mutationFn: async ({ id, file }) => {
      const form = new FormData();
      form.append("file", file);
      const res = await fetch(
        `/api/engine/v1/orgs/${encodeURIComponent(id)}/logo`,
        {
          method: "POST",
          credentials: "same-origin",
          body: form,
        },
      );
      const data = (await res.json().catch(() => null)) as unknown;
      if (!res.ok) throw parseApiError(res.status, data, res.headers);
      return data as Record<string, unknown>;
    },
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["orgs"] }),
  });
}

export function useDeleteOrgLogo() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: (id) =>
      apiJson(`/v1/orgs/${encodeURIComponent(id)}/logo`, { method: "DELETE" }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: ["orgs"] }),
  });
}

export function useUpdateServiceLimits() {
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
      restart_policy?: string;
      db_version?: string;
    }
  >({
    mutationFn: ({ id, ...body }) =>
      apiJson(`/v1/services/${encodeURIComponent(id)}`, {
        method: "PATCH",
        body,
      }),
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["services"] });
      void qc.invalidateQueries({ queryKey: ["service", vars.id] });
      void qc.invalidateQueries({ queryKey: ["service-connection", vars.id] });
    },
  });
}

/* ── Resend Email Provider, Workflow Preferences & Delivery Outbox ───────── */

export interface EmailConfigDTO {
  provider: string;
  enabled: boolean;
  configured: boolean;
  has_api_key: boolean;
  api_key_masked: string;
  from_name: string;
  from_email: string;
  reply_to?: string;
  org_id?: string;
  updated_at?: string;
}

export interface EmailEventPrefDTO {
  event_type: string;
  category: string;
  label: string;
  description: string;
  default_enabled: boolean;
  enabled: boolean;
}

export interface EmailLogDTO {
  id: string;
  org_id?: string;
  event_type: string;
  recipient: string;
  subject: string;
  status: string;
  provider_message_id?: string;
  attempts: number;
  last_error?: string;
  next_attempt_at?: string;
  created_at: string;
  sent_at?: string;
}

export interface EmailLogsPageDTO {
  logs: EmailLogDTO[];
  total: number;
  pagination: { page: number; limit: number; total: number };
}

export function useEmailConfig(orgId: string | undefined) {
  return useQuery<EmailConfigDTO, ApiError>({
    queryKey: ["email-config", orgId ?? "global"],
    queryFn: async () => {
      const qs = orgId ? `?org_id=${encodeURIComponent(orgId)}` : "";
      return apiJson<EmailConfigDTO>(`/v1/email/config${qs}`);
    },
    staleTime: 30_000,
  });
}

export function useUpdateEmailConfig(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<
    EmailConfigDTO,
    ApiError,
    {
      enabled: boolean;
      api_key?: string;
      from_name: string;
      from_email: string;
      reply_to?: string;
    }
  >({
    mutationFn: (body) =>
      apiJson("/v1/email/config", {
        method: "PUT",
        body: { ...body, org_id: orgId },
      }),
    onSuccess: (data) => {
      qc.setQueryData(["email-config", orgId ?? "global"], data);
      void qc.invalidateQueries({ queryKey: ["email-config"] });
    },
  });
}

export function useSendTestEmail(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<
    { status: string; message_id?: string; error?: string; log?: EmailLogDTO },
    ApiError,
    string
  >({
    mutationFn: (to) =>
      apiJson("/v1/email/test", {
        method: "POST",
        body: { org_id: orgId, to },
      }),
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["email-logs"] });
    },
  });
}

export function useEmailPreferences(orgId: string | undefined) {
  return useQuery<{ org_id?: string; events: EmailEventPrefDTO[] }, ApiError>({
    queryKey: ["email-prefs", orgId ?? "global"],
    queryFn: async () => {
      const qs = orgId ? `?org_id=${encodeURIComponent(orgId)}` : "";
      return apiJson(`/v1/email/preferences${qs}`);
    },
    staleTime: 30_000,
  });
}

export function useUpdateEmailPreferences(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<
    { org_id?: string; events: EmailEventPrefDTO[] },
    ApiError,
    Record<string, boolean>
  >({
    mutationFn: (preferences) =>
      apiJson("/v1/email/preferences", {
        method: "PUT",
        body: { org_id: orgId, preferences },
      }),
    onSuccess: (data) => {
      qc.setQueryData(["email-prefs", orgId ?? "global"], data);
    },
  });
}

export function useEmailLogs(
  orgId: string | undefined,
  opts: { status?: string; q?: string; page?: number; limit?: number } = {},
) {
  const status = opts.status && opts.status !== "all" ? opts.status : "";
  const q = opts.q?.trim() ?? "";
  const page = opts.page ?? 1;
  const limit = opts.limit ?? 20;
  return useQuery<EmailLogsPageDTO, ApiError>({
    queryKey: ["email-logs", orgId ?? "global", status, q, page, limit],
    queryFn: async () => {
      const params = new URLSearchParams();
      if (orgId) params.set("org_id", orgId);
      if (status) params.set("status", status);
      if (q) params.set("q", q);
      params.set("page", String(page));
      params.set("limit", String(limit));
      return apiJson<EmailLogsPageDTO>(`/v1/email/logs?${params.toString()}`);
    },
    staleTime: 10_000,
  });
}

export function useRetryEmailLog(orgId: string | undefined) {
  const qc = useQueryClient();
  return useMutation<EmailLogDTO, ApiError, string>({
    mutationFn: (id) => {
      const qs = orgId ? `?org_id=${encodeURIComponent(orgId)}` : "";
      return apiJson(`/v1/email/logs/${encodeURIComponent(id)}/retry${qs}`, {
        method: "POST",
      });
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["email-logs"] });
    },
  });
}

/* ── Dedicated Default Database Wildcard Domain & Lifecycle ─────────────── */

export interface DatabaseWildcardDTO {
  org_id?: string;
  wildcard_domain: string;
  verified: boolean;
  dns_provider_id?: string;
  tls_mode?: string;
  server_ipv4?: string;
  server_ipv6?: string;
  server_hostname?: string;
  required_records?: S["PreviewDomain"]["required_records"];
  check?: S["DNSResult"];
}

export function useDatabaseDomain(
  orgId: string | undefined,
  options?: { check?: boolean },
) {
  const wantCheck = Boolean(options?.check);
  return useQuery<DatabaseWildcardDTO, ApiError>({
    queryKey: ["database-domain", orgId ?? "global", wantCheck ? "check" : "meta"],
    queryFn: () => {
      const q = new URLSearchParams();
      if (orgId) q.set("org_id", orgId);
      if (wantCheck) q.set("check", "1");
      const qs = q.toString() ? `?${q.toString()}` : "";
      return apiJson<DatabaseWildcardDTO>(`/v1/domains/database${qs}`);
    },
    staleTime: wantCheck ? 15_000 : 60_000,
  });
}

export function useSetDatabaseDomain() {
  const qc = useQueryClient();
  return useMutation<
    DatabaseWildcardDTO,
    ApiError,
    { org_id?: string; wildcard_domain: string; dns_provider_id?: string }
  >({
    mutationFn: (body) =>
      apiJson<DatabaseWildcardDTO>("/v1/domains/database", {
        method: "PUT",
        body,
      }),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["database-domain"] });
    },
  });
}

export function useUpdateDatabaseHostname() {
  const qc = useQueryClient();
  return useMutation<
    { domain: S["DomainDTO"]; connection?: ServiceConnectionDTO },
    ApiError,
    {
      serviceId: string;
      action: "edit_prefix" | "regenerate" | "custom";
      prefix?: string;
      hostname?: string;
      replace?: boolean;
    }
  >({
    mutationFn: ({ serviceId, ...body }) =>
      apiJson(`/v1/services/${encodeURIComponent(serviceId)}/database-domain`, {
        method: "PATCH",
        body,
      }),
    onSuccess: (_, vars) => {
      void qc.invalidateQueries({ queryKey: ["domains", vars.serviceId] });
      void qc.invalidateQueries({ queryKey: ["domains-meta", vars.serviceId] });
      void qc.invalidateQueries({ queryKey: ["service-connection", vars.serviceId] });
      void qc.invalidateQueries({ queryKey: ["service", vars.serviceId] });
    },
  });
}

export function useDeleteDatabaseHostname() {
  const qc = useQueryClient();
  return useMutation<
    { service_id: string; expose_external: boolean; connection?: ServiceConnectionDTO },
    ApiError,
    string
  >({
    mutationFn: (serviceId) =>
      apiJson(`/v1/services/${encodeURIComponent(serviceId)}/database-domain`, {
        method: "DELETE",
      }),
    onSuccess: (_, serviceId) => {
      void qc.invalidateQueries({ queryKey: ["domains", serviceId] });
      void qc.invalidateQueries({ queryKey: ["domains-meta", serviceId] });
      void qc.invalidateQueries({ queryKey: ["service-connection", serviceId] });
      void qc.invalidateQueries({ queryKey: ["service", serviceId] });
    },
  });
}
