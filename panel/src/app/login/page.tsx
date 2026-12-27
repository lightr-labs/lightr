import { redirect } from "next/navigation";

import { LoginView } from "@/components/auth/login";
import { getSessionSnapshot } from "@/lib/session";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

export default async function LoginPage() {
  const [snapshot, panelVersion] = await Promise.all([
    getSessionSnapshot(),
    Promise.resolve(getPanelVersion()),
  ]);

  if (snapshot.status.state !== "connected") {
    redirect("/connect");
  }
  if (snapshot.initialized === false) {
    redirect("/setup");
  }
  if (snapshot.authenticated) {
    redirect("/overview");
  }

  return (
    <LoginView
      panelVersion={panelVersion}
      capabilities={snapshot.capabilities}
    />
  );
}
