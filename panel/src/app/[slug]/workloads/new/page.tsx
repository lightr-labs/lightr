import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { WorkloadForm } from "@/components/workloads/form";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function NewWorkloadPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <WorkloadForm />;
}
