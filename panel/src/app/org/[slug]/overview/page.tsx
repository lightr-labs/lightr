import {
  ArrowRight01Icon,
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
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { orgHref } from "@/lib/org";
import { getSessionSnapshot } from "@/lib/session";
import { getPanelVersion } from "@/lib/version";

export const dynamic = "force-dynamic";

export default async function OrgOverviewPage({
  params,
}: {
  params: Promise<{ slug: string }>;
}) {
  const snapshot = await getSessionSnapshot();
  const route = resolveEntryRoute(snapshot);
  if (route !== "/overview") redirect(route);

  const { slug } = await params;
  const { status, user, orgs } = snapshot;
  const panelVersion = getPanelVersion();
  const activeOrg = orgs.find((o) => o.slug === slug || o.id === slug) ?? snapshot.activeOrg;

  return (
    <FadeIn className="mx-auto flex w-full max-w-4xl flex-col gap-5 py-2">
      <div className="flex items-center justify-between gap-4">
        <div className="min-w-0">
          <h1 className="text-lg font-semibold tracking-tight">
            {activeOrg?.name ?? "Overview"}
          </h1>
          {activeOrg?.slug && (
            <p className="font-mono text-xs text-muted-foreground">
              /org/{activeOrg.slug}
            </p>
          )}
        </div>
      </div>

      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-4">
            <CardTitle className="flex items-center gap-2">
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Engine
            </CardTitle>
            <CardDescription className="truncate font-mono text-xs">
              {status.engineHost ?? "Unconfigured"}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-2.5 py-4 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">Panel</span>
              <span className="font-mono text-foreground">v{panelVersion}</span>
            </div>
            {status.engineVersion && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Engine</span>
                <span className="font-mono text-foreground">v{status.engineVersion}</span>
              </div>
            )}
            {typeof status.uptimeSec === "number" && (
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Uptime</span>
                <span className="font-mono text-foreground">{status.uptimeSec}s</span>
              </div>
            )}
          </CardContent>
          <CardFooter className="border-t py-3">
            <Button variant="outline" size="sm" asChild>
              <Link href="/connect">Engine connection</Link>
            </Button>
          </CardFooter>
        </Card>

        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-4">
            <div className="flex items-center justify-between gap-2">
              <CardTitle className="flex items-center gap-2">
                <HugeiconsIcon
                  icon={UserCircleIcon}
                  className="size-4 text-muted-foreground"
                  strokeWidth={1.75}
                />
                Session
              </CardTitle>
              {user?.role && (
                <span className="font-mono text-[11px] text-muted-foreground">
                  {user.role}
                </span>
              )}
            </div>
            <CardDescription className="truncate font-mono text-xs">
              {user?.email || user?.username || "Authenticated"}
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-1 flex-col gap-2.5 py-4 text-xs">
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">User</span>
              <span className="truncate text-foreground">
                {user?.name || user?.username || "—"}
              </span>
            </div>
            <div className="flex items-center justify-between gap-4">
              <span className="text-muted-foreground">Two-factor</span>
              <span className="font-mono text-foreground">
                {user?.totp_enabled ? "enabled" : "disabled"}
              </span>
            </div>
          </CardContent>
          <CardFooter className="border-t py-3">
            <Button variant="outline" size="sm" asChild>
              <Link href={orgHref(slug, "/settings")}>Settings</Link>
            </Button>
          </CardFooter>
        </Card>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        {[
          { href: orgHref(slug, "/workloads"), label: "Workloads", icon: Layers01Icon },
          { href: orgHref(slug, "/databases"), label: "Databases", icon: Database01Icon },
          { href: orgHref(slug, "/domains"), label: "Domains & TLS", icon: Globe02Icon },
        ].map((item) => (
          <Link
            key={item.href}
            href={item.href}
            className="flex items-center justify-between rounded-lg border border-border bg-card px-4 py-3 text-sm font-medium shadow-card transition-[background-color,transform] duration-150 ease-[var(--ease-out-ui)] hover:bg-accent active:scale-[0.98] motion-reduce:transform-none"
          >
            <span className="flex items-center gap-2.5">
              <HugeiconsIcon
                icon={item.icon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              {item.label}
            </span>
            <HugeiconsIcon
              icon={ArrowRight01Icon}
              className="size-3.5 text-muted-foreground"
              strokeWidth={1.75}
            />
          </Link>
        ))}
      </div>
    </FadeIn>
  );
}
