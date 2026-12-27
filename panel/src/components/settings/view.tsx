"use client";

import {
  Add01Icon,
  ArrowRight01Icon,
  Building02Icon,
  CloudUploadIcon,
  GitBranchIcon,
  HardDriveIcon,
  Key01Icon,
  Notification01Icon,
  PlugSocketIcon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { AuditView } from "@/components/audit/view";
import { GitView } from "@/components/git/view";
import { FadeIn } from "@/components/motion/motion";
import { NotifyView } from "@/components/notify/view";
import { SecurityView } from "@/components/security/view";
import { AvatarPicker, MediaAvatar } from "@/components/shared/avatar";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { TeamView } from "@/components/team/view";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { useActivateLicense, useLicense, useRemoveLicense } from "@/lib/api/defense";
import { useEngineStatus, useMe } from "@/lib/api/endpoints";
import { errorMessage } from "@/lib/api/errors";
import { useCreateOrg } from "@/lib/api/orgs";
import {
  useDeleteMyAvatar,
  useDeleteOrgLogo,
  useUpdateMe,
  useUpdateOrg,
  useUploadMyAvatar,
  useUploadOrgLogo,
} from "@/lib/api/platform";
import { orgHref } from "@/lib/org";

export type SettingsTab =
  | "general"
  | "git"
  | "notifications"
  | "team"
  | "security"
  | "audit"
  | "engine"
  | "system";

const TAB_ALIASES: Record<string, SettingsTab> = {
  general: "general",
  org: "general",
  profile: "general",
  git: "git",
  integrations: "git",
  notifications: "notifications",
  notify: "notifications",
  email: "notifications",
  team: "team",
  members: "team",
  security: "security",
  auth: "security",
  audit: "audit",
  engine: "engine",
  system: "system",
  storage: "system",
  license: "system",
};

function SettingsLinkRow({
  href,
  icon,
  title,
  meta,
}: {
  href: string;
  icon: typeof PlugSocketIcon;
  title: string;
  meta: string;
}) {
  return (
    <Link
      href={href}
      className="flex items-center justify-between gap-3 rounded-md border px-3 py-2.5 transition-colors hover:bg-accent"
    >
      <span className="flex min-w-0 items-center gap-2.5">
        <HugeiconsIcon
          icon={icon}
          className="size-4 shrink-0 text-muted-foreground"
          strokeWidth={1.75}
        />
        <span className="min-w-0">
          <span className="block truncate text-xs font-medium text-foreground">
            {title}
          </span>
          <span className="block truncate font-mono text-[10.5px] text-muted-foreground">
            {meta}
          </span>
        </span>
      </span>
      <HugeiconsIcon
        icon={ArrowRight01Icon}
        className="size-3.5 shrink-0 text-muted-foreground"
        strokeWidth={1.75}
      />
    </Link>
  );
}

export function SettingsView({
  initialTab = "general",
  initialShowLicense = false,
}: {
  initialTab?: string;
  initialShowLicense?: boolean;
}) {
  const router = useRouter();
  const { orgs, activeOrg, href } = useOrgContext();
  const { data: license } = useLicense();
  const { data: me } = useMe();
  const { data: engineStatus } = useEngineStatus();

  const activate = useActivateLicense();
  const remove = useRemoveLicense();
  const createOrg = useCreateOrg();
  const updateOrg = useUpdateOrg();
  const uploadOrgLogo = useUploadOrgLogo();
  const deleteOrgLogo = useDeleteOrgLogo();
  const updateMe = useUpdateMe();
  const uploadMyAvatar = useUploadMyAvatar();
  const deleteMyAvatar = useDeleteMyAvatar();

  const [licenseExpanded, setLicenseExpanded] = useState(initialShowLicense);
  const [key, setKey] = useState("");
  const [removeOpen, setRemoveOpen] = useState(false);
  const [orgName, setOrgName] = useState("");
  const [orgSlug, setOrgSlug] = useState("");
  const [editOrgName, setEditOrgName] = useState("");
  const [editOrgSlug, setEditOrgSlug] = useState("");
  const [editUserName, setEditUserName] = useState("");

  const currentTab: SettingsTab = TAB_ALIASES[initialTab] ?? "general";

  const activeOrgLogo =
    (activeOrg as (typeof activeOrg & { logo_url?: string }) | null)?.logo_url ?? "";
  const meAvatar =
    (me as (typeof me & { avatar_url?: string }) | null)?.avatar_url ?? "";

  const isLicensed = license?.verification === "valid" && Boolean(license?.license_id);
  const features = Object.entries(license?.features ?? {});

  const onTabChange = (next: string) => {
    const clean = TAB_ALIASES[next] ?? "general";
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

  const onSaveActiveOrg = async () => {
    if (!activeOrg) return;
    try {
      await updateOrg.mutateAsync({
        id: activeOrg.id,
        name: editOrgName.trim() || activeOrg.name,
        slug: editOrgSlug.trim() || activeOrg.slug,
      });
      toast.success("Organization updated.");
      router.refresh();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onSaveProfile = async () => {
    if (!me) return;
    try {
      await updateMe.mutateAsync({
        name: editUserName.trim() || me.name,
      });
      toast.success("Profile updated.");
      router.refresh();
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

  return (
    <FadeIn className="flex flex-col gap-5 pb-10">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">
          Settings
        </h1>
      </div>

      <Tabs value={currentTab} onValueChange={onTabChange}>
        <div className="overflow-x-auto pb-0.5">
          <TabsList>
            <TabsTrigger value="general">General</TabsTrigger>
            <TabsTrigger value="git">Git</TabsTrigger>
            <TabsTrigger value="notifications">Notifications</TabsTrigger>
            <TabsTrigger value="team">Team</TabsTrigger>
            <TabsTrigger value="security">Security</TabsTrigger>
            <TabsTrigger value="audit">Audit</TabsTrigger>
            <TabsTrigger value="engine">Engine</TabsTrigger>
            <TabsTrigger value="system">System</TabsTrigger>
          </TabsList>
        </div>

        {/* General: Profile + Organization branding + Switcher */}
        <TabsContent value="general" className="flex w-full flex-col gap-4 pt-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle className="flex items-center gap-2">
                <HugeiconsIcon
                  icon={UserCircleIcon}
                  className="size-4 text-muted-foreground"
                  strokeWidth={1.75}
                />
                Profile
              </CardTitle>
              <CardDescription className="font-mono text-xs">
                {me?.email || me?.username || "Active user"}
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4 py-4">
              <AvatarPicker
                label={me?.name || me?.username || "User"}
                value={meAvatar}
                fallback={me?.name || me?.email || "U"}
                rounded="full"
                busy={uploadMyAvatar.isPending || updateMe.isPending || deleteMyAvatar.isPending}
                onUpload={async (file) => {
                  await uploadMyAvatar.mutateAsync(file);
                  router.refresh();
                }}
                onSaveUrl={async (url) => {
                  await updateMe.mutateAsync({ avatar_url: url });
                  router.refresh();
                }}
                onRemove={async () => {
                  await deleteMyAvatar.mutateAsync();
                  router.refresh();
                }}
              />
              <div className="grid grid-cols-1 gap-3 border-t pt-4 sm:grid-cols-2">
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="profile-name" className="text-xs">Display name</Label>
                  <Input
                    id="profile-name"
                    value={editUserName || me?.name || ""}
                    onChange={(e) => setEditUserName(e.target.value)}
                    className="h-8 text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Role</Label>
                  <Input
                    readOnly
                    value={me?.role || "member"}
                    className="h-8 bg-muted/40 font-mono text-xs text-muted-foreground"
                  />
                </div>
              </div>
            </CardContent>
            <CardFooter className="justify-end border-t py-3">
              <Button size="sm" loading={updateMe.isPending} onClick={() => void onSaveProfile()}>
                Save profile
              </Button>
            </CardFooter>
          </Card>

          {activeOrg && (
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle className="flex items-center gap-2">
                  <HugeiconsIcon
                    icon={Building02Icon}
                    className="size-4 text-muted-foreground"
                    strokeWidth={1.75}
                  />
                  Organization
                </CardTitle>
                <CardDescription>/{activeOrg.slug}</CardDescription>
              </CardHeader>
              <CardContent className="flex flex-col gap-4 py-4">
                <AvatarPicker
                  label={activeOrg.name}
                  value={activeOrgLogo}
                  fallback={activeOrg.name}
                  rounded="md"
                  busy={uploadOrgLogo.isPending || updateOrg.isPending || deleteOrgLogo.isPending}
                  onUpload={async (file) => {
                    await uploadOrgLogo.mutateAsync({ id: activeOrg.id, file });
                    router.refresh();
                  }}
                  onSaveUrl={async (url) => {
                    await updateOrg.mutateAsync({ id: activeOrg.id, logo_url: url });
                    router.refresh();
                  }}
                  onRemove={async () => {
                    await deleteOrgLogo.mutateAsync(activeOrg.id);
                    router.refresh();
                  }}
                />
                <div className="grid grid-cols-1 gap-3 border-t pt-4 sm:grid-cols-2">
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="edit-org-name" className="text-xs">Name</Label>
                    <Input
                      id="edit-org-name"
                      value={editOrgName || activeOrg.name}
                      onChange={(e) => setEditOrgName(e.target.value)}
                      className="h-8 text-xs"
                    />
                  </div>
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="edit-org-slug" className="text-xs">Slug</Label>
                    <Input
                      id="edit-org-slug"
                      value={editOrgSlug || activeOrg.slug}
                      onChange={(e) => setEditOrgSlug(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                </div>
              </CardContent>
              <CardFooter className="justify-end border-t py-3">
                <Button size="sm" loading={updateOrg.isPending} onClick={() => void onSaveActiveOrg()}>
                  Save organization
                </Button>
              </CardFooter>
            </Card>
          )}
          </div>

          <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Workspaces</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-2 py-4">
                {orgs.length === 0 ? (
                  <span className="text-xs text-muted-foreground">No organizations</span>
                ) : (
                  orgs.map((org) => {
                    const logo = (org as typeof org & { logo_url?: string }).logo_url;
                    return (
                      <button
                        key={org.id}
                        type="button"
                        onClick={() => router.push(orgHref(org.slug, "/overview"))}
                        className="flex items-center justify-between gap-2 rounded-md border px-3 py-2 text-left text-xs transition-colors hover:bg-accent"
                      >
                        <span className="flex min-w-0 items-center gap-2.5">
                          <MediaAvatar src={logo} alt={org.name} fallback={org.name} size="sm" rounded="md" />
                          <span className="min-w-0">
                            <span className="block truncate font-medium text-foreground">{org.name}</span>
                            <span className="block truncate font-mono text-[10px] text-muted-foreground">/{org.slug}</span>
                          </span>
                        </span>
                        <StateBadge
                          state={org.id === activeOrg?.id ? "active" : "idle"}
                          label={org.id === activeOrg?.id ? "active" : org.role || "member"}
                        />
                      </button>
                    );
                  })
                )}
              </CardContent>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>New organization</CardTitle>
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
          </div>
        </TabsContent>

        {/* Inline domain configuration tabs */}
        <TabsContent value="git" className="pt-4">
          <GitView mode="list" />
        </TabsContent>

        <TabsContent value="notifications" className="pt-4">
          <NotifyView />
        </TabsContent>

        <TabsContent value="team" className="pt-4">
          <TeamView />
        </TabsContent>

        <TabsContent value="audit" className="pt-4">
          <AuditView />
        </TabsContent>

        {/* Engine: Connection info, health, runtime details */}
        <TabsContent value="engine" className="w-full pt-4">
          <Card className="gap-0 py-0">
            <CardHeader className="flex flex-row items-center justify-between border-b py-3.5">
              <div>
                <CardTitle className="flex items-center gap-2">
                  <HugeiconsIcon
                    icon={PlugSocketIcon}
                    className="size-4 text-muted-foreground"
                    strokeWidth={1.75}
                  />
                  Engine runtime
                </CardTitle>
                <CardDescription className="mt-1 font-mono text-xs">
                  {engineStatus?.engineHost || "Configured via server environment"}
                </CardDescription>
              </div>
              <StateBadge
                state={engineStatus?.state === "connected" ? "running" : "pending"}
                label={engineStatus?.state || "checking"}
              />
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 py-4 text-xs">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">PANEL_URL</span>
                <span className="font-mono">{engineStatus?.panelUrlSet ? "set" : "missing"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">API_URL</span>
                <span className="font-mono">{engineStatus?.apiUrlSet ? "set" : "missing"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">API_KEY</span>
                <span className="font-mono">{engineStatus?.apiKeySet ? "set (server-only)" : "missing"}</span>
              </div>
              {engineStatus?.engineVersion && (
                <div className="flex items-center justify-between">
                  <span className="text-muted-foreground">Engine version</span>
                  <span className="font-mono">v{engineStatus.engineVersion}</span>
                </div>
              )}
              {typeof engineStatus?.uptimeSec === "number" && (
                <div className="flex items-center justify-between">
                  <span className="text-muted-foreground">Uptime</span>
                  <span className="font-mono">{engineStatus.uptimeSec}s</span>
                </div>
              )}
            </CardContent>
            {engineStatus?.state !== "connected" && (
              <CardFooter className="justify-end border-t py-3">
                <Button size="sm" variant="outline" asChild>
                  <Link href="/connect">Repair connection</Link>
                </Button>
              </CardFooter>
            )}
          </Card>
        </TabsContent>

        {/* Security: Passkeys, 2FA, OAuth, Sessions, Scans */}
        <TabsContent value="security" className="pt-4">
          <SecurityView initialTab="providers" />
        </TabsContent>

        {/* System: Maintenance + demoted optional License */}
        <TabsContent value="system" className="flex w-full flex-col gap-4 pt-4">
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <SettingsLinkRow href={href("/storage")} icon={HardDriveIcon} title="Storage" meta="Images, volumes, prune" />
            <SettingsLinkRow href={href("/backups")} icon={CloudUploadIcon} title="Backups" meta="S3, local, retention" />
            <SettingsLinkRow href={href("/migration")} icon={PlugSocketIcon} title="Migration" meta="Pinned-TLS live transfer" />
            <SettingsLinkRow href={href("/git")} icon={GitBranchIcon} title="Git providers" meta="Repos and webhooks" />
            <SettingsLinkRow href={href("/notify")} icon={Notification01Icon} title="Email (Resend)" meta="Transactional alerts and workflows" />
            <SettingsLinkRow href={href("/notify")} icon={Notification01Icon} title="Notifications" meta="Webhook, Slack, Discord, Telegram" />
            <SettingsLinkRow href={href("/storage/files")} icon={Building02Icon} title="Files" meta="Owner sandbox browser" />
          </div>

          <Card className="gap-0 py-0">
            <CardHeader className="flex flex-row items-center justify-between gap-3 py-3.5">
              <div>
                <CardTitle className="flex items-center gap-2 text-sm font-medium">
                  <HugeiconsIcon icon={Key01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                  Edition
                </CardTitle>
                <CardDescription className="mt-0.5 text-xs">
                  {isLicensed
                    ? `${license?.edition || "Commercial"} (${license?.licensee || "active"})`
                    : "Community edition (Apache 2.0)"}
                </CardDescription>
              </div>
              <Button
                variant="outline"
                size="sm"
                onClick={() => setLicenseExpanded((v) => !v)}
              >
                {licenseExpanded ? "Hide license" : "Manage license"}
              </Button>
            </CardHeader>

            {licenseExpanded && (
              <>
                <CardContent className="flex flex-col gap-4 border-t py-4">
                  {isLicensed && (
                    <>
                      <div className="grid grid-cols-2 gap-3 rounded-md border p-3 text-xs sm:grid-cols-4">
                        <div className="flex flex-col gap-0.5">
                          <span className="text-muted-foreground">Status</span>
                          <span className="font-mono text-foreground">{license?.verification}</span>
                        </div>
                        <div className="flex flex-col gap-0.5">
                          <span className="text-muted-foreground">Nodes</span>
                          <span className="font-mono tabular-nums text-foreground">
                            {license?.active_nodes ?? 0}
                            {license?.max_nodes ? ` / ${license.max_nodes}` : ""}
                          </span>
                        </div>
                        <div className="flex flex-col gap-0.5">
                          <span className="text-muted-foreground">Seats</span>
                          <span className="font-mono tabular-nums text-foreground">
                            {license?.active_seats ?? 0}
                            {license?.max_seats ? ` / ${license.max_seats}` : ""}
                          </span>
                        </div>
                        <div className="flex flex-col gap-0.5">
                          <span className="text-muted-foreground">Expires</span>
                          <span className="font-mono text-foreground">
                            {license?.expires_at ? license.expires_at.slice(0, 10) : "never"}
                          </span>
                        </div>
                      </div>

                      {features.length > 0 && (
                        <div className="grid grid-cols-1 gap-2 rounded-md border p-3 sm:grid-cols-2">
                          {features.map(([flag, enabled]) => (
                            <div key={flag} className="flex items-center justify-between gap-4 text-xs">
                              <span className="truncate font-mono text-muted-foreground">{flag}</span>
                              <StateBadge state={enabled ? "active" : "idle"} label={enabled ? "enabled" : "off"} />
                            </div>
                          ))}
                        </div>
                      )}
                    </>
                  )}

                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="license-key" className="text-xs">Signed license key</Label>
                    <Textarea
                      id="license-key"
                      placeholder="Paste offline Ed25519 license key"
                      value={key}
                      onChange={(e) => setKey(e.target.value)}
                      className="min-h-20 font-mono text-xs"
                    />
                  </div>
                </CardContent>

                <CardFooter className="justify-between border-t py-3">
                  {isLicensed ? (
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
              </>
            )}
          </Card>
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
