"use client";

import {
  Logout01Icon,
  Menu01Icon,
  Moon02Icon,
  PlugSocketIcon,
  Search01Icon,
  SidebarLeftIcon,
  Sun03Icon,
  UserCircleIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import { useTheme } from "next-themes";
import {
  useCallback,
  useEffect,
  useState,
  useSyncExternalStore,
  type ReactNode,
} from "react";
import { toast } from "sonner";

import { BrandMark } from "@/components/shell/brand";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import { NAV_ITEMS } from "@/components/shell/nav";
import { Badge } from "@/components/ui/badge";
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
import { Separator } from "@/components/ui/separator";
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
import type { components } from "@/lib/api/schema";
import { BRAND_NAME } from "@/lib/brand";
import type { EngineStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

type Principal = components["schemas"]["PrincipalDTO"];

interface AppShellProps {
  children: ReactNode;
  panelVersion: string;
  initialStatus: EngineStatus;
  user: Principal | null;
}

const STANDALONE_PATHS = new Set(["/login", "/setup", "/connect", "/callback"]);
const emptySubscribe = () => () => {};

function useMounted() {
  return useSyncExternalStore(
    emptySubscribe,
    () => true,
    () => false,
  );
}

function SidebarNav({
  collapsed,
  pathname,
  onNavigate,
}: {
  collapsed: boolean;
  pathname: string;
  onNavigate?: () => void;
}) {
  return (
    <nav className="flex flex-col gap-0.5 px-2 py-2.5" aria-label="Primary">
      {NAV_ITEMS.map((item) => {
        const active =
          item.href === "/overview"
            ? pathname === "/" || pathname === "/overview"
            : pathname.startsWith(item.href);

        const linkEl = (
          <Link
            key={item.href}
            href={item.href}
            prefetch={item.href === "/overview"}
            onClick={onNavigate}
            className={cn(
              "flex h-9 items-center gap-2.5 rounded-md px-2.5 text-[13px] font-medium transition-colors duration-150 ease-[var(--ease-out-ui)] active:scale-[0.98] motion-reduce:transform-none",
              collapsed && "justify-center px-0",
              active
                ? "bg-sidebar-accent text-sidebar-accent-foreground"
                : "text-muted-foreground hover:bg-sidebar-accent/60 hover:text-foreground",
            )}
          >
            <HugeiconsIcon
              icon={item.icon}
              className="size-4 shrink-0"
              strokeWidth={1.75}
            />
            {!collapsed && <span className="truncate">{item.label}</span>}
          </Link>
        );

        if (collapsed) {
          return (
            <Tooltip key={item.href}>
              <TooltipTrigger asChild>{linkEl}</TooltipTrigger>
              <TooltipContent side="right">{item.label}</TooltipContent>
            </Tooltip>
          );
        }

        return linkEl;
      })}
    </nav>
  );
}

export function AppShell({
  children,
  panelVersion,
  initialStatus,
  user,
}: AppShellProps) {
  const pathname = usePathname();
  const router = useRouter();
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();
  const logout = useLogout();

  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);

  const isStandalone = STANDALONE_PATHS.has(pathname);

  const { data: status = initialStatus } = useEngineStatus(initialStatus);

  const toggleTheme = useCallback(() => {
    setTheme(resolvedTheme === "dark" ? "light" : "dark");
  }, [resolvedTheme, setTheme]);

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
    return <>{children}</>;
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

  return (
    <div className="flex min-h-screen w-full bg-background text-foreground">
      {/* Desktop collapsible sidebar */}
      <aside
        className={cn(
          "hidden shrink-0 flex-col border-r border-sidebar-border bg-sidebar transition-[width] duration-200 ease-[var(--ease-out-ui)] md:flex",
          collapsed ? "w-[60px]" : "w-[228px]",
        )}
      >
        <div
          className={cn(
            "flex h-14 items-center border-b border-sidebar-border px-3",
            collapsed ? "justify-center" : "justify-between",
          )}
        >
          <Link
            href="/overview"
            className="flex items-center transition-opacity hover:opacity-80"
            aria-label={BRAND_NAME}
          >
            <BrandMark collapsed={collapsed} />
          </Link>
        </div>

        <div className="flex-1 overflow-y-auto">
          <SidebarNav collapsed={collapsed} pathname={pathname} />
        </div>

        <Separator className="bg-sidebar-border" />
        <Link
          href="/connect"
          className={cn(
            "flex flex-col gap-1 px-3 py-2.5 text-xs text-muted-foreground transition-colors hover:bg-sidebar-accent/50",
            collapsed && "items-center px-0",
          )}
        >
          {collapsed ? (
            <Tooltip>
              <TooltipTrigger asChild>
                <span className="inline-flex size-6 items-center justify-center">
                  <StatusDot state={status.state} />
                </span>
              </TooltipTrigger>
              <TooltipContent side="right">
                {statusLabel} · panel v{panelVersion}
              </TooltipContent>
            </Tooltip>
          ) : (
            <>
              <div className="flex items-center justify-between gap-2">
                <span className="truncate font-mono text-[11px]">
                  {status.engineHost ?? "no engine"}
                </span>
                <StatusDot state={status.state} />
              </div>
              <div className="flex items-center justify-between gap-2 font-mono text-[11px] opacity-80">
                <span>panel v{panelVersion}</span>
                {status.engineVersion && <span>eng v{status.engineVersion}</span>}
              </div>
            </>
          )}
        </Link>
      </aside>

      {/* Main area */}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center justify-between gap-3 border-b bg-background px-4">
          <div className="flex items-center gap-2">
            {/* Mobile drawer trigger */}
            <Sheet open={mobileOpen} onOpenChange={setMobileOpen}>
              <SheetTrigger asChild>
                <Button
                  variant="ghost"
                  size="icon"
                  className="active:scale-[0.97] motion-reduce:transform-none md:hidden"
                  aria-label="Open navigation"
                >
                  <HugeiconsIcon
                    icon={Menu01Icon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                </Button>
              </SheetTrigger>
              <SheetContent
                side="left"
                className="w-[248px] bg-sidebar p-0 duration-300 ease-[var(--ease-drawer)]"
              >
                <SheetHeader className="flex h-14 flex-row items-center justify-between border-b border-sidebar-border px-4 py-0">
                  <SheetTitle className="sr-only">{BRAND_NAME}</SheetTitle>
                  <SheetDescription className="sr-only">
                    Primary navigation
                  </SheetDescription>
                  <BrandMark />
                  <span className="font-mono text-[11px] text-muted-foreground">
                    v{panelVersion}
                  </span>
                </SheetHeader>
                <SidebarNav
                  collapsed={false}
                  pathname={pathname}
                  onNavigate={() => setMobileOpen(false)}
                />
              </SheetContent>
            </Sheet>

            {/* Desktop collapse toggle */}
            <Button
              variant="ghost"
              size="icon"
              className="hidden size-8 active:scale-[0.97] motion-reduce:transform-none md:inline-flex"
              onClick={() => setCollapsed((prev) => !prev)}
              aria-label={collapsed ? "Expand sidebar" : "Collapse sidebar"}
            >
              <HugeiconsIcon
                icon={SidebarLeftIcon}
                className="size-4"
                strokeWidth={1.75}
              />
            </Button>

            <Separator orientation="vertical" className="hidden h-5 md:block" />

            {/* Live engine connection status pill */}
            <Tooltip>
              <TooltipTrigger asChild>
                <Link href="/connect">
                  <Badge
                    variant="outline"
                    className="h-7 gap-2 px-2.5 text-xs font-normal transition-colors hover:bg-accent"
                  >
                    <StatusDot state={status.state} />
                    <span>{statusLabel}</span>
                    {status.engineHost && (
                      <span className="hidden font-mono text-[11px] text-muted-foreground sm:inline">
                        {status.engineHost}
                      </span>
                    )}
                  </Badge>
                </Link>
              </TooltipTrigger>
              <TooltipContent side="bottom">
                {status.reason ?? `Authenticated to ${status.engineHost ?? "engine"}`}
              </TooltipContent>
            </Tooltip>
          </div>

          <div className="flex items-center gap-2">
            {/* Command palette trigger */}
            <Button
              variant="outline"
              size="sm"
              onClick={() => setCmdOpen(true)}
              className="h-8 gap-2 px-2.5 text-muted-foreground active:scale-[0.97] motion-reduce:transform-none"
            >
              <HugeiconsIcon
                icon={Search01Icon}
                data-icon="inline-start"
                className="size-3.5"
                strokeWidth={1.75}
              />
              <span className="hidden text-xs sm:inline">Search</span>
              <span className="hidden items-center gap-0.5 sm:inline-flex">
                <kbd className="inline-flex h-5 items-center rounded border bg-muted px-1 font-mono text-[10px] font-medium text-muted-foreground">
                  ⌘
                </kbd>
                <kbd className="inline-flex h-5 items-center rounded border bg-muted px-1 font-mono text-[10px] font-medium text-muted-foreground">
                  K
                </kbd>
              </span>
            </Button>

            {/* Theme toggle */}
            <Button
              variant="ghost"
              size="icon"
              className="size-8 active:scale-[0.97] motion-reduce:transform-none"
              onClick={toggleTheme}
              aria-label="Toggle theme"
            >
              <HugeiconsIcon
                icon={mounted && resolvedTheme === "dark" ? Sun03Icon : Moon02Icon}
                className="size-4"
                strokeWidth={1.75}
              />
            </Button>

            {/* Account menu */}
            {user && (
              <DropdownMenu>
                <DropdownMenuTrigger asChild>
                  <Button
                    variant="ghost"
                    size="icon"
                    className="size-8 active:scale-[0.97] motion-reduce:transform-none"
                    aria-label="Account menu"
                  >
                    <HugeiconsIcon
                      icon={UserCircleIcon}
                      className="size-4"
                      strokeWidth={1.75}
                    />
                  </Button>
                </DropdownMenuTrigger>
                <DropdownMenuContent align="end" className="w-52">
                  <DropdownMenuLabel className="flex flex-col gap-0.5 font-normal">
                    <span className="truncate text-xs font-medium text-foreground">
                      {user.name || user.username || user.role}
                    </span>
                    {user.email && (
                      <span className="truncate text-[11px] text-muted-foreground">
                        {user.email}
                      </span>
                    )}
                  </DropdownMenuLabel>
                  <DropdownMenuSeparator />
                  <DropdownMenuGroup>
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

        <main className="flex-1 overflow-y-auto p-6">{children}</main>
      </div>

      {/* Command palette */}
      <CommandDialog
        open={cmdOpen}
        onOpenChange={setCmdOpen}
        title="Command Palette"
        description="Jump to a section or toggle display preferences."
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
                  router.push(item.href);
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
  );
}
