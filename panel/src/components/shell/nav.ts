import {
  ArrowDataTransferHorizontalIcon,
  CloudUploadIcon,
  ComputerTerminal01Icon,
  DashboardSquare01Icon,
  Database01Icon,
  File01Icon,
  Globe02Icon,
  Layers01Icon,
  Settings02Icon,
  Shield01Icon,
} from "@hugeicons/core-free-icons";
import type { IconSvgElement } from "@hugeicons/react";

export interface NavItem {
  label: string;
  href: string;
  icon: IconSvgElement;
}

export interface NavSection {
  title: string;
  items: readonly NavItem[];
}

export const NAV_HOME: NavItem = {
  label: "Overview",
  href: "/overview",
  icon: DashboardSquare01Icon,
};

export const NAV_SECTIONS: readonly NavSection[] = [
  {
    title: "Core",
    items: [
      { label: "Workloads", href: "/workloads", icon: Layers01Icon },
      { label: "Databases", href: "/databases", icon: Database01Icon },
      { label: "Domains & TLS", href: "/domains", icon: Globe02Icon },
    ],
  },
  {
    title: "Runtime & Ops",
    items: [
      { label: "Live", href: "/live", icon: ComputerTerminal01Icon },
      { label: "Backups", href: "/backups", icon: CloudUploadIcon },
      { label: "Firewall", href: "/firewall", icon: Shield01Icon },
      { label: "Migration", href: "/migration", icon: ArrowDataTransferHorizontalIcon },
    ],
  },
  {
    title: "System",
    items: [
      { label: "Audit", href: "/audit", icon: File01Icon },
      { label: "Settings", href: "/settings", icon: Settings02Icon },
    ],
  },
] as const;

export const NAV_ITEMS: readonly NavItem[] = [
  NAV_HOME,
  ...NAV_SECTIONS.flatMap((section) => section.items),
] as const;

export const ROUTE_TITLES: Record<string, string> = {
  "/": "Overview",
  "/overview": "Overview",
  "/workloads": "Workloads",
  "/databases": "Databases",
  "/domains": "Domains & TLS",
  "/live": "Live",
  "/backups": "Backups",
  "/firewall": "Firewall",
  "/migration": "Migration",
  "/audit": "Audit",
  "/settings": "Settings",
  "/connect": "Engine connection",
};
