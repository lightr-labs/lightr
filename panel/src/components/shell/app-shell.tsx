"use client";

import {
  Menu01Icon,
  Moon02Icon,
  Search01Icon,
  SidebarLeftIcon,
  Sun03Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useQuery } from "@tanstack/react-query";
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

import { BrandMark } from "@/components/shell/brand-mark";
import { NAV_ITEMS } from "@/components/shell/nav-items";
import { StatusDot, getStatusLabel } from "@/components/shell/status-dot";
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
import { BRAND_NAME } from "@/lib/brand";
import type { EngineStatus } from "@/lib/engine-status";
import { cn } from "@/lib/utils";

interface AppShellProps {
  children: ReactNode;
  panelVersion: string;
  initialStatus: EngineStatus;
}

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
          item.href === "/" ? pathname === "/" : pathname.startsWith(item.href);

        const linkEl = (
          <Link
            key={item.href}
            href={item.href}
            prefetch={item.href === "/"}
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
}: AppShellProps) {
  const pathname = usePathname();
  const router = useRouter();
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();

  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);

  const { data: status = initialStatus } = useQuery<EngineStatus>({
    queryKey: ["engine-status"],
    queryFn: async () => {
      const res = await fetch("/api/status", { cache: "no-store" });
      if (!res.ok) throw new Error("status check failed");
      return (await res.json()) as EngineStatus;
    },
    initialData: initialStatus,
    refetchInterval: 30_000,
    staleTime: 15_000,
  });

  const toggleTheme = useCallback(() => {
    setTheme(resolvedTheme === "dark" ? "light" : "dark");
  }, [resolvedTheme, setTheme]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        setCmdOpen((open) => !open);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, []);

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
            href="/"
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
        <div
          className={cn(
            "flex flex-col gap-1 px-3 py-2.5 text-xs text-muted-foreground",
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
        </div>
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
                <Badge
                  variant="outline"
                  className="h-7 gap-2 px-2.5 text-xs font-normal"
                >
                  <StatusDot state={status.state} />
                  <span>{statusLabel}</span>
                  {status.engineHost && (
                    <span className="hidden font-mono text-[11px] text-muted-foreground sm:inline">
                      {status.engineHost}
                    </span>
                  )}
                </Badge>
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
              {mounted && resolvedTheme === "dark" ? (
                <HugeiconsIcon
                  icon={Sun03Icon}
                  className="size-4"
                  strokeWidth={1.75}
                />
              ) : (
                <HugeiconsIcon
                  icon={Moon02Icon}
                  className="size-4"
                  strokeWidth={1.75}
                />
              )}
            </Button>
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
          </CommandGroup>
        </CommandList>
      </CommandDialog>
    </div>
  );
}
