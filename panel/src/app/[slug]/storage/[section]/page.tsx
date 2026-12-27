import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { type StorageTab, StorageView } from "@/components/storage/view";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

const STORAGE_TABS: readonly StorageTab[] = [
  "overview",
  "containers",
  "images",
  "volumes",
  "networks",
  "files",
];

export default async function OrgStorageSectionPage({
  params,
}: {
  params: Promise<{ slug: string; section: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);
  const { section } = await params;
  const tab = STORAGE_TABS.includes(section as StorageTab)
    ? (section as StorageTab)
    : "overview";
  return <StorageView initialTab={tab} />;
}
