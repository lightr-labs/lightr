import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { SecurityView } from "@/components/security/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgSecurityPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <SecurityView initialTab="providers" />;
}
