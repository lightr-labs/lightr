import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { AuditView } from "@/components/audit/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgAuditPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <AuditView />;
}
