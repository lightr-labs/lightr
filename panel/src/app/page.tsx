import { PlugSocketIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";

import { FadeIn } from "@/components/motion/primitives";
import { StatusDot, getStatusLabel } from "@/components/shell/status-dot";
import { Badge } from "@/components/ui/badge";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { getEngineStatus } from "@/lib/engine-status";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

function EnvRow({ label, set }: { label: string; set: boolean }) {
  return (
    <div className="flex items-center justify-between gap-4">
      <span className="font-mono text-xs text-muted-foreground">{label}</span>
      <Badge variant={set ? "secondary" : "outline"} className="text-[11px] font-normal">
        {set ? "Configured" : "Missing"}
      </Badge>
    </div>
  );
}

export default async function OverviewPage() {
  const status = await getEngineStatus();
  const panelVersion = getPanelVersion();

  return (
    <FadeIn className="mx-auto flex w-full max-w-2xl flex-col gap-6 py-6">
      <div className="flex flex-col gap-1">
        <h1 className="text-lg font-semibold tracking-tight">Overview</h1>
        <p className="text-sm text-muted-foreground">
          Live engine connection state from the panel server environment.
        </p>
      </div>

      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div className="flex flex-col gap-1">
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Engine connection
            </CardTitle>
            <CardDescription>
              {status.reason ?? `Authenticated to ${status.engineHost}.`}
            </CardDescription>
          </div>
          <Badge variant="outline" className="gap-2 font-normal">
            <StatusDot state={status.state} />
            {getStatusLabel(status.state)}
          </Badge>
        </CardHeader>
        <Separator />
        <CardContent className="flex flex-col gap-3 pt-4 text-sm">
          <EnvRow label="PANEL_URL" set={status.panelUrlSet} />
          <EnvRow label="API_URL" set={status.apiUrlSet} />
          <EnvRow label="API_KEY" set={status.apiKeySet} />
          <Separator className="my-1" />
          <div className="flex items-center justify-between gap-4">
            <span className="text-xs text-muted-foreground">Panel version</span>
            <span className="font-mono text-xs">v{panelVersion}</span>
          </div>
          {status.engineVersion && (
            <div className="flex items-center justify-between gap-4">
              <span className="text-xs text-muted-foreground">Engine version</span>
              <span className="font-mono text-xs">v{status.engineVersion}</span>
            </div>
          )}
          {status.issues.length > 0 && (
            <div className="flex flex-col gap-1 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
              {status.issues.map((issue) => (
                <span key={issue} className="font-mono">
                  {issue}
                </span>
              ))}
            </div>
          )}
        </CardContent>
      </Card>
    </FadeIn>
  );
}
