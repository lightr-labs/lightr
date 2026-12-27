import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { TeamView } from "@/components/team/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgTeamPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <TeamView />;
}
