import {
  ArrowDataTransferHorizontalIcon,
  CloudUploadIcon,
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

export const NAV_ITEMS: readonly NavItem[] = [
  { label: "Overview", href: "/overview", icon: DashboardSquare01Icon },
  { label: "Workloads", href: "/workloads", icon: Layers01Icon },
  { label: "Databases", href: "/databases", icon: Database01Icon },
  { label: "Domains & TLS", href: "/domains", icon: Globe02Icon },
  { label: "Backups", href: "/backups", icon: CloudUploadIcon },
  { label: "Firewall", href: "/firewall", icon: Shield01Icon },
  { label: "Migration", href: "/migration", icon: ArrowDataTransferHorizontalIcon },
  { label: "Audit", href: "/audit", icon: File01Icon },
  { label: "Settings", href: "/settings", icon: Settings02Icon },
] as const;
