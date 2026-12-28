import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { DomainsView } from "@/components/domains/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgDomainsSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  const tab =
    section === "rules" || section === "preview" || section === "database"
      ? section
      : "domains";
  return <DomainsView initialTab={tab} />;
}
