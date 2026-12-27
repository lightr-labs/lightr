import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { OverviewView } from "@/components/shell/overview";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgHomePage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);

  return <OverviewView initialStatus={snapshot.status} />;
}
