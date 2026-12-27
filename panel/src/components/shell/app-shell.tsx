"use client";

import {
  Menu01Icon,
  Moon02Icon,
  PlugSocketIcon,
  Search01Icon,
  SidebarLeftIcon,
  Sun03Icon,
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

import { NAV_ITEMS } from "@/components/shell/nav-items";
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
import { cn } from "@/lib/utils";

interface AppShellProps {
  children: ReactNode;
  appName: string;
  panelVersion: string;
  connected?: boolean;
  engineUrl?: string;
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
    <nav className="flex flex-col gap-1 px-2 py-2" aria-label="Primary">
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
              "flex h-9 items-center gap-2.5 rounded-md px-2.5 text-sm font-medium transition-colors",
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
  appName,
  panelVersion,
  connected = false,
  engineUrl,
}: AppShellProps) {
  const pathname = usePathname();
  const router = useRouter();
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();

  const [collapsed, setCollapsed] = useState(false);
  const [mobileOpen, setMobileOpen] = useState(false);
  const [cmdOpen, setCmdOpen] = useState(false);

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

  return (
    <div className="flex min-h-screen w-full bg-background text-foreground">
      {/* Desktop collapsible sidebar */}
      <aside
        className={cn(
          "hidden shrink-0 flex-col border-r border-sidebar-border bg-sidebar transition-[width] duration-200 md:flex",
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
            className="flex items-center gap-2 font-semibold tracking-tight text-foreground"
          >
            <span className="flex size-6 items-center justify-center rounded-md bg-primary text-xs font-semibold text-primary-foreground">
              {appName.slice(0, 1).toUpperCase()}
            </span>
            {!collapsed && <span className="text-sm">{appName}</span>}
          </Link>
          {!collapsed && (
            <span className="font-mono text-[11px] text-muted-foreground">
              v{panelVersion}
            </span>
          )}
        </div>

        <div className="flex-1 overflow-y-auto">
          <SidebarNav collapsed={collapsed} pathname={pathname} />
        </div>

        <Separator className="bg-sidebar-border" />
        <div
          className={cn(
            "flex items-center px-3 py-2.5 text-xs text-muted-foreground",
            collapsed ? "justify-center" : "justify-between",
          )}
        >
          {!collapsed && <span className="truncate">Control plane</span>}
          <span
            className={cn(
              "size-2 rounded-full",
              connected ? "bg-foreground" : "bg-muted-foreground/40",
            )}
            aria-hidden="true"
          />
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
                  className="md:hidden"
                  aria-label="Open navigation"
                >
                  <HugeiconsIcon
                    icon={Menu01Icon}
                    className="size-4"
                    strokeWidth={1.75}
                  />
                </Button>
              </SheetTrigger>
              <SheetContent side="left" className="w-[248px] bg-sidebar p-0">
                <SheetHeader className="flex h-14 flex-row items-center justify-between border-b border-sidebar-border px-4 py-0">
                  <SheetTitle className="text-sm font-semibold tracking-tight">
                    {appName}
                  </SheetTitle>
                  <SheetDescription className="sr-only">
                    Primary navigation
                  </SheetDescription>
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
              className="hidden md:inline-flex"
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

            {/* Active engine connection indicator */}
            <Badge
              variant={connected ? "default" : "outline"}
              className="gap-1.5 font-normal"
            >
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-3.5"
                strokeWidth={1.75}
              />
              <span>{connected ? "Connected" : "Disconnected"}</span>
              {engineUrl && (
                <span className="hidden font-mono text-[11px] opacity-70 sm:inline">
                  {engineUrl}
                </span>
              )}
            </Badge>
          </div>

          <div className="flex items-center gap-2">
            {/* Command palette trigger */}
            <Button
              variant="outline"
              size="sm"
              onClick={() => setCmdOpen(true)}
              className="h-8 gap-2 px-2.5 text-muted-foreground"
            >
              <HugeiconsIcon
                icon={Search01Icon}
                data-icon="inline-start"
                className="size-3.5"
                strokeWidth={1.75}
              />
              <span className="hidden text-xs sm:inline">Search...</span>
              <kbd className="pointer-events-none hidden h-5 items-center rounded border bg-muted px-1.5 font-mono text-[10px] font-medium text-muted-foreground sm:inline-flex">
                ⌘K
              </kbd>
            </Button>

            {/* Theme toggle */}
            <Button
              variant="ghost"
              size="icon"
              className="size-8"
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
