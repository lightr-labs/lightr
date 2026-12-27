import {
  Database01Icon,
  Globe02Icon,
  Layers01Icon,
  PlugSocketIcon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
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
    <FadeIn className="mx-auto flex w-full max-w-4xl flex-col gap-5 py-2">
      <div className="flex items-center justify-between gap-4">
        <h1 className="text-lg font-semibold tracking-tight">Overview</h1>
        <Badge variant="outline" className="gap-2 font-mono text-[11px] font-normal">
          <StatusDot state={status.state} />
          {getStatusLabel(status.state)}
        </Badge>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between gap-3 pb-3">
            <div className="flex flex-col gap-0.5">
              <CardTitle className="flex items-center gap-2 text-sm font-medium">
                <HugeiconsIcon
                  icon={PlugSocketIcon}
                  className="size-4 text-muted-foreground"
                  strokeWidth={1.75}
                />
                Engine
              </CardTitle>
              <CardDescription className="font-mono text-xs">
                {status.engineHost ?? "—"}
              </CardDescription>
            </div>
          </CardHeader>
          <Separator />
          <CardContent className="flex flex-col gap-2 pt-3.5 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">Panel</span>
              <span className="font-mono">v{panelVersion}</span>
            </div>
            {status.engineVersion && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Engine</span>
                <span className="font-mono">v{status.engineVersion}</span>
              </div>
            )}
            {typeof status.uptimeSec === "number" && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Uptime</span>
                <span className="font-mono">{status.uptimeSec}s</span>
              </div>
            )}
          </CardContent>
          <CardFooter className="border-t pt-3">
            <Button variant="outline" size="sm" asChild>
              <Link href="/connect">Connection</Link>
            </Button>
          </CardFooter>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between gap-3 pb-3">
            <div className="flex flex-col gap-0.5">
              <CardTitle className="flex items-center gap-2 text-sm font-medium">
                <HugeiconsIcon
                  icon={UserCircleIcon}
                  className="size-4 text-muted-foreground"
                  strokeWidth={1.75}
                />
                Session
              </CardTitle>
              <CardDescription className="font-mono text-xs">
                {user?.email || user?.username || "active"}
              </CardDescription>
            </div>
            <Badge variant="secondary" className="font-mono text-[11px] font-normal">
              {user?.role}
            </Badge>
          </CardHeader>
          <Separator />
          <CardContent className="flex flex-col gap-2 pt-3.5 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">User</span>
              <span>{user?.name || user?.username || "—"}</span>
            </div>
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">2FA</span>
              <span className="font-mono">{user?.totp_enabled ? "on" : "off"}</span>
            </div>
          </CardContent>
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        {[
          { href: "/workloads", label: "Workloads", icon: Layers01Icon },
          { href: "/databases", label: "Databases", icon: Database01Icon },
          { href: "/domains", label: "Domains & TLS", icon: Globe02Icon },
        ].map((item) => (
          <Link
            key={item.href}
            href={item.href}
            className="flex items-center justify-between rounded-lg border bg-card px-4 py-3 text-sm font-medium transition-colors hover:bg-accent active:scale-[0.98] motion-reduce:transform-none"
          >
            <span className="flex items-center gap-2.5">
              <HugeiconsIcon
                icon={item.icon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              {item.label}
            </span>
          </Link>
        ))}
      </div>
    </FadeIn>
  );
}
