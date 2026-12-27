import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { BackupsView } from "@/components/backups/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgBackupsSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  const tab =
    section === "policy"
      ? "policy"
      : section === "destinations"
        ? "destinations"
        : "archives";
  return <BackupsView initialTab={tab} />;
}
