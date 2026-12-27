import { redirect } from "next/navigation";

import { resolveOrgPath } from "@/components/auth/guard";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function LegacyBlueprintsPage() {
  const snapshot = await getSessionSnapshot();
  redirect(resolveOrgPath(snapshot, "/blueprints"));
}
