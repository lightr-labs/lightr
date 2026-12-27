import { redirect } from "next/navigation";

import { resolveOrgPath } from "@/components/auth/guard";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function LegacyMonitorPage() {
  const snapshot = await getSessionSnapshot();
  redirect(resolveOrgPath(snapshot, "/monitor"));
}
