import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { BlueprintsView } from "@/components/blueprints/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgBlueprintsNewPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <BlueprintsView />;
}
