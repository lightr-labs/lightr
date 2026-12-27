import { redirect } from "next/navigation";
import { Suspense } from "react";

import { resolveEntryRoute } from "@/components/auth/guard";
import { LiveView } from "@/components/live/view";
import { Skeleton } from "@/components/ui/skeleton";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgLiveSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  return (
    <Suspense fallback={<Skeleton className="h-64 w-full rounded-lg" />}>
      <LiveView initialTab={section} />
    </Suspense>
  );
}
