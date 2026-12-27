import { redirect } from "next/navigation";

import { orgHref } from "@/lib/org";

export const dynamic = "force-dynamic";

export default async function RedirectWorkloadTerminalPage({
  params,
}: {
  params: Promise<{ slug: string; id: string }>;
}) {
  const { slug, id } = await params;
  redirect(orgHref(slug, `/projects/${id}/terminal`));
}
