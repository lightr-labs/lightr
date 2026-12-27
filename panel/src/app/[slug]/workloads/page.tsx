import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { WorkloadsView } from "@/components/workloads/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgWorkloadsPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <WorkloadsView />;
}
