import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { ProjectsView } from "@/components/projects/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgProjectsPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <ProjectsView />;
}
