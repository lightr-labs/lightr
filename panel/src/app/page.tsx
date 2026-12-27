import { PlugSocketIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";

import { FadeIn } from "@/components/motion/primitives";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { getServerEnv } from "@/lib/env";
import { getPanelVersion } from "@/lib/version";

export default function OverviewPage() {
  const env = getServerEnv();
  const version = getPanelVersion();
  const defaultEngine = env.NEXT_PUBLIC_DEFAULT_ENGINE_URL;

  return (
    <FadeIn className="mx-auto flex w-full max-w-2xl flex-col gap-6 py-8">
      <div className="flex flex-col gap-1.5">
        <h1 className="text-xl font-semibold tracking-tight">Overview</h1>
        <p className="text-sm text-muted-foreground">
          Decoupled panel shell ready to pair with a running {env.NEXT_PUBLIC_APP_NAME} engine.
        </p>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div className="flex flex-col gap-1">
            <CardTitle className="flex items-center gap-2 text-base">
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Engine connection
            </CardTitle>
            <CardDescription>
              No engine session is active in this browser.
            </CardDescription>
          </div>
          <Badge variant="outline">Disconnected</Badge>
        </CardHeader>
        <Separator />
        <CardContent className="flex flex-col gap-3 pt-4 text-sm">
          <div className="flex items-center justify-between gap-4">
            <span className="text-muted-foreground">Panel mode</span>
            <span className="font-mono text-xs">{env.PANEL_MODE}</span>
          </div>
          <div className="flex items-center justify-between gap-4">
            <span className="text-muted-foreground">Default engine URL</span>
            <span className="font-mono text-xs">
              {defaultEngine ?? "Unset (configure at pairing)"}
            </span>
          </div>
          <div className="flex items-center justify-between gap-4">
            <span className="text-muted-foreground">Panel version</span>
            <span className="font-mono text-xs">v{version}</span>
          </div>
        </CardContent>
      </Card>
    </FadeIn>
  );
}
