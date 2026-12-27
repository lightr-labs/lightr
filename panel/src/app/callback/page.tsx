import { Suspense } from "react";

import { CallbackView } from "@/components/auth/callback";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

export default function CallbackPage() {
  const panelVersion = getPanelVersion();

  return (
    <Suspense fallback={null}>
      <CallbackView panelVersion={panelVersion} />
    </Suspense>
  );
}
