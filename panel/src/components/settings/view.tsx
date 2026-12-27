"use client";

import { Add01Icon, Building02Icon, Key01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Skeleton } from "@/components/ui/skeleton";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { useActivateLicense, useLicense, useRemoveLicense } from "@/lib/api/defense";
import { errorMessage } from "@/lib/api/errors";
import { useCreateOrg } from "@/lib/api/orgs";
import { orgHref } from "@/lib/org";

export function SettingsView({ initialTab = "org" }: { initialTab?: "org" | "license" }) {
  const router = useRouter();
  const { orgs, activeOrg, href } = useOrgContext();
  const { data: license, isLoading } = useLicense();
  const activate = useActivateLicense();
  const remove = useRemoveLicense();
  const createOrg = useCreateOrg();

  const [key, setKey] = useState("");
  const [removeOpen, setRemoveOpen] = useState(false);
  const [orgName, setOrgName] = useState("");
  const [orgSlug, setOrgSlug] = useState("");

  const onTabChange = (next: string) => {
    const clean = next === "license" ? "license" : "org";
    router.replace(href(`/settings/${clean}`), { scroll: false });
  };

  const onCreateOrg = async () => {
    if (!orgName.trim()) return;
    try {
      const created = await createOrg.mutateAsync({
        name: orgName.trim(),
        slug: orgSlug.trim() || undefined,
      });
      setOrgName("");
      setOrgSlug("");
      toast.success(`Created ${created.name}.`);
      router.push(orgHref(created.slug, "/overview"));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onActivate = async () => {
    if (!key.trim()) return;
    try {
      await activate.mutateAsync(key.trim());
      setKey("");
      toast.success("License activated.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onRemove = async () => {
    try {
      await remove.mutateAsync();
      setRemoveOpen(false);
      toast.success("License removed.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const features = Object.entries(license?.features ?? {});

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">Settings</h1>
      </div>

      <Tabs value={initialTab} onValueChange={onTabChange}>
        <TabsList>
          <TabsTrigger value="org">Organizations</TabsTrigger>
          <TabsTrigger value="license">License</TabsTrigger>
        </TabsList>

        <TabsContent value="org" className="grid max-w-3xl grid-cols-1 gap-4 pt-4 md:grid-cols-2">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle className="flex items-center gap-2">
                <HugeiconsIcon icon={Building02Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                Organizations
              </CardTitle>
              <CardDescription>Active workspace routing context.</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-2 py-4">
              {orgs.length === 0 ? (
                <span className="text-xs text-muted-foreground">No organizations</span>
              ) : (
                orgs.map((org) => (
                  <button
                    key={org.id}
                    type="button"
                    onClick={() => router.push(orgHref(org.slug, "/overview"))}
                    className="flex items-center justify-between rounded-md border px-3 py-2 text-left text-xs transition-colors hover:bg-accent"
                  >
                    <span className="min-w-0">
                      <span className="block truncate font-medium text-foreground">
                        {org.name}
                      </span>
                      <span className="block truncate font-mono text-[10px] text-muted-foreground">
                        /org/{org.slug}
                      </span>
                    </span>
                    <StateBadge
                      state={org.id === activeOrg?.id ? "active" : "idle"}
                      label={org.id === activeOrg?.id ? "active" : org.role || "member"}
                    />
                  </button>
                ))
              )}
            </CardContent>
          </Card>

          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>New organization</CardTitle>
              <CardDescription>Creates an isolated workspace.</CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 py-4">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="org-name" className="text-xs">Name</Label>
                <Input
                  id="org-name"
                  placeholder="Platform"
                  value={orgName}
                  onChange={(e) => setOrgName(e.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="org-slug" className="text-xs">Slug</Label>
                <Input
                  id="org-slug"
                  placeholder="platform"
                  value={orgSlug}
                  onChange={(e) => setOrgSlug(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
            </CardContent>
            <CardFooter className="justify-end border-t py-3">
              <Button
                size="sm"
                disabled={!orgName.trim()}
                loading={createOrg.isPending}
                onClick={() => void onCreateOrg()}
              >
                <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Create org
              </Button>
            </CardFooter>
          </Card>
        </TabsContent>

        <TabsContent value="license" className="pt-4">
          {isLoading ? (
            <Skeleton className="h-64 max-w-xl rounded-lg" />
          ) : (
            <Card className="max-w-xl">
              <CardHeader className="flex flex-col gap-1.5">
                <div className="flex w-full items-center justify-between gap-3">
                  <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                    <HugeiconsIcon icon={Key01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                    License
                  </CardTitle>
                  <StateBadge
                    state={license?.verification === "valid" ? "active" : "idle"}
                    label={license?.edition || "community"}
                  />
                </div>
                <CardDescription>
                  Apache 2.0 core features are always unlocked.
                </CardDescription>
              </CardHeader>

              <CardContent className="flex flex-col gap-4">
                <div className="flex flex-col gap-2 rounded-md border p-3 text-xs">
                  <div className="flex items-center justify-between">
                    <span className="text-muted-foreground">Verification</span>
                    <span className="font-mono text-foreground">{license?.verification || "none"}</span>
                  </div>
                  {license?.licensee && (
                    <div className="flex items-center justify-between">
                      <span className="text-muted-foreground">Licensee</span>
                      <span className="font-mono text-foreground">{license.licensee}</span>
                    </div>
                  )}
                  <div className="flex items-center justify-between">
                    <span className="text-muted-foreground">Nodes</span>
                    <span className="font-mono tabular-nums text-foreground">
                      {license?.active_nodes ?? 0} / {license?.max_nodes ? license.max_nodes : "unlimited"}
                    </span>
                  </div>
                  <div className="flex items-center justify-between">
                    <span className="text-muted-foreground">Seats</span>
                    <span className="font-mono tabular-nums text-foreground">
                      {license?.active_seats ?? 0} / {license?.max_seats ? license.max_seats : "unlimited"}
                    </span>
                  </div>
                  {license?.expires_at && (
                    <div className="flex items-center justify-between">
                      <span className="text-muted-foreground">Expires</span>
                      <span className="font-mono text-foreground">{license.expires_at.slice(0, 10)}</span>
                    </div>
                  )}
                </div>

                {features.length > 0 && (
                  <div className="flex flex-col gap-1.5">
                    <span className="text-xs font-medium text-foreground">Enterprise entitlements</span>
                    <div className="grid grid-cols-2 gap-1.5 rounded-md border p-3">
                      {features.map(([flag, enabled]) => (
                        <div key={flag} className="flex items-center justify-between gap-2 text-xs">
                          <span className="truncate font-mono text-muted-foreground">{flag}</span>
                          <StateBadge state={enabled ? "active" : "idle"} label={enabled ? "on" : "off"} />
                        </div>
                      ))}
                    </div>
                  </div>
                )}

                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="license-key" className="text-xs">Commercial license key</Label>
                  <Textarea
                    id="license-key"
                    placeholder="Paste signed license key"
                    value={key}
                    onChange={(e) => setKey(e.target.value)}
                    className="min-h-20 font-mono text-xs"
                  />
                </div>
              </CardContent>

              <CardFooter className="flex items-center justify-between gap-3 border-t">
                {license?.license_id ? (
                  <Button variant="secondary" size="sm" onClick={() => setRemoveOpen(true)}>
                    Remove license
                  </Button>
                ) : (
                  <span className="font-mono text-[11px] text-muted-foreground">offline Ed25519</span>
                )}
                <Button
                  size="sm"
                  disabled={!key.trim()}
                  loading={activate.isPending}
                  onClick={() => void onActivate()}
                >
                  Activate license
                </Button>
              </CardFooter>
            </Card>
          )}
        </TabsContent>
      </Tabs>

      <ConfirmDialog
        open={removeOpen}
        onOpenChange={setRemoveOpen}
        title="Remove commercial license"
        description="Reverts instance to Apache 2.0 community edition."
        confirmLabel="Remove"
        destructive
        pending={remove.isPending}
        onConfirm={() => void onRemove()}
      />
    </FadeIn>
  );
}
