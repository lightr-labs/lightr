import { PlugSocketIcon, UserCircleIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { redirect } from "next/navigation";

import { resolveEntryRoute } from "@/components/auth/guard";
import { FadeIn } from "@/components/motion/motion";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { getSessionSnapshot } from "@/lib/session";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

export default async function OverviewPage() {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") {
    redirect(route);
  }

  const { status, user } = snapshot;
  const panelVersion = getPanelVersion();

  return (
    <FadeIn className="mx-auto flex w-full max-w-3xl flex-col gap-6 py-4">
      <div className="flex flex-col gap-1">
        <h1 className="text-lg font-semibold tracking-tight">Overview</h1>
        <p className="text-sm text-muted-foreground">
          Authenticated control-plane status for your connected lightr engine.
        </p>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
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
                {status.engineHost ?? "Connected host"}
              </CardDescription>
            </div>
            <Badge variant="outline" className="gap-2 font-normal">
              <StatusDot state={status.state} />
              {getStatusLabel(status.state)}
            </Badge>
          </CardHeader>
          <Separator />
          <CardContent className="flex flex-col gap-2.5 pt-4 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">Panel version</span>
              <span className="font-mono">v{panelVersion}</span>
            </div>
            {status.engineVersion && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Engine version</span>
                <span className="font-mono">v{status.engineVersion}</span>
              </div>
            )}
            {typeof status.uptimeSec === "number" && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Engine uptime</span>
                <span className="font-mono">{status.uptimeSec}s</span>
              </div>
            )}
          </CardContent>
          <CardFooter className="border-t pt-3">
            <Button variant="outline" size="sm" asChild>
              <Link href="/connect">Connection details</Link>
            </Button>
          </CardFooter>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-start justify-between gap-4">
            <div className="flex flex-col gap-1">
              <CardTitle className="flex items-center gap-2 text-sm font-medium">
                <HugeiconsIcon
                  icon={UserCircleIcon}
                  className="size-4 text-muted-foreground"
                  strokeWidth={1.75}
                />
                Active session
              </CardTitle>
              <CardDescription>{user?.email || user?.username || "Signed in"}</CardDescription>
            </div>
            <Badge variant="secondary" className="font-mono text-[11px] font-normal">
              {user?.role}
            </Badge>
          </CardHeader>
          <Separator />
          <CardContent className="flex flex-col gap-2.5 pt-4 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">Account</span>
              <span>{user?.name || user?.username || "Operator"}</span>
            </div>
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">2FA status</span>
              <span className="font-mono">
                {user?.totp_enabled ? "Enabled" : "Disabled"}
              </span>
            </div>
          </CardContent>
        </Card>
      </div>
    </FadeIn>
  );
}
