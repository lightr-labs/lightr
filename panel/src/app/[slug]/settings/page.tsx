import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { SettingsView } from "@/components/settings/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgSettingsPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <SettingsView initialTab="org" />;
}
