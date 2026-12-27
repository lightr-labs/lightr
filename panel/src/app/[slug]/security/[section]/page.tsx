import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { type SecurityTab, SecurityView } from "@/components/security/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

const SECURITY_TABS: readonly SecurityTab[] = [
  "providers",
  "passkeys",
  "keys",
  "sessions",
  "scans",
];

export default async function OrgSecuritySectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  const tab = SECURITY_TABS.includes(section as SecurityTab)
    ? (section as SecurityTab)
    : "providers";
  return <SecurityView initialTab={tab} />;
}
