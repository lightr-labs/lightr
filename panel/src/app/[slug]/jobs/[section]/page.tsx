import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { JobsView } from "@/components/jobs/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgJobsSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  const tab = section === "cron" ? "cron" : section === "config" ? "config" : "jobs";
  return <JobsView initialTab={tab} />;
}
