"use client";

import { createContext, useContext, useMemo, type ReactNode } from "react";

import type { components } from "@/lib/api/schema";
import { orgHref } from "@/lib/org";

type OrgDTO = components["schemas"]["OrgDTO"];

export interface OrgContextValue {
  orgs: OrgDTO[];
  activeOrg: OrgDTO | null;
  slug: string | null;
  href: (path: string) => string;
}

const OrgContext = createContext<OrgContextValue>({
  orgs: [],
  activeOrg: null,
  slug: null,
  href: (path) => path,
});

export function OrgProvider({
  orgs,
  activeOrg,
  children,
}: {
  orgs: OrgDTO[];
  activeOrg: OrgDTO | null;
  children: ReactNode;
}) {
  const value = useMemo<OrgContextValue>(() => {
    const slug = activeOrg?.slug ?? orgs[0]?.slug ?? null;
    return {
      orgs,
      activeOrg,
      slug,
      href: (path: string) => orgHref(slug, path),
    };
  }, [orgs, activeOrg]);

  return <OrgContext.Provider value={value}>{children}</OrgContext.Provider>;
}

export function useOrgContext(): OrgContextValue {
  return useContext(OrgContext);
}
