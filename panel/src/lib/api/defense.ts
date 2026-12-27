"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

export function useShieldStatus() {
  return useQuery<S["ShieldStatus"], ApiError>({
    queryKey: ["shield-status"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/shield/status");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    refetchInterval: (query) => (query.state.data?.deadman_pending ? 5_000 : 30_000),
    refetchIntervalInBackground: false,
    staleTime: 10_000,
  });
}

export function useShieldRules() {
  return useQuery<S["ShieldRule"][], ApiError>({
    queryKey: ["shield-rules"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/shield/rules");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.rules;
    },
    staleTime: 30_000,
  });
}

export function useCreateShieldRule() {
  const qc = useQueryClient();
  return useMutation<
    S["ShieldRule"],
    ApiError,
    {
      proto: string;
      port_start: number;
      port_end?: number;
      action: string;
      source_cidr?: string;
      enabled: boolean;
      description?: string;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/shield/rules", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["shield-rules"] });
      void qc.invalidateQueries({ queryKey: ["shield-status"] });
    },
  });
}

export function useDeleteShieldRule() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/shield/rules/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["shield-rules"] });
      const previous = qc.getQueryData<S["ShieldRule"][]>(["shield-rules"]);
      if (previous) {
        qc.setQueryData<S["ShieldRule"][]>(
          ["shield-rules"],
          previous.filter((r) => r.id !== id),
        );
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: S["ShieldRule"][] } | undefined)?.previous;
      if (prev) qc.setQueryData(["shield-rules"], prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["shield-rules"] });
      void qc.invalidateQueries({ queryKey: ["shield-status"] });
    },
  });
}

export function useConfirmShield() {
  const qc = useQueryClient();
  return useMutation<{ confirmed: boolean }, ApiError, void>({
    mutationFn: async () => {
      const { data, error, response } = await engineClient.POST("/v1/shield/confirm");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["shield-status"] });
    },
  });
}

export function useShieldLockouts() {
  return useQuery<{ accounts: S["ShieldLockout"][]; sources: S["ShieldLockout"][] }, ApiError>({
    queryKey: ["shield-lockouts"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/shield/lockouts");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    refetchInterval: 30_000,
    refetchIntervalInBackground: false,
    staleTime: 10_000,
  });
}

export function useUnlockShield() {
  const qc = useQueryClient();
  return useMutation<{ unlocked: boolean; unbanned: boolean }, ApiError, { account?: string; ip?: string }>({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/shield/lockouts/unlock", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async (body) => {
      await qc.cancelQueries({ queryKey: ["shield-lockouts"] });
      const previous = qc.getQueryData<{ accounts: S["ShieldLockout"][]; sources: S["ShieldLockout"][] }>([
        "shield-lockouts",
      ]);
      if (previous) {
        qc.setQueryData(["shield-lockouts"], {
          accounts: body.account
            ? previous.accounts.filter((a) => a.target !== body.account)
            : previous.accounts,
          sources: body.ip
            ? previous.sources.filter((s) => s.target !== body.ip)
            : previous.sources,
        });
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: { accounts: S["ShieldLockout"][]; sources: S["ShieldLockout"][] } } | undefined)?.previous;
      if (prev) qc.setQueryData(["shield-lockouts"], prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["shield-lockouts"] });
      void qc.invalidateQueries({ queryKey: ["shield-status"] });
    },
  });
}

export function useSystemBackups() {
  return useQuery<S["SystemBackupTimeline"], ApiError>({
    queryKey: ["system-backups"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/system/backups");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    refetchInterval: (query) => {
      const st = query.state.data?.latest_status;
      return st === "running" || st === "queued" ? 5_000 : false;
    },
    refetchIntervalInBackground: false,
    staleTime: 20_000,
  });
}

export function useSystemBackupPolicy() {
  return useQuery<{ policy: S["SystemBackupPolicy"]; next_run_at: string }, ApiError>({
    queryKey: ["system-backup-policy"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/system/backups/policy");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: 60_000,
  });
}

export function useSaveSystemBackupPolicy() {
  const qc = useQueryClient();
  return useMutation<
    Record<string, unknown>,
    ApiError,
    {
      enabled: boolean;
      cron: string;
      timezone: string;
      target: string;
      verify_after?: boolean;
      retention_count: number;
      max_age_days: number;
      passphrase?: string;
    }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.PUT("/v1/system/backups/policy", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["system-backup-policy"] });
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function useTriggerSystemBackup() {
  const qc = useQueryClient();
  return useMutation<
    S["JobDTO"],
    ApiError,
    { passphrase?: string; target?: string; verify_after?: boolean; allow_key_only?: boolean }
  >({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/system/backups", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function usePinSystemBackup() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, { id: string; pinned: boolean }>({
    mutationFn: async ({ id, pinned }) => {
      const { data, error, response } = await engineClient.POST("/v1/system/backups/{id}/pin", {
        params: { path: { id } },
        body: { pinned },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onMutate: async ({ id, pinned }) => {
      await qc.cancelQueries({ queryKey: ["system-backups"] });
      const previous = qc.getQueryData<S["SystemBackupTimeline"]>(["system-backups"]);
      if (previous) {
        qc.setQueryData<S["SystemBackupTimeline"]>(["system-backups"], {
          ...previous,
          entries: previous.entries.map((e) => (e.id === id ? { ...e, pinned } : e)),
        });
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: S["SystemBackupTimeline"] } | undefined)?.previous;
      if (prev) qc.setQueryData(["system-backups"], prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function useVerifySystemBackup() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, string>({
    mutationFn: async (id) => {
      const { data, error, response } = await engineClient.POST("/v1/system/backups/{id}/verify", {
        params: { path: { id } },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function useAnalyzeSystemBackup() {
  return useMutation<S["RestoreReport"], ApiError, { id: string; passphrase?: string }>({
    mutationFn: async ({ id, passphrase }) => {
      const { data, error, response } = await engineClient.POST("/v1/system/backups/{id}/analyze", {
        params: { path: { id } },
        body: { passphrase },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useRestoreSystemBackup() {
  const qc = useQueryClient();
  return useMutation<S["JobDTO"], ApiError, { id: string; passphrase?: string; confirm_warnings?: boolean }>({
    mutationFn: async ({ id, passphrase, confirm_warnings }) => {
      const { data, error, response } = await engineClient.POST("/v1/system/backups/{id}/restore", {
        params: { path: { id } },
        body: { passphrase, confirm_warnings },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function useDeleteSystemBackup() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, string>({
    mutationFn: async (id) => {
      const { error, response } = await engineClient.DELETE("/v1/system/backups/{id}", {
        params: { path: { id } },
      });
      if (error || response.status >= 400) {
        throw parseApiError(response.status, error, response.headers);
      }
    },
    onMutate: async (id) => {
      await qc.cancelQueries({ queryKey: ["system-backups"] });
      const previous = qc.getQueryData<S["SystemBackupTimeline"]>(["system-backups"]);
      if (previous) {
        qc.setQueryData<S["SystemBackupTimeline"]>(["system-backups"], {
          ...previous,
          entries: previous.entries.filter((e) => e.id !== id),
        });
      }
      return { previous };
    },
    onError: (_, __, ctx) => {
      const prev = (ctx as { previous?: S["SystemBackupTimeline"] } | undefined)?.previous;
      if (prev) qc.setQueryData(["system-backups"], prev);
    },
    onSettled: () => {
      void qc.invalidateQueries({ queryKey: ["system-backups"] });
    },
  });
}

export function useMigrateStatus() {
  return useQuery<S["MigrateStatus"], ApiError>({
    queryKey: ["migrate-status"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/migrate/status");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useRecoveryStatus() {
  return useQuery<S["RecoveryStatus"], ApiError>({
    queryKey: ["recovery-status"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/recovery/status");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useMigrateReceive() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, string>({
    mutationFn: async (key) => {
      const { data, error, response } = await engineClient.POST("/v1/migrate/receive", {
        body: { key },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["migrate-status"] });
    },
  });
}

export function useMigrateResume() {
  const qc = useQueryClient();
  return useMutation<Record<string, unknown>, ApiError, void>({
    mutationFn: async () => {
      const { data, error, response } = await engineClient.POST("/v1/migrate/resume");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["migrate-status"] });
    },
  });
}

export function useAudits(filters: { method?: string; resource?: string; target_id?: string }) {
  return useQuery<S["AuditEntry"][], ApiError>({
    queryKey: ["audits", filters.method ?? "", filters.resource ?? "", filters.target_id ?? ""],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/system/audits", {
        params: {
          query: {
            method: filters.method || undefined,
            resource: filters.resource || undefined,
            target_id: filters.target_id || undefined,
            limit: 100,
          },
        },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.audits;
    },
    staleTime: 10_000,
  });
}

export function useLicense() {
  return useQuery<S["LicenseStatus"], ApiError>({
    queryKey: ["license"],
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/license");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: 5 * 60_000,
  });
}

export function useActivateLicense() {
  const qc = useQueryClient();
  return useMutation<S["LicenseStatus"], ApiError, string>({
    mutationFn: async (key) => {
      const { data, error, response } = await engineClient.POST("/v1/license", {
        body: { key },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["license"] });
    },
  });
}

export function useRemoveLicense() {
  const qc = useQueryClient();
  return useMutation<S["LicenseStatus"], ApiError, void>({
    mutationFn: async () => {
      const { data, error, response } = await engineClient.DELETE("/v1/license");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["license"] });
    },
  });
}
