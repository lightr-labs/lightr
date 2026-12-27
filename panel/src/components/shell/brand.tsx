"use client";

import { useState } from "react";

import { BRAND_ASSETS, BRAND_NAME } from "@/lib/brand";
import { cn } from "@/lib/utils";

interface BrandMarkProps {
  collapsed?: boolean;
  className?: string;
}

export function BrandMark({ collapsed = false, className }: BrandMarkProps) {
  const [failed, setFailed] = useState(false);

  if (failed) {
    return (
      <span className={cn("inline-flex items-center gap-2", className)}>
        <span className="flex size-6 shrink-0 items-center justify-center rounded-md bg-primary text-xs font-semibold text-primary-foreground">
          {BRAND_NAME.slice(0, 1).toUpperCase()}
        </span>
        {!collapsed && (
          <span className="text-sm font-semibold tracking-tight text-foreground">
            {BRAND_NAME}
          </span>
        )}
      </span>
    );
  }

  return (
    <span className={cn("inline-flex items-center gap-2", className)}>
      {/* eslint-disable-next-line @next/next/no-img-element */}
      <img
        src={collapsed ? BRAND_ASSETS.icon : BRAND_ASSETS.logo}
        alt={BRAND_NAME}
        width={collapsed ? 24 : 62}
        height={collapsed ? 24 : 20}
        className={cn(
          "shrink-0 select-none object-contain dark:invert",
          collapsed ? "size-6" : "h-5 w-auto",
        )}
        onError={() => setFailed(true)}
      />
    </span>
  );
}
