"use client";

import {
  Alert02Icon,
  ArrowDown01Icon,
  Building02Icon,
  ChevronsDownUpIcon,
  Logout01Icon,
  Menu01Icon,
  Moon02Icon,
  PlugSocketIcon,
  Search01Icon,
  Settings02Icon,
  SidebarLeft01Icon,
  Sun03Icon,
  Tick02Icon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useTheme } from "next-themes";
import {
  useCallback,
  useEffect,
  useMemo,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { toast } from "sonner";

import { BrandMark } from "@/components/shell/brand";
import { OrgProvider } from "@/components/shell/context";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import {
  NAV_HOME,
  NAV_ITEMS,
  NAV_SECTIONS,
  ROUTE_TITLES,
  type NavItem,
} from "@/components/shell/nav";
import { Button } from "@/components/ui/button";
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
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/menu";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  SheetTrigger,
} from "@/components/ui/sheet";
import {
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@/components/ui/tooltip";
import { useEngineStatus, useLogout } from "@/lib/api/endpoints";
import { errorMessage } from "@/lib/api/errors";
import { useOrgs } from "@/lib/api/orgs";
import type { components } from "@/lib/api/schema";
import { BRAND_NAME } from "@/lib/brand";
import { ORG_COOKIE, orgHref, parseOrgSlug, stripOrgPrefix } from "@/lib/org";
import type { EngineStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

type Principal = components["schemas"]["PrincipalDTO"];
type OrgDTO = components["schemas"]["OrgDTO"];

interface AppShellProps {
  children: ReactNode;
  panelVersion: string;
  initialStatus: EngineStatus;
  user: Principal | null;
  orgs: OrgDTO[];
  activeOrg: OrgDTO | null;
}

const STANDALONE_PATHS = new Set(["/login", "/setup", "/connect", "/callback"]);
const SIDEBAR_KEY = "lightr_sidebar_collapsed";
const emptySubscribe = () => () => {};
const sidebarListeners = new Set<() => void>();

function subscribeSidebar(cb: () => void) {
  sidebarListeners.add(cb);
  const onStorage = (e: StorageEvent) => {
    if (e.key === SIDEBAR_KEY) cb();
  };
  window.addEventListener("storage", onStorage);
  return () => {
    sidebarListeners.delete(cb);
    window.removeEventListener("storage", onStorage);
  };
}

function getSidebarCollapsed(): boolean {
  try {
    return window.localStorage.getItem(SIDEBAR_KEY) === "1";
  } catch {
    return false;
  }
}

function setSidebarCollapsed(next: boolean) {
  try {
    window.localStorage.setItem(SIDEBAR_KEY, next ? "1" : "0");
  } catch {
    // Ignore storage access errors.
  }
  sidebarListeners.forEach((cb) => cb());
}

function useMounted() {
  return useSyncExternalStore(
    emptySubscribe,
    () => true,
    () => false,
  );
}

function isRouteActive(logicalPath: string, href: string): boolean {
  if (href === "/overview") {
    return logicalPath === "/" || logicalPath === "/overview";
  }
  return logicalPath === href || logicalPath.startsWith(`${href}/`);
}

function persistOrgCookie(slug: string) {
  const secure =
    typeof window !== "undefined" && window.location.protocol === "https:"
      ? "; Secure"
      : "";
  document.cookie = `${ORG_COOKIE}=${encodeURIComponent(slug)}; path=/; max-age=31536000; SameSite=Lax${secure}`;
}

function NavRow({
  item,
  href,
  active,
  collapsed,
  onNavigate,
}: {
  item: NavItem;
  href: string;
  active: boolean;
  collapsed: boolean;
  onNavigate?: () => void;
}) {
  const linkEl = (
    <Link
      href={href}
      prefetch={item.href === "/overview"}
      onClick={onNavigate}
      aria-current={active ? "page" : undefined}
      className={cn(
        "flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg transition-[color,background-color] duration-150 ease-[var(--ease-out-ui)]",
        active
          ? "bg-sidebar-accent font-medium text-sidebar-accent-foreground shadow-[inset_0_0_0_1px_var(--sidebar-border)]"
          : "text-sidebar-foreground/75 hover:bg-sidebar-accent/65 hover:text-sidebar-foreground",
      )}
    >
      <span className="flex size-9 shrink-0 items-center justify-center">
        <HugeiconsIcon
          icon={item.icon}
          className={cn(
            "size-[17px] shrink-0 transition-colors duration-150",
            active ? "text-sidebar-accent-foreground" : "text-muted-foreground",
          )}
          strokeWidth={1.85}
        />
      </span>
      <span
        className={cn(
          "min-w-0 truncate whitespace-nowrap pr-2.5 text-[13.5px] font-medium leading-none transition-opacity duration-150",
          collapsed ? "w-0 opacity-0 pointer-events-none pr-0" : "flex-1 opacity-100",
        )}
      >
        {item.label}
      </span>
    </Link>
  );

  if (collapsed) {
    return (
      <Tooltip>
        <TooltipTrigger asChild>{linkEl}</TooltipTrigger>
        <TooltipContent side="right">{item.label}</TooltipContent>
      </Tooltip>
    );
  }

  return linkEl;
}

function SidebarNav({
  collapsed,
  logicalPath,
  orgSlug,
  onNavigate,
}: {
  collapsed: boolean;
  logicalPath: string;
  orgSlug: string | null;
  onNavigate?: () => void;
}) {
  return (
    <nav className="flex flex-col gap-3 px-1.5 py-2.5" aria-label="Primary">
      <div>
        <NavRow
          item={NAV_HOME}
          href={orgHref(orgSlug, NAV_HOME.href)}
          active={isRouteActive(logicalPath, NAV_HOME.href)}
          collapsed={collapsed}
          onNavigate={onNavigate}
        />
      </div>

      {NAV_SECTIONS.map((section) => (
        <div key={section.title} className="flex flex-col gap-1">
          <div className="relative flex h-5 shrink-0 items-center overflow-hidden">
            <span
              className={cn(
                "truncate px-2.5 text-[10.5px] font-semibold uppercase tracking-[0.06em] text-muted-foreground transition-opacity duration-150",
                collapsed ? "w-0 opacity-0 pointer-events-none px-0" : "opacity-100",
              )}
            >
              {section.title}
            </span>
            <div
              className={cn(
                "pointer-events-none absolute inset-0 flex items-center justify-center transition-opacity duration-150",
                collapsed ? "opacity-100" : "opacity-0",
              )}
              aria-hidden="true"
            >
              <div className="w-5 border-t border-sidebar-border" />
            </div>
          </div>

          <div className="flex flex-col gap-0.5">
            {section.items.map((item) => (
              <NavRow
                key={item.href}
                item={item}
                href={orgHref(orgSlug, item.href)}
                active={isRouteActive(logicalPath, item.href)}
                collapsed={collapsed}
                onNavigate={onNavigate}
              />
            ))}
          </div>
        </div>
      ))}
    </nav>
  );
}

function SidebarFooter({
  collapsed,
  status,
  panelVersion,
  onNavigate,
}: {
  collapsed: boolean;
  status: EngineStatus;
  panelVersion: string;
  onNavigate?: () => void;
}) {
  const statusLabel = getStatusLabel(status.state);
  const hostLabel = status.engineHost ?? "No engine";
  const versionLine = status.engineVersion
    ? `v${panelVersion} · eng ${status.engineVersion}`
    : `v${panelVersion}`;
  const needsAttention = status.state !== "connected";

  const alertEl = needsAttention ? (
    <div className="shrink-0 px-1.5 pb-2">
      {collapsed ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <Link
              href="/connect"
              onClick={onNavigate}
              aria-label={statusLabel}
              className={cn(
                "mx-auto flex size-9 items-center justify-center rounded-lg border transition-colors",
                status.state === "unreachable"
                  ? "border-status-unreachable/30 bg-status-unreachable/10 text-status-unreachable hover:bg-status-unreachable/15"
                  : "border-status-unconfigured/30 bg-status-unconfigured/10 text-status-unconfigured hover:bg-status-unconfigured/15",
              )}
            >
              <HugeiconsIcon icon={Alert02Icon} className="size-4" strokeWidth={1.85} />
            </Link>
          </TooltipTrigger>
          <TooltipContent side="right">
            {statusLabel} — open engine connection
          </TooltipContent>
        </Tooltip>
      ) : (
        <Link
          href="/connect"
          onClick={onNavigate}
          className={cn(
            "flex items-center gap-2.5 rounded-lg border p-2 transition-colors",
            status.state === "unreachable"
              ? "border-status-unreachable/25 bg-status-unreachable/8 hover:bg-status-unreachable/12"
              : "border-status-unconfigured/25 bg-status-unconfigured/8 hover:bg-status-unconfigured/12",
          )}
        >
          <span
            className={cn(
              "flex size-7 shrink-0 items-center justify-center rounded-md",
              status.state === "unreachable"
                ? "bg-status-unreachable/15 text-status-unreachable"
                : "bg-status-unconfigured/15 text-status-unconfigured",
            )}
          >
            <HugeiconsIcon icon={Alert02Icon} className="size-3.5" strokeWidth={1.85} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[12px] font-semibold leading-tight text-foreground">
              Engine {statusLabel.toLowerCase()}
            </span>
            <span className="mt-0.5 block truncate font-mono text-[10.5px] leading-tight text-muted-foreground">
              Check connection
            </span>
          </span>
        </Link>
      )}
    </div>
  ) : null;

  const footerLink = (
    <Link
      href="/connect"
      onClick={onNavigate}
      aria-label={`Engine status: ${statusLabel}`}
      className="flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg transition-colors duration-150 hover:bg-sidebar-accent/70"
    >
      <span className="flex size-9 shrink-0 items-center justify-center">
        <StatusDot state={status.state} />
      </span>
      <span
        className={cn(
          "flex min-w-0 flex-col overflow-hidden transition-opacity duration-150",
          collapsed ? "w-0 opacity-0 pointer-events-none" : "flex-1 opacity-100 pr-1",
        )}
      >
        <span className="truncate font-mono text-[11.5px] font-medium leading-tight text-sidebar-foreground">
          {hostLabel}
        </span>
        <span className="mt-0.5 truncate whitespace-nowrap font-mono text-[10px] leading-tight text-muted-foreground">
          {versionLine}
        </span>
      </span>
      <span
        className={cn(
          "flex shrink-0 items-center justify-center text-muted-foreground transition-opacity duration-150",
          collapsed ? "w-0 opacity-0 pointer-events-none" : "pr-1.5 opacity-100",
        )}
        aria-hidden="true"
      >
        <HugeiconsIcon icon={ChevronsDownUpIcon} className="size-3.5" strokeWidth={1.75} />
      </span>
    </Link>
  );

  return (
    <div className="shrink-0">
      {alertEl}
      <div className="flex h-14 items-center border-t border-sidebar-border px-1.5">
        {collapsed ? (
          <Tooltip>
            <TooltipTrigger asChild>{footerLink}</TooltipTrigger>
            <TooltipContent side="right">
              {statusLabel}
              {status.engineHost ? ` · ${status.engineHost}` : ""}
              {` · v${panelVersion}`}
            </TooltipContent>
          </Tooltip>
        ) : (
          footerLink
        )}
      </div>
    </div>
  );
}

export function AppShell({
  children,
  panelVersion,
  initialStatus,
  user,
  orgs: initialOrgs,
  activeOrg: initialActiveOrg,
}: AppShellProps) {
  const pathname = usePathname();
  const router = useRouter();
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();
  const logout = useLogout();

  const isMac = useSyncExternalStore(
    emptySubscribe,
    () => /Mac|iPhone|iPad/i.test(navigator.platform),
    () => true,
  );
  const collapsed = useSyncExternalStore(
    subscribeSidebar,
    getSidebarCollapsed,
    () => false,
  );
  const [mobileOpen, setMobileOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);

  const isStandalone = STANDALONE_PATHS.has(pathname);

  const { data: status = initialStatus } = useEngineStatus(initialStatus);
  const { data: orgs = initialOrgs } = useOrgs(initialOrgs);

  const urlSlug = parseOrgSlug(pathname);
  const logicalPath = stripOrgPrefix(pathname);

  const activeOrg = useMemo(() => {
    if (urlSlug) {
      return (
        orgs.find((o) => o.slug === urlSlug || o.id === urlSlug) ??
        initialActiveOrg ??
        orgs[0] ??
        null
      );
    }
    return initialActiveOrg ?? orgs[0] ?? null;
  }, [urlSlug, orgs, initialActiveOrg]);

  const activeSlug = activeOrg?.slug ?? urlSlug ?? null;

  useEffect(() => {
    if (activeOrg?.slug) {
      persistOrgCookie(activeOrg.slug);
    }
  }, [activeOrg?.slug]);

  const toggleCollapsed = useCallback(() => {
    setSidebarCollapsed(!getSidebarCollapsed());
  }, []);

  const toggleTheme = useCallback(() => {
    setTheme(resolvedTheme === "dark" ? "light" : "dark");
  }, [resolvedTheme, setTheme]);

  const switchOrg = useCallback(
    (target: OrgDTO) => {
      persistOrgCookie(target.slug);
      router.push(orgHref(target.slug, logicalPath));
    },
    [logicalPath, router],
  );

  useEffect(() => {
    if (isStandalone) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setCmdOpen((open) => !open);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [isStandalone]);

  if (isStandalone) {
    return (
      <OrgProvider orgs={orgs} activeOrg={activeOrg}>
        {children}
      </OrgProvider>
    );
  }

  const handleLogout = async () => {
    try {
      await logout.mutateAsync();
      toast.success("Signed out.");
      router.replace("/login");
      router.refresh();
    } catch (err) {
      toast.error(errorMessage(err, "Failed to sign out."));
    }
  };

  const statusLabel = getStatusLabel(status.state);
  const statusTooltip =
    status.reason ??
    (status.state === "connected"
      ? `Connected to ${status.engineHost ?? "engine"}`
      : status.state === "unconfigured"
        ? "Engine env variables are not configured."
        : "Engine endpoint could not be reached.");

  const segments = logicalPath.split("/").filter(Boolean);
  const sectionKey = segments[0] ?? "overview";
  const sectionHref = orgHref(activeSlug, `/${sectionKey}`);
  const sectionTitle = ROUTE_TITLES[`/${sectionKey}`] ?? sectionKey;
  const subSegment = segments[1] ?? null;
  const subLabel = subSegment
    ? subSegment.length === 16 && /^[a-f0-9]+$/.test(subSegment)
      ? subSegment.slice(0, 8)
      : subSegment.replace(/-/g, " ")
    : null;

  return (
    <OrgProvider orgs={orgs} activeOrg={activeOrg}>
      <div className="flex h-screen w-full overflow-hidden bg-background text-foreground">
        {/* Desktop collapsible sidebar */}
        <aside
          className={cn(
            "hidden h-full shrink-0 flex-col overflow-hidden border-r border-sidebar-border bg-sidebar transition-[width] duration-200 ease-[var(--ease-out-ui)] md:flex",
            collapsed ? "w-12" : "w-60",
          )}
        >
          <div className="flex h-14 shrink-0 items-center overflow-hidden border-b border-sidebar-border px-1.5">
            <Link
              href={orgHref(activeSlug, "/overview")}
              className="flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg transition-opacity hover:opacity-80"
              aria-label={BRAND_NAME}
            >
              {collapsed ? (
                <span className="flex size-9 shrink-0 items-center justify-center">
                  <BrandMark collapsed />
                </span>
              ) : (
                <span className="flex items-center px-2">
                  <BrandMark />
                </span>
              )}
            </Link>
          </div>

          <div className="flex-1 overflow-x-hidden overflow-y-auto overscroll-contain">
            <SidebarNav
              collapsed={collapsed}
              logicalPath={logicalPath}
              orgSlug={activeSlug}
            />
          </div>

          <SidebarFooter
            collapsed={collapsed}
            status={status}
            panelVersion={panelVersion}
          />
        </aside>

        {/* Main area */}
        <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
          <header className="z-10 flex h-14 shrink-0 items-center justify-between gap-3 border-b bg-background/85 px-3 backdrop-blur-md sm:px-5">
            <div className="flex min-w-0 items-center gap-2 sm:gap-2.5">
              {/* Mobile drawer trigger */}
              <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
                <SheetTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="md:hidden"
                    aria-label="Open navigation"
                  >
                    <HugeiconsIcon
                      icon={Menu01Icon}
                      className="size-4"
                      strokeWidth={1.85}
                    />
                  </Button>
                </SheetTrigger>
                <SheetContent side="left" className="w-60 gap-0 bg-sidebar p-0">
                  <SheetHeader className="flex h-14 shrink-0 flex-row items-center justify-between border-b border-sidebar-border py-0 pr-12 pl-3.5">
                    <SheetTitle className="sr-only">{BRAND_NAME}</SheetTitle>
                    <SheetDescription className="sr-only">
                      Primary navigation
                    </SheetDescription>
                    <BrandMark />
                  </SheetHeader>
                  <div className="flex-1 overflow-x-hidden overflow-y-auto overscroll-contain">
                    <SidebarNav
                      collapsed={false}
                      logicalPath={logicalPath}
                      orgSlug={activeSlug}
                      onNavigate={() => setMobileOpen(false)}
                    />
                  </div>
                  <SidebarFooter
                    collapsed={false}
                    status={status}
                    panelVersion={panelVersion}
                    onNavigate={() => setMobileOpen(false)}
                  />
                </SheetContent>
              </Sheet>

              {/* Desktop collapse toggle */}
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="hidden md:inline-flex"
                    onClick={toggleCollapsed}
                    aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
                  >
                    <HugeiconsIcon
                      icon={SidebarLeft01Icon}
                      className="size-4"
                      strokeWidth={1.85}
                    />
                  </Button>
                </TooltipTrigger>
                <TooltipContent side="bottom">
                  {collapsed ? "Expand sidebar" : "Collapse sidebar"}
                </TooltipContent>
              </Tooltip>

              {/* Org switcher + breadcrumb */}
              <nav
                aria-label="Breadcrumb"
                className="flex min-w-0 items-center gap-1 overflow-hidden whitespace-nowrap text-[13px] font-medium"
              >
                {activeOrg ? (
                  <DropdownMenu>
                    <DropdownMenuTrigger asChild>
                      <button
                        type="button"
                        className="inline-flex h-7 max-w-[160px] items-center gap-1.5 rounded-md px-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/25"
                      >
                        <HugeiconsIcon
                          icon={Building02Icon}
                          className="size-3.5 shrink-0"
                          strokeWidth={1.75}
                        />
                        <span className="truncate">{activeOrg.name}</span>
                        <HugeiconsIcon
                          icon={ArrowDown01Icon}
                          className="size-3 shrink-0 opacity-60"
                          strokeWidth={1.75}
                        />
                      </button>
                    </DropdownMenuTrigger>
                    <DropdownMenuContent align="start" className="w-56">
                      <DropdownMenuLabel className="text-[11px] font-medium text-muted-foreground">
                        Organizations
                      </DropdownMenuLabel>
                      <DropdownMenuSeparator />
                      <DropdownMenuGroup>
                        {orgs.map((org) => (
                          <DropdownMenuItem
                            key={org.id}
                            onSelect={() => switchOrg(org)}
                            className="flex items-center justify-between gap-2"
                          >
                            <span className="flex min-w-0 flex-col">
                              <span className="truncate text-xs font-medium">
                                {org.name}
                              </span>
                              <span className="truncate font-mono text-[10px] text-muted-foreground">
                                {org.slug}
                              </span>
                            </span>
                            {org.id === activeOrg.id && (
                              <HugeiconsIcon
                                icon={Tick02Icon}
                                className="size-3.5 shrink-0"
                                strokeWidth={2}
                              />
                            )}
                          </DropdownMenuItem>
                        ))}
                      </DropdownMenuGroup>
                      <DropdownMenuSeparator />
                      <DropdownMenuItem asChild>
                        <Link href={orgHref(activeSlug, "/settings/org")}>
                          <HugeiconsIcon
                            icon={Settings02Icon}
                            className="size-3.5"
                            strokeWidth={1.75}
                          />
                          Manage orgs
                        </Link>
                      </DropdownMenuItem>
                    </DropdownMenuContent>
                  </DropdownMenu>
                ) : (
                  <Link
                    href="/overview"
                    className="hidden shrink-0 px-1 text-muted-foreground transition-colors hover:text-foreground sm:inline"
                  >
                    {BRAND_NAME}
                  </Link>
                )}

                <span className="shrink-0 text-muted-foreground/45" aria-hidden="true">
                  /
                </span>

                {subLabel ? (
                  <>
                    <Link
                      href={sectionHref}
                      className="hidden shrink-0 text-muted-foreground transition-colors hover:text-foreground sm:inline"
                    >
                      {sectionTitle}
                    </Link>
                    <span
                      className="hidden shrink-0 text-muted-foreground/45 sm:inline"
                      aria-hidden="true"
                    >
                      /
                    </span>
                    <span className="truncate font-mono text-[12px] font-semibold text-foreground">
                      {subLabel}
                    </span>
                  </>
                ) : (
                  <span className="truncate font-semibold text-foreground">
                    {sectionTitle}
                  </span>
                )}
              </nav>
            </div>

            <div className="flex shrink-0 items-center gap-1.5 sm:gap-2">
              {/* Live engine status indicator */}
              <Tooltip>
                <TooltipTrigger asChild>
                  <Link
                    href="/connect"
                    className="hidden h-7 min-w-0 items-center gap-2 rounded-md border border-border/80 bg-card px-2.5 text-xs transition-colors hover:bg-accent lg:inline-flex"
                  >
                    <StatusDot state={status.state} />
                    <span className="shrink-0 font-mono text-[11px] font-medium text-foreground">
                      {statusLabel.toLowerCase()}
                    </span>
                  </Link>
                </TooltipTrigger>
                <TooltipContent side="bottom">{statusTooltip}</TooltipContent>
              </Tooltip>

              {/* Command palette trigger */}
              <Button
                variant="outline"
                size="sm"
                onClick={() => setCmdOpen(true)}
                aria-label="Open command palette"
                className="size-8 px-0 text-muted-foreground sm:h-7 sm:w-auto sm:px-2.5"
              >
                <HugeiconsIcon
                  icon={Search01Icon}
                  data-icon="inline-start"
                  className="size-3.5"
                  strokeWidth={1.75}
                />
                <span className="hidden text-xs sm:inline">Search</span>
                <span className="hidden items-center gap-0.5 pl-0.5 sm:inline-flex">
                  <kbd className="inline-flex h-4 items-center rounded border bg-muted px-1 font-mono text-[10px] font-medium text-muted-foreground">
                    {mounted && !isMac ? "Ctrl" : "⌘"}
                  </kbd>
                  <kbd className="inline-flex h-4 items-center rounded border bg-muted px-1 font-mono text-[10px] font-medium text-muted-foreground">
                    K
                  </kbd>
                </span>
              </Button>

              {/* Theme toggle */}
              <Tooltip>
                <TooltipTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    onClick={toggleTheme}
                    aria-label={
                      mounted
                        ? resolvedTheme === "dark"
                          ? "Switch to light mode"
                          : "Switch to dark mode"
                        : "Toggle theme"
                    }
                  >
                    <HugeiconsIcon
                      icon={Moon02Icon}
                      className="size-4 dark:hidden"
                      strokeWidth={1.85}
                    />
                    <HugeiconsIcon
                      icon={Sun03Icon}
                      className="hidden size-4 dark:block"
                      strokeWidth={1.85}
                    />
                  </Button>
                </TooltipTrigger>
                <TooltipContent side="bottom">
                  {mounted && resolvedTheme === "dark" ? "Light mode" : "Dark mode"}
                </TooltipContent>
              </Tooltip>

              {/* Account menu */}
              {user && (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Account menu"
                    >
                      <HugeiconsIcon
                        icon={UserCircleIcon}
                        className="size-4"
                        strokeWidth={1.85}
                      />
                    </Button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" className="w-56">
                    <DropdownMenuLabel className="flex flex-col gap-0.5 font-normal">
                      <div className="flex items-center justify-between gap-2">
                        <span className="truncate text-xs font-medium text-foreground">
                          {user.name || user.username || user.role}
                        </span>
                        {user.role && (
                          <span className="shrink-0 font-mono text-[10px] text-muted-foreground">
                            {user.role}
                          </span>
                        )}
                      </div>
                      {user.email && (
                        <span className="truncate text-[11px] text-muted-foreground">
                          {user.email}
                        </span>
                      )}
                    </DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    <DropdownMenuGroup>
                      <DropdownMenuItem asChild>
                        <Link href={orgHref(activeSlug, "/settings")}>
                          <HugeiconsIcon
                            icon={Settings02Icon}
                            className="size-4"
                            strokeWidth={1.75}
                          />
                          Settings
                        </Link>
                      </DropdownMenuItem>
                      <DropdownMenuItem asChild>
                        <Link href="/connect">
                          <HugeiconsIcon
                            icon={PlugSocketIcon}
                            className="size-4"
                            strokeWidth={1.75}
                          />
                          Engine connection
                        </Link>
                      </DropdownMenuItem>
                      <DropdownMenuItem
                        variant="destructive"
                        onSelect={() => {
                          void handleLogout();
                        }}
                      >
                        <HugeiconsIcon
                          icon={Logout01Icon}
                          className="size-4"
                          strokeWidth={1.75}
                        />
                        Sign out
                      </DropdownMenuItem>
                    </DropdownMenuGroup>
                  </DropdownMenuContent>
                </DropdownMenu>
              )}
            </div>
          </header>

          <main className="flex-1 overflow-y-auto overscroll-contain p-5 sm:p-6">
            {children}
          </main>
        </div>

        {/* Command palette */}
        <CommandDialog
          open={cmdOpen}
          onOpenChange={setCmdOpen}
          title="Command Palette"
          description="Jump to a section or switch organization."
        >
          <CommandInput placeholder="Type a command or section..." />
          <CommandList>
            <CommandEmpty>No matching commands.</CommandEmpty>
            <CommandGroup heading="Navigation">
              {NAV_ITEMS.map((item) => (
                <CommandItem
                  key={item.href}
                  value={item.label}
                  onSelect={() => {
                    setCmdOpen(false);
                    router.push(orgHref(activeSlug, item.href));
                  }}
                >
                  <HugeiconsIcon
                    icon={item.icon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                  <span>{item.label}</span>
                </CommandItem>
              ))}
              <CommandItem
                value="Engine connection"
                onSelect={() => {
                  setCmdOpen(false);
                  router.push("/connect");
                }}
              >
                <HugeiconsIcon
                  icon={PlugSocketIcon}
                  className="size-4"
                  strokeWidth={1.75}
                />
                <span>Engine connection</span>
              </CommandItem>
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
                        setCmdOpen(false);
                        switchOrg(org);
                      }}
                    >
                      <HugeiconsIcon
                        icon={Building02Icon}
                        className="size-4"
                        strokeWidth={1.75}
                      />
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
                value="Toggle theme"
                onSelect={() => {
                  toggleTheme();
                  setCmdOpen(false);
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
              {user && (
                <CommandItem
                  value="Sign out"
                  onSelect={() => {
                    setCmdOpen(false);
                    void handleLogout();
                  }}
                >
                  <HugeiconsIcon
                    icon={Logout01Icon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                  <span>Sign out</span>
                </CommandItem>
              )}
            </CommandGroup>
          </CommandList>
        </CommandDialog>
      </div>
    </OrgProvider>
  );
}
