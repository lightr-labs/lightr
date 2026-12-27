import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { StorageView } from "@/components/storage/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgStoragePage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <StorageView initialTab="overview" />;
}
