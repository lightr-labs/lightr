import { PairView } from "@/components/auth/pair";
import { getSessionSnapshot } from "@/lib/session";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

export default async function ConnectPage() {
  const [snapshot, panelVersion] = await Promise.all([
    getSessionSnapshot(),
    Promise.resolve(getPanelVersion()),
  ]);

  return (
    <PairView
      panelVersion={panelVersion}
      initialStatus={snapshot.status}
      initialized={snapshot.initialized}
      authenticated={snapshot.authenticated}
    />
  );
}
