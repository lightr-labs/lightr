import { redirect } from "next/navigation";

import { resolveOrgPath } from "@/components/auth/guard";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function LegacyOrgPrefixRedirect({
  params,
}: {
  params: Promise<{ rest?: string[] }>;
}) {
  const { rest } = await params;
  if (!rest || rest.length === 0) {
    const snapshot = await getSessionSnapshot();
    redirect(resolveOrgPath(snapshot, "/overview"));
  }
  const [slug, ...tail] = rest;
  if (!slug) {
    redirect("/");
  }
  const encodedSlug = encodeURIComponent(slug);
  if (tail.length === 0 || (tail.length === 1 && tail[0] === "overview")) {
    redirect(`/${encodedSlug}`);
  }
  redirect(`/${encodedSlug}/${tail.map(encodeURIComponent).join("/")}`);
}
