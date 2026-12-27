import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { SettingsView } from "@/components/settings/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgSettingsSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  return <SettingsView initialTab={section === "license" ? "license" : "org"} />;
}
