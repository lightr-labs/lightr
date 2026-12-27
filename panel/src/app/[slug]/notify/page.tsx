import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { NotifyView } from "@/components/notify/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgNotifyPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <NotifyView />;
}
