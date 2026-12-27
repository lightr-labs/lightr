import { redirect } from "next/navigation";

import { orgHref } from "@/lib/org";

export const dynamic = "force-dynamic";

export default async function OrgLiveSectionPage({
  params,
  searchParams,
}: {
  params: Promise<{ slug: string; section: string }>;
  searchParams: Promise<Record<string, string | string[] | undefined>>;
}) {
  const { slug, section } = await params;
  const sp = await searchParams;
  const serviceId = typeof sp.service === "string" ? sp.service : "";
  if (section === "terminal" && serviceId) {
    redirect(orgHref(slug, `/workloads/${serviceId}/terminal`));
  }
  if (section === "console" && serviceId) {
    redirect(orgHref(slug, `/databases/${serviceId}/console`));
  }
  const tab = section === "logs" ? "logs" : section === "events" ? "events" : "metrics";
  const qs = new URLSearchParams({ tab });
  if (serviceId) qs.set("service", serviceId);
  redirect(orgHref(slug, `/monitor?${qs.toString()}`));
}
