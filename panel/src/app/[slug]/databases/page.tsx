import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { DatabasesView } from "@/components/databases/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgDatabasesPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <DatabasesView />;
}
