import { redirect } from "next/navigation";
import { Suspense } from "react";

import { resolveEntryRoute } from "@/components/auth/guard";
import { MonitorView } from "@/components/monitor/view";
import { Skeleton } from "@/components/ui/skeleton";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgMonitorPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full rounded-lg" />}>
      <MonitorView />
    </Suspense>
  );
}
