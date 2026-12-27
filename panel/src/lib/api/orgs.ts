"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { engineClient } from "@/lib/api/client";
import { ApiError, parseApiError } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type S = components["schemas"];

export const ORG_KEYS = {
  all: ["orgs"] as const,
  audits: (orgId: string, filters: { method?: string; resource?: string }) =>
    ["org-audits", orgId, filters.method ?? "", filters.resource ?? ""] as const,
};

export function useOrgs(initialData?: S["OrgDTO"][]) {
  return useQuery<S["OrgDTO"][], ApiError>({
    queryKey: ORG_KEYS.all,
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/orgs");
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.orgs;
    },
    initialData,
    staleTime: 60_000,
  });
}

export function useCreateOrg() {
  const qc = useQueryClient();
  return useMutation<S["OrgDTO"], ApiError, { name: string; slug?: string }>({
    mutationFn: async (body) => {
      const { data, error, response } = await engineClient.POST("/v1/orgs", { body });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ORG_KEYS.all });
    },
  });
}

export function useOrgAudits(
  orgId: string | undefined,
  filters: { method?: string; resource?: string },
) {
  return useQuery<S["AuditEntry"][], ApiError>({
    queryKey: ORG_KEYS.audits(orgId ?? "", filters),
    enabled: Boolean(orgId),
    queryFn: async () => {
      const { data, error, response } = await engineClient.GET("/v1/orgs/{id}/audits", {
        params: {
          path: { id: orgId ?? "" },
          query: {
            method: filters.method || undefined,
            resource: filters.resource || undefined,
            limit: 100,
          },
        },
      });
      if (error || !data) throw parseApiError(response.status, error, response.headers);
      return data.audits;
    },
    staleTime: 15_000,
  });
}
