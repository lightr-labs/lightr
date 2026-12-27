import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function IndexPage() {
  const snapshot = await getSessionSnapshot();
  redirect(resolveEntryRoute(snapshot));
}
