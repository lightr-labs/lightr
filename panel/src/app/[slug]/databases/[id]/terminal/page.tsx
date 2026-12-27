import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { TerminalSession } from "@/components/live/session";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function DatabaseTerminalPage({
  params,
}: {
  params: Promise<{ slug: string; id: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { id } = await params;
  return (
    <TerminalSession
      mode="exec"
      title="Database shell"
      backHref={`/databases/${id}`}
      backLabel="Database"
      serviceId={id}
    />
  );
}
