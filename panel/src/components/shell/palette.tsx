"use client";

import {
  Add01Icon,
  Building02Icon,
  Database01Icon,
  Folder01Icon,
  Globe02Icon,
  Layers01Icon,
  Logout01Icon,
  Moon02Icon,
  PlugSocketIcon,
  ServerStack01Icon,
  Settings02Icon,
  Sun03Icon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";

import { NAV_ITEMS } from "@/components/shell/nav";
import {
  CommandDialog,
  CommandEmpty,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  CommandSeparator,
  CommandShortcut,
} from "@/components/ui/command";
import { useNodes } from "@/lib/api/platform";
import type { components } from "@/lib/api/schema";
import { useDomains, useProjects, useServices } from "@/lib/api/workloads";
import { orgHref } from "@/lib/org";

type Org = components["schemas"]["OrgDTO"];

const SETTING_PARAMS = [
  { label: "Profile and branding", path: "/settings/general", keys: "profile avatar org logo branding workspace slug name" },
  { label: "Git providers", path: "/settings/git", keys: "repository webhook deploy key github gitlab" },
  { label: "Notifications and email", path: "/settings/notifications", keys: "resend email alerts slack discord telegram webhook" },
  { label: "Team access", path: "/settings/team", keys: "members invites roles owner admin" },
  { label: "Security overview", path: "/settings/security", keys: "auth passkeys 2fa totp oauth oidc sessions scans firewall" },
  { label: "Audit trail", path: "/settings/audit", keys: "immutable activity log events" },
  { label: "Engine connection", path: "/settings/engine", keys: "engine api_url api_key panel_url status uptime version" },
  { label: "System and license", path: "/settings/system", keys: "maintenance storage backups migration license commercial edition" },
  { label: "OAuth / OIDC", path: "/security/providers", keys: "sso google github oidc client_id secret callback" },
  { label: "Passkeys", path: "/security/passkeys", keys: "webauthn fido2 biometric login" },
  { label: "API keys", path: "/security/keys", keys: "bearer token secret cli" },
  { label: "Active sessions", path: "/security/sessions", keys: "logout revoke browser device" },
  { label: "Firewall policy", path: "/firewall", keys: "shield deadman lockout ip ban ports ssrf" },
  { label: "Backups policy", path: "/backups/policy", keys: "s3 local schedule retention archive restore" },
  { label: "Docker storage", path: "/storage", keys: "images containers volumes networks prune files" },
] as const;

export function GlobalPalette({
  open,
  onOpenChange,
  activeSlug,
  orgs,
  connected,
  hasUser,
  resolvedTheme,
  mounted,
  onSwitchOrg,
  onToggleTheme,
  onLogout,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  activeSlug: string | null;
  orgs: Org[];
  connected: boolean;
  hasUser: boolean;
  resolvedTheme: string | undefined;
  mounted: boolean;
  onSwitchOrg: (org: Org) => void;
  onToggleTheme: () => void;
  onLogout: () => void;
}) {
  const router = useRouter();
  const { data: projects = [] } = useProjects();
  const { data: workloads = [] } = useServices("app");
  const { data: databases = [] } = useServices("database");
  const { data: domains = [] } = useDomains();
  const { data: nodes = [] } = useNodes();

  const go = (path: string) => {
    onOpenChange(false);
    router.push(orgHref(activeSlug, path));
  };

  return (
    <CommandDialog
      open={open}
      onOpenChange={onOpenChange}
      title="Search"
      description="Search routes, resources, settings parameters, and actions."
    >
      <CommandInput placeholder="Search workloads, databases, settings, actions..." />
      <CommandList>
        <CommandEmpty>No matches.</CommandEmpty>

        <CommandGroup heading="Quick actions">
          <CommandItem value="new workload create app deploy" onSelect={() => go("/workloads/new")}>
            <HugeiconsIcon icon={Add01Icon} className="size-4" strokeWidth={1.75} />
            <span>New workload</span>
          </CommandItem>
          <CommandItem value="new database create postgres mysql redis" onSelect={() => go("/databases/new")}>
            <HugeiconsIcon icon={Database01Icon} className="size-4" strokeWidth={1.75} />
            <span>New database</span>
          </CommandItem>
          <CommandItem value="connect git provider webhook" onSelect={() => go("/git/new")}>
            <HugeiconsIcon icon={Add01Icon} className="size-4" strokeWidth={1.75} />
            <span>Connect Git provider</span>
          </CommandItem>
          {!connected && (
            <CommandItem
              value="repair engine connection"
              onSelect={() => {
                onOpenChange(false);
                router.push("/connect");
              }}
            >
              <HugeiconsIcon icon={PlugSocketIcon} className="size-4" strokeWidth={1.75} />
              <span>Repair engine connection</span>
            </CommandItem>
          )}
        </CommandGroup>

        <CommandSeparator />

        <CommandGroup heading="Navigation">
          {NAV_ITEMS.map((item) => (
            <CommandItem key={item.href} value={`nav ${item.label}`} onSelect={() => go(item.href)}>
              <HugeiconsIcon icon={item.icon} className="size-4" strokeWidth={1.75} />
              <span>{item.label}</span>
            </CommandItem>
          ))}
        </CommandGroup>

        {(workloads.length > 0 || databases.length > 0) && (
          <>
            <CommandSeparator />
            <CommandGroup heading="Services">
              {workloads.map((sv) => (
                <CommandItem
                  key={sv.id}
                  value={`workload app ${sv.name} ${sv.code} ${sv.engine}`}
                  onSelect={() => go(`/workloads/${sv.id}`)}
                >
                  <HugeiconsIcon icon={Layers01Icon} className="size-4" strokeWidth={1.75} />
                  <span>{sv.name}</span>
                  <CommandShortcut>{sv.engine}</CommandShortcut>
                </CommandItem>
              ))}
              {databases.map((db) => (
                <CommandItem
                  key={db.id}
                  value={`database db ${db.name} ${db.code} ${db.engine}`}
                  onSelect={() => go(`/databases/${db.id}`)}
                >
                  <HugeiconsIcon icon={Database01Icon} className="size-4" strokeWidth={1.75} />
                  <span>{db.name}</span>
                  <CommandShortcut>{db.engine}</CommandShortcut>
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        )}

        {(projects.length > 0 || domains.length > 0 || nodes.length > 0) && (
          <>
            <CommandSeparator />
            <CommandGroup heading="Infrastructure">
              {projects.map((p) => (
                <CommandItem
                  key={p.id}
                  value={`project ${p.name} ${p.network}`}
                  onSelect={() => go("/projects")}
                >
                  <HugeiconsIcon icon={Folder01Icon} className="size-4" strokeWidth={1.75} />
                  <span>{p.name}</span>
                  <CommandShortcut>project</CommandShortcut>
                </CommandItem>
              ))}
              {domains.map((d) => (
                <CommandItem
                  key={d.id}
                  value={`domain tls ${d.hostname}`}
                  onSelect={() => go("/domains")}
                >
                  <HugeiconsIcon icon={Globe02Icon} className="size-4" strokeWidth={1.75} />
                  <span>{d.hostname}</span>
                  <CommandShortcut>domain</CommandShortcut>
                </CommandItem>
              ))}
              {nodes.map((n) => (
                <CommandItem
                  key={n.id}
                  value={`node server host ${n.name} ${n.hostname}`}
                  onSelect={() => go("/nodes")}
                >
                  <HugeiconsIcon icon={ServerStack01Icon} className="size-4" strokeWidth={1.75} />
                  <span>{n.name}</span>
                  <CommandShortcut>node</CommandShortcut>
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        )}

        <CommandSeparator />

        <CommandGroup heading="Settings parameters">
          {SETTING_PARAMS.map((param) => (
            <CommandItem
              key={param.label}
              value={`setting ${param.label} ${param.keys}`}
              onSelect={() => go(param.path)}
            >
              <HugeiconsIcon icon={Settings02Icon} className="size-4" strokeWidth={1.75} />
              <span>{param.label}</span>
            </CommandItem>
          ))}
        </CommandGroup>

        {orgs.length > 1 && (
          <>
            <CommandSeparator />
            <CommandGroup heading="Organizations">
              {orgs.map((org) => (
                <CommandItem
                  key={org.id}
                  value={`org ${org.name} ${org.slug}`}
                  onSelect={() => {
                    onOpenChange(false);
                    onSwitchOrg(org);
                  }}
                >
                  <HugeiconsIcon icon={Building02Icon} className="size-4" strokeWidth={1.75} />
                  <span>{org.name}</span>
                  <CommandShortcut>{org.slug}</CommandShortcut>
                </CommandItem>
              ))}
            </CommandGroup>
          </>
        )}

        <CommandSeparator />

        <CommandGroup heading="Preferences">
          <CommandItem
            value="toggle theme dark light"
            onSelect={() => {
              onToggleTheme();
              onOpenChange(false);
            }}
          >
            <HugeiconsIcon
              icon={mounted && resolvedTheme === "dark" ? Sun03Icon : Moon02Icon}
              className="size-4"
              strokeWidth={1.75}
            />
            <span>Toggle theme</span>
            <CommandShortcut>
              {mounted && resolvedTheme === "dark" ? "Light" : "Dark"}
            </CommandShortcut>
          </CommandItem>
          <CommandItem value="account profile avatar" onSelect={() => go("/settings/general")}>
            <HugeiconsIcon icon={UserCircleIcon} className="size-4" strokeWidth={1.75} />
            <span>Profile</span>
          </CommandItem>
          {hasUser && (
            <CommandItem
              value="sign out logout"
              onSelect={() => {
                onOpenChange(false);
                onLogout();
              }}
            >
              <HugeiconsIcon icon={Logout01Icon} className="size-4" strokeWidth={1.75} />
              <span>Sign out</span>
            </CommandItem>
          )}
        </CommandGroup>
      </CommandList>
    </CommandDialog>
  );
}
