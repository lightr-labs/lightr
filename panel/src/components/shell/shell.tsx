"use client";

import {
  Alert02Icon,
  ArrowDown01Icon,
  Logout01Icon,
  Menu01Icon,
  Moon02Icon,
  PlugSocketIcon,
  Search01Icon,
  Settings02Icon,
  SidebarLeft01Icon,
  Sun03Icon,
  Tick02Icon,
  UnfoldMoreIcon,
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

import { MediaAvatar } from "@/components/shared/avatar";
import { BrandMark } from "@/components/shell/brand";
import { OrgProvider } from "@/components/shell/context";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import {
  NAV_HOME,
  NAV_SECTIONS,
  ROUTE_TITLES,
  type NavItem,
} from "@/components/shell/nav";
import { GlobalPalette } from "@/components/shell/palette";
import { Button } from "@/components/ui/button";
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
  if (href === "/blueprints") {
    return (
      logicalPath === "/blueprints" ||
      logicalPath.startsWith("/blueprints/") ||
      logicalPath === "/templates" ||
      logicalPath.startsWith("/templates/")
    );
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
  onHover,
}: {
  item: NavItem;
  href: string;
  active: boolean;
  collapsed: boolean;
  onNavigate?: () => void;
  onHover?: () => void;
}) {
  const linkEl = (
    <Link
      href={href}
      prefetch={item.href === "/overview"}
      onMouseEnter={onHover}
      onClick={onNavigate}
      aria-current={active ? "page" : undefined}
      title={collapsed ? item.label : undefined}
      className={cn(
        "flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg text-left transition-colors duration-150 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/25",
        active
          ? "bg-neutral-100 text-black dark:bg-neutral-800 dark:text-white"
          : "text-neutral-700 hover:bg-neutral-100/70 hover:text-black active:bg-neutral-100 active:text-black dark:text-neutral-300 dark:hover:bg-neutral-800/70 dark:hover:text-white dark:active:bg-neutral-800 dark:active:text-white",
      )}
    >
      <span className="flex size-9 shrink-0 items-center justify-center">
        <HugeiconsIcon
          icon={item.icon}
          size={18}
          strokeWidth={2}
          className="size-[18px] shrink-0 transition-colors duration-150"
        />
      </span>
      <span
        className={cn(
          "overflow-hidden whitespace-nowrap text-[14.5px] font-medium leading-normal transition-all duration-200 ease-in-out",
          collapsed
            ? "pointer-events-none m-0 w-0 max-w-0 flex-none p-0 opacity-0"
            : "max-w-[155px] flex-1 pl-1 opacity-100",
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

function SidebarSectionHeader({
  label,
  collapsed,
}: {
  label: string;
  collapsed: boolean;
}) {
  return (
    <div className="relative my-1 flex h-5 shrink-0 items-center overflow-hidden">
      <span
        className={cn(
          "truncate px-2 text-[11px] font-semibold uppercase tracking-wider text-neutral-600 transition-all duration-200 ease-in-out dark:text-neutral-400",
          collapsed
            ? "pointer-events-none m-0 w-0 max-w-0 flex-none p-0 opacity-0"
            : "max-w-[160px] opacity-100",
        )}
      >
        {label}
      </span>
      <div
        aria-hidden="true"
        className={cn(
          "absolute inset-0 flex items-center justify-center transition-opacity duration-200 ease-in-out",
          collapsed ? "opacity-100" : "pointer-events-none opacity-0",
        )}
      >
        <div className="w-5 border-t border-neutral-200/80 dark:border-neutral-800" />
      </div>
    </div>
  );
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
  const router = useRouter();
  const homeTarget = orgHref(orgSlug, NAV_HOME.href);

  return (
    <div className="space-y-3 px-1.5 py-2">
      <div>
        <NavRow
          item={NAV_HOME}
          href={homeTarget}
          active={isRouteActive(logicalPath, NAV_HOME.href)}
          collapsed={collapsed}
          onNavigate={onNavigate}
          onHover={() => router.prefetch(homeTarget)}
        />
      </div>

      {NAV_SECTIONS.map((section) => {
        const items = section.items.filter((i) => i.href !== NAV_HOME.href);
        if (items.length === 0) return null;
        return (
          <div key={section.title} className="space-y-1">
            <SidebarSectionHeader label={section.title} collapsed={collapsed} />
            <nav className="space-y-1" aria-label={section.title}>
              {items.map((item) => {
                const target = orgHref(orgSlug, item.href);
                return (
                  <NavRow
                    key={item.href}
                    item={item}
                    href={target}
                    active={isRouteActive(logicalPath, item.href)}
                    collapsed={collapsed}
                    onNavigate={onNavigate}
                    onHover={() => router.prefetch(target)}
                  />
                );
              })}
            </nav>
          </div>
        );
      })}
    </div>
  );
}

function SidebarFooter({
  collapsed,
  status,
  user,
  orgSlug,
  onLogout,
  onNavigate,
}: {
  collapsed: boolean;
  status: EngineStatus;
  user: Principal | null;
  orgSlug: string | null;
  onLogout: () => void;
  onNavigate?: () => void;
}) {
  const statusLabel = getStatusLabel(status.state);
  const needsAttention = status.state !== "connected";
  const displayName = user?.name || user?.username || user?.role || "Account";
  const handle = user?.email || user?.username || user?.role || "";
  const avatarUrl = (user as (Principal & { avatar_url?: string }) | null)?.avatar_url;

  const alertEl = needsAttention ? (
    <div className="shrink-0 px-1.5 pb-2">
      {collapsed ? (
        <Tooltip>
          <TooltipTrigger asChild>
            <Link
              href="/connect"
              onClick={onNavigate}
              aria-label={statusLabel}
              className="mx-auto flex size-9 items-center justify-center rounded-lg border border-amber-500/30 bg-amber-500/10 text-amber-600 transition-colors hover:bg-amber-500/20 dark:border-amber-400/30 dark:bg-amber-400/10 dark:text-amber-400 dark:hover:bg-amber-400/20"
            >
              <HugeiconsIcon icon={Alert02Icon} size={15} className="size-3.5" strokeWidth={2} />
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
          className="flex w-full items-center gap-2.5 rounded-xl border border-amber-500/25 bg-amber-500/10 p-2.5 transition-colors hover:bg-amber-500/15 dark:border-amber-400/25 dark:bg-amber-400/10 dark:hover:bg-amber-400/15"
        >
          <span className="flex size-7 shrink-0 items-center justify-center rounded-lg bg-amber-500/20 text-amber-700 dark:bg-amber-400/20 dark:text-amber-300">
            <HugeiconsIcon icon={Alert02Icon} size={15} className="size-3.5" strokeWidth={2} />
          </span>
          <span className="min-w-0 flex-1">
            <span className="block truncate text-[13px] font-semibold leading-tight text-neutral-800 dark:text-neutral-200">
              Engine {statusLabel.toLowerCase()}
            </span>
            <span className="mt-0.5 block truncate text-xs leading-tight text-neutral-500 dark:text-neutral-400">
              Check connection
            </span>
          </span>
        </Link>
      )}
    </div>
  ) : null;

  if (!user) {
    return alertEl ? <div className="shrink-0">{alertEl}</div> : null;
  }

  const profileTrigger = (
    <button
      type="button"
      aria-label="Account menu"
      title={collapsed ? displayName : undefined}
      className="flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg text-left text-black transition-colors duration-150 hover:bg-neutral-100 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/25 data-[state=open]:bg-neutral-100 dark:text-white dark:hover:bg-neutral-800 dark:data-[state=open]:bg-neutral-800"
    >
      <span className="flex size-9 shrink-0 items-center justify-center">
        <MediaAvatar
          src={avatarUrl}
          alt={displayName}
          fallback={displayName}
          size="sm"
        />
      </span>
      <span
        className={cn(
          "min-w-0 overflow-hidden whitespace-nowrap transition-all duration-200 ease-in-out",
          collapsed
            ? "pointer-events-none m-0 w-0 max-w-0 flex-none p-0 opacity-0"
            : "max-w-[150px] flex-1 pl-1 opacity-100",
        )}
      >
        <span className="block truncate text-[13px] font-semibold leading-tight text-neutral-800 dark:text-neutral-200">
          {displayName}
        </span>
        {handle && (
          <span className="mt-0.5 block truncate text-xs leading-tight text-neutral-600 dark:text-neutral-400">
            {handle}
          </span>
        )}
      </span>
      <span
        className={cn(
          "flex shrink-0 items-center overflow-hidden transition-all duration-200 ease-in-out",
          collapsed
            ? "pointer-events-none m-0 w-0 max-w-0 flex-none p-0 opacity-0"
            : "mr-1 ml-auto size-4 max-w-4 opacity-100",
        )}
      >
        <HugeiconsIcon
          icon={UnfoldMoreIcon}
          size={14}
          strokeWidth={2}
          className="size-3.5 shrink-0 text-neutral-400"
        />
      </span>
    </button>
  );

  return (
    <div className="shrink-0">
      {alertEl}
      <div className="flex h-14 shrink-0 items-center border-t border-neutral-100 px-1.5 dark:border-neutral-800">
        <DropdownMenu>
          {collapsed ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <DropdownMenuTrigger asChild>{profileTrigger}</DropdownMenuTrigger>
              </TooltipTrigger>
              <TooltipContent side="right">{displayName}</TooltipContent>
            </Tooltip>
          ) : (
            <DropdownMenuTrigger asChild>{profileTrigger}</DropdownMenuTrigger>
          )}
          <DropdownMenuContent
            side={collapsed ? "right" : "top"}
            align="start"
            sideOffset={8}
            collisionPadding={8}
            className="w-56 rounded-xl shadow-xl"
          >
            <DropdownMenuLabel className="flex flex-col gap-0.5 font-normal">
              <div className="flex items-center justify-between gap-2">
                <span className="truncate text-xs font-medium text-foreground">
                  {displayName}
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
              <DropdownMenuItem asChild onClick={onNavigate}>
                <Link href={orgHref(orgSlug, "/settings/general")}>
                  <HugeiconsIcon
                    icon={Settings02Icon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                  Profile and settings
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem asChild onClick={onNavigate}>
                <Link
                  href={
                    status.state === "connected"
                      ? orgHref(orgSlug, "/settings/engine")
                      : "/connect"
                  }
                >
                  <HugeiconsIcon
                    icon={PlugSocketIcon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                  Engine settings
                </Link>
              </DropdownMenuItem>
              <DropdownMenuItem
                variant="destructive"
                onSelect={() => {
                  onNavigate?.();
                  onLogout();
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
  const [prevPathname, setPrevPathname] = useState(pathname);
  const [cmdOpen, setCmdOpen] = useState(false);

  if (pathname !== prevPathname) {
    setPrevPathname(pathname);
    setMobileOpen(false);
  }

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
            "box-content hidden h-full shrink-0 flex-col overflow-hidden border-r border-neutral-200/80 bg-white transition-[width] duration-200 ease-in-out dark:border-neutral-800 dark:bg-neutral-900 lg:flex",
            collapsed ? "w-12" : "w-60",
          )}
        >
          <div className="flex h-14 shrink-0 items-center overflow-hidden px-1.5">
            <Link
              href={orgHref(activeSlug, "/overview")}
              title={collapsed ? BRAND_NAME : undefined}
              className="flex h-9 w-full min-w-0 items-center overflow-hidden rounded-lg text-left"
              aria-label={BRAND_NAME}
            >
              <span className="flex size-9 shrink-0 items-center justify-center">
                <BrandMark collapsed />
              </span>
              <span
                className={cn(
                  "min-w-0 overflow-hidden whitespace-nowrap text-[16px] font-semibold tracking-tight text-neutral-950 transition-all duration-200 ease-in-out dark:text-white",
                  collapsed
                    ? "pointer-events-none m-0 w-0 max-w-0 flex-none p-0 opacity-0"
                    : "max-w-[165px] flex-1 pl-0.5 opacity-100",
                )}
              >
                {BRAND_NAME}
              </span>
            </Link>
          </div>

          <div className="flex-1 overflow-x-hidden overflow-y-auto overscroll-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
            <SidebarNav
              collapsed={collapsed}
              logicalPath={logicalPath}
              orgSlug={activeSlug}
            />
          </div>

          <SidebarFooter
            collapsed={collapsed}
            status={status}
            user={user}
            orgSlug={activeSlug}
            onLogout={() => void handleLogout()}
          />
        </aside>

        {/* Main area */}
        <div className="flex min-w-0 flex-1 flex-col overflow-hidden">
          <header className="z-10 flex h-14 shrink-0 items-center justify-between gap-2 border-b border-neutral-200 bg-white/80 px-3 backdrop-blur-md dark:border-neutral-800 dark:bg-neutral-900/80 sm:gap-3 sm:px-6">
            <div className="flex min-w-0 items-center gap-1.5 sm:gap-2.5">
              {/* Mobile and tablet drawer trigger */}
              <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
                <SheetTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    className="lg:hidden"
                    aria-label="Open navigation"
                  >
                    <HugeiconsIcon
                      icon={Menu01Icon}
                      className="size-4"
                      strokeWidth={1.85}
                    />
                  </Button>
                </SheetTrigger>
                <SheetContent side="left" className="w-[260px] max-w-[calc(100vw-2rem)] gap-0 border-r border-neutral-200/80 bg-white p-0 dark:border-neutral-800 dark:bg-neutral-900">
                  <SheetHeader className="flex h-14 shrink-0 flex-row items-center justify-between py-0 pr-12 pl-1.5">
                    <SheetTitle className="sr-only">{BRAND_NAME}</SheetTitle>
                    <SheetDescription className="sr-only">
                      Primary navigation
                    </SheetDescription>
                    <span className="flex h-9 items-center">
                      <span className="flex size-9 shrink-0 items-center justify-center">
                        <BrandMark collapsed />
                      </span>
                      <span className="pl-0.5 text-[16px] font-semibold tracking-tight text-neutral-950 dark:text-white">
                        {BRAND_NAME}
                      </span>
                    </span>
                  </SheetHeader>
                  <div className="flex-1 overflow-x-hidden overflow-y-auto overscroll-contain [scrollbar-width:none] [&::-webkit-scrollbar]:hidden">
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
                    user={user}
                    orgSlug={activeSlug}
                    onLogout={() => void handleLogout()}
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
                    className="hidden lg:inline-flex"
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
                        className="inline-flex h-7 max-w-[120px] items-center gap-1.5 rounded-md px-1.5 text-muted-foreground transition-colors hover:bg-accent hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/25 sm:max-w-[168px]"
                      >
                        <MediaAvatar
                          src={(activeOrg as typeof activeOrg & { logo_url?: string }).logo_url}
                          alt={activeOrg.name}
                          fallback={activeOrg.name}
                          size="xs"
                          rounded="md"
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
                    href="/"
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
              {status.state === "connected" ? (
                <DropdownMenu>
                  <DropdownMenuTrigger asChild>
                    <button
                      type="button"
                      aria-label={`Engine ${statusLabel.toLowerCase()}`}
                      className="inline-flex h-7 min-w-0 items-center gap-2 rounded-md border border-border/80 bg-card px-2 text-xs transition-colors hover:bg-accent focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring/25 sm:px-2.5"
                    >
                      <StatusDot state={status.state} />
                      <span className="hidden shrink-0 font-mono text-[11px] font-medium text-foreground sm:inline">
                        {statusLabel.toLowerCase()}
                      </span>
                    </button>
                  </DropdownMenuTrigger>
                  <DropdownMenuContent align="end" collisionPadding={8} className="w-60">
                    <DropdownMenuLabel className="flex items-center justify-between gap-2 text-xs font-medium">
                      <span className="truncate font-mono">{status.engineHost ?? "Engine"}</span>
                      <span className="inline-flex items-center gap-1 font-mono text-[10.5px] font-normal text-muted-foreground">
                        <StatusDot state={status.state} />
                        {statusLabel.toLowerCase()}
                      </span>
                    </DropdownMenuLabel>
                    <DropdownMenuSeparator />
                    <div className="flex flex-col gap-1 px-2 py-1.5 font-mono text-[11px] text-muted-foreground">
                      <div className="flex justify-between">
                        <span>Panel</span>
                        <span className="text-foreground">v{panelVersion}</span>
                      </div>
                      {status.engineVersion && (
                        <div className="flex justify-between">
                          <span>Engine</span>
                          <span className="text-foreground">v{status.engineVersion}</span>
                        </div>
                      )}
                      {typeof status.uptimeSec === "number" && (
                        <div className="flex justify-between">
                          <span>Uptime</span>
                          <span className="text-foreground">{status.uptimeSec}s</span>
                        </div>
                      )}
                    </div>
                    <DropdownMenuSeparator />
                    <DropdownMenuItem asChild>
                      <Link href={orgHref(activeSlug, "/settings/engine")}>
                        <HugeiconsIcon icon={Settings02Icon} className="size-3.5" strokeWidth={1.75} />
                        Engine settings
                      </Link>
                    </DropdownMenuItem>
                  </DropdownMenuContent>
                </DropdownMenu>
              ) : (
                <Tooltip>
                  <TooltipTrigger asChild>
                    <Link
                      href="/connect"
                      aria-label={`Engine ${statusLabel.toLowerCase()}`}
                      className="inline-flex h-7 min-w-0 items-center gap-2 rounded-md border border-border/80 bg-card px-2 text-xs transition-colors hover:bg-accent sm:px-2.5"
                    >
                      <StatusDot state={status.state} />
                      <span className="hidden shrink-0 font-mono text-[11px] font-medium text-foreground sm:inline">
                        {statusLabel.toLowerCase()}
                      </span>
                    </Link>
                  </TooltipTrigger>
                  <TooltipContent side="bottom">{statusTooltip}</TooltipContent>
                </Tooltip>
              )}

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
            </div>
          </header>

          <main className="flex-1 overflow-x-hidden overflow-y-auto overscroll-contain bg-neutral-50/80 dark:bg-[#08090C]">
            <div className="mx-auto w-full max-w-[1200px] px-4 py-5 sm:px-6 sm:py-6 lg:px-8">
              {children}
            </div>
          </main>
        </div>

        <GlobalPalette
          open={cmdOpen}
          onOpenChange={setCmdOpen}
          activeSlug={activeSlug}
          orgs={orgs}
          connected={status.state === "connected"}
          hasUser={Boolean(user)}
          resolvedTheme={resolvedTheme}
          mounted={mounted}
          onSwitchOrg={switchOrg}
          onToggleTheme={toggleTheme}
          onLogout={() => void handleLogout()}
        />
      </div>
    </OrgProvider>
  );
}
