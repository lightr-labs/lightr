import { redirect } from "next/navigation";

import { orgHref } from "@/lib/org";

export const dynamic = "force-dynamic";

export default async function RedirectNewWorkloadPage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const { slug } = await params;
  redirect(orgHref(slug, "/projects/new"));
}
