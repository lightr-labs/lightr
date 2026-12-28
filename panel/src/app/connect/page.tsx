import { redirect } from "next/navigation";

import { HostnameSetup } from "@/components/auth/hostname";
import { getSessionSnapshot } from "@/lib/session";

export const dynamic = "force-dynamic";

export default async function ConnectPage() {
  const snapshot = await getSessionSnapshot();
  if (snapshot.status.state === "connected" && snapshot.hostnameConfigured !== false) {
    if (snapshot.initialized === false) redirect("/setup");
    if (!snapshot.authenticated) redirect("/login");
    redirect("/overview");
  }

  return (
    <HostnameSetup
      initialHostname={snapshot.configuredHostname ?? ""}
      initialized={snapshot.initialized}
      authenticated={snapshot.authenticated}
    />
  );
}
