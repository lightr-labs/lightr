import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { BackupsView } from "@/components/backups/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgBackupsPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <BackupsView initialTab="archives" />;
}
