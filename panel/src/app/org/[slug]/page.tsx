import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function OrgIndexPage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { slug } = await params;
  redirect(`/org/${encodeURIComponent(slug)}/overview`);
}
