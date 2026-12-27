import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { DatabaseForm } from "@/components/databases/form";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function NewDatabasePage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  return <DatabaseForm />;
}
