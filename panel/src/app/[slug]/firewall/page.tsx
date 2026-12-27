import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { FirewallView } from "@/components/firewall/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgFirewallPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <FirewallView initialTab="rules" />;
}
