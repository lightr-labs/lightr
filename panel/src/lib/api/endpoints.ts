"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { startPasskeyAssertion } from "@/lib/passkey";
import type { EngineStatus } from "@/lib/status";

type Schemas = components["schemas"];

export const QUERY_KEYS = {
  status: ["engine-status"] as const,
  authStatus: ["auth-status"] as const,
  capabilities: ["auth-capabilities"] as const,
  me: ["auth-me"] as const,
  pair: ["pair-status"] as const,
};

async function postJson<T>(url: string, payload?: unknown): Promise<T> {
  const res = await fetch(url, {
    method: "POST",
    credentials: "same-origin",
    headers: { "Content-Type": "application/json" },
    body: payload === undefined ? undefined : JSON.stringify(payload),
  });
  if (res.status === 204) {
    return undefined as T;
  }
  const data = (await res.json().catch(() => null)) as unknown;
  if (!res.ok) {
    throw parseApiError(res.status, data, res.headers);
  }
  return data as T;
}

export function useEngineStatus(initialData?: EngineStatus) {
  return useQuery<EngineStatus, ApiError>({
    queryKey: QUERY_KEYS.status,
    queryFn: async () => {
      const res = await fetch("/api/status", { cache: "no-store" });
      const data = (await res.json().catch(() => null)) as unknown;
      if (!res.ok) throw parseApiError(res.status, data, res.headers);
      return data as EngineStatus;
    },
    initialData,
    refetchInterval: 60_000,
    refetchIntervalInBackground: false,
    staleTime: 30_000,
  });
}

export function useAuthStatus() {
  return useQuery<Schemas["AuthStatus"], ApiError>({
    queryKey: QUERY_KEYS.authStatus,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/auth/status");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: 60_000,
  });
}

export function useCapabilities() {
  return useQuery<Schemas["AuthCapabilities"], ApiError>({
    queryKey: QUERY_KEYS.capabilities,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/auth/capabilities");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    staleTime: 60_000,
  });
}

export function useMe(enabled = true) {
  return useQuery<Schemas["PrincipalDTO"], ApiError>({
    queryKey: QUERY_KEYS.me,
    enabled,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/auth/me");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    retry: false,
    staleTime: 60_000,
  });
}

export function useSetup() {
  const qc = useQueryClient();
  return useMutation<Schemas["SetupResponse"], ApiError, Schemas["SetupRequest"]>({
    mutationFn: (payload) => postJson<Schemas["SetupResponse"]>("/api/auth/setup", payload),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.authStatus });
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.capabilities });
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.me });
    },
  });
}

export function useLogin() {
  const qc = useQueryClient();
  return useMutation<Schemas["AuthSessionResponse"], ApiError, Schemas["LoginRequest"]>({
    mutationFn: (payload) => postJson<Schemas["AuthSessionResponse"]>("/api/auth/login", payload),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.me });
    },
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation<void, ApiError, void>({
    mutationFn: () => postJson<void>("/api/auth/logout"),
    onSuccess: () => {
      qc.removeQueries({ queryKey: QUERY_KEYS.me });
    },
  });
}

export function usePasskeyLogin() {
  const qc = useQueryClient();
  return useMutation<Schemas["AuthSessionResponse"], ApiError, void>({
    mutationFn: async () => {
      const { data: opts, error, response } = await engineClient.POST(
        "/v1/auth/passkey/login/options",
      );
      if (error || !opts) {
        throw parseApiError(response.status, error, response.headers);
      }
      const assertion = await startPasskeyAssertion(opts);
      return postJson<Schemas["AuthSessionResponse"]>("/api/auth/passkey", assertion);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.me });
    },
  });
}

export function useOAuthStart() {
  return useMutation<Schemas["OAuthStartResponse"], ApiError, { kind: string }>({
    mutationFn: async ({ kind }) => {
      const { data, error, response } = await engineClient.POST(
        "/v1/auth/oauth/{kind}/start",
        { params: { path: { kind } } },
      );
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
  });
}

export function useOAuthCallback() {
  const qc = useQueryClient();
  return useMutation<
    Schemas["AuthSessionResponse"],
    ApiError,
    { kind: string; code: string; state: string }
  >({
    mutationFn: (payload) => postJson<Schemas["AuthSessionResponse"]>("/api/auth/oauth", payload),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.me });
    },
  });
}

export interface PairCheckResult {
  reachable: boolean;
  authenticated: boolean;
  engineVersion?: string;
  hostname?: string;
  handshake?: Schemas["HandshakeResult"];
  error?: string;
}

export function usePairCheck() {
  const qc = useQueryClient();
  return useMutation<PairCheckResult, ApiError, { apiUrl?: string; frontendVersion?: string }>({
    mutationFn: (payload) => postJson<PairCheckResult>("/api/pair", payload),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: QUERY_KEYS.status });
    },
  });
}
