import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { NodesView } from "@/components/nodes/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgNodesPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <NodesView mode="list" />;
}
