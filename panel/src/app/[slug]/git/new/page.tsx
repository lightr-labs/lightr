import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { GitView } from "@/components/git/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgGitNewPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <GitView mode="new" />;
}
