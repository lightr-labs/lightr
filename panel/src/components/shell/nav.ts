import {
  Activity01Icon,
  ArrowDataTransferHorizontalIcon,
  BlueprintIcon,
  Clock01Icon,
  CloudUploadIcon,
  DashboardSquare01Icon,
  Database01Icon,
  Folder01Icon,
  Globe02Icon,
  HardDriveIcon,
  Layers01Icon,
  ServerStack01Icon,
  Settings02Icon,
  Shield01Icon,
  UserGroupIcon,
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
    title: "Workspace",
    items: [
      NAV_HOME,
      { label: "Projects", href: "/projects", icon: Folder01Icon },
      { label: "Workloads", href: "/workloads", icon: Layers01Icon },
      { label: "Databases", href: "/databases", icon: Database01Icon },
      { label: "Domains", href: "/domains", icon: Globe02Icon },
      { label: "Templates", href: "/blueprints", icon: BlueprintIcon },
    ],
  },
  {
    title: "Operations",
    items: [
      { label: "Monitoring", href: "/monitor", icon: Activity01Icon },
      { label: "Backups", href: "/backups", icon: CloudUploadIcon },
      { label: "Jobs", href: "/jobs", icon: Clock01Icon },
      { label: "Storage", href: "/storage", icon: HardDriveIcon },
      { label: "Nodes", href: "/nodes", icon: ServerStack01Icon },
      { label: "Firewall", href: "/firewall", icon: Shield01Icon },
      { label: "Migration", href: "/migration", icon: ArrowDataTransferHorizontalIcon },
    ],
  },
  {
    title: "Admin",
    items: [
      { label: "Team", href: "/team", icon: UserGroupIcon },
      { label: "Settings", href: "/settings", icon: Settings02Icon },
    ],
  },
] as const;

export const NAV_ITEMS: readonly NavItem[] = NAV_SECTIONS.flatMap(
  (section) => section.items,
);

export const ROUTE_TITLES: Record<string, string> = {
  "/": "Overview",
  "/overview": "Overview",
  "/projects": "Projects",
  "/workloads": "Workloads",
  "/databases": "Databases",
  "/domains": "Domains",
  "/blueprints": "Templates",
  "/templates": "Templates",
  "/git": "Git",
  "/jobs": "Jobs",
  "/nodes": "Nodes",
  "/storage": "Storage",
  "/live": "Monitoring",
  "/monitor": "Monitoring",
  "/notify": "Notifications",
  "/notifications": "Notifications",
  "/backups": "Backups",
  "/firewall": "Firewall",
  "/migration": "Migration",
  "/team": "Team",
  "/security": "Security",
  "/audit": "Audit",
  "/settings": "Settings",
  "/connect": "Engine connection",
};
