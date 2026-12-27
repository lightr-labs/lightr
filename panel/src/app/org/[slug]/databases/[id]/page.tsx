import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { DatabasePage } from "@/components/databases/page";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgDatabaseDetailPage({
  params,
}: {
  params: Promise<{ slug: string; id: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { id } = await params;
  return <DatabasePage id={id} />;
}
