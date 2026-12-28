"use client";

import {
  ArrowUpRight01Icon,
  ComputerIcon,
  Globe02Icon,
  LockIcon,
  RefreshIcon,
  SmartPhone01Icon,
  Tablet01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import * as React from "react";

import { cn } from "@/lib/utils";

export type SafariViewport = "desktop" | "tablet" | "mobile";

export interface SafariProps extends React.ComponentProps<"div"> {
  url?: string;
  externalHref?: string;
  secure?: boolean;
  modeLabel?: string;
  viewport?: SafariViewport;
  onViewportChange?: (viewport: SafariViewport) => void;
  onReload?: () => void;
  reloading?: boolean;
  imageSrc?: string;
  videoSrc?: string;
  alt?: string;
  children?: React.ReactNode;
}

const VIEWPORT_OPTIONS: {
  id: SafariViewport;
  label: string;
  icon: typeof ComputerIcon;
}[] = [
  { id: "desktop", label: "Desktop", icon: ComputerIcon },
  { id: "tablet", label: "Tablet", icon: Tablet01Icon },
  { id: "mobile", label: "Mobile", icon: SmartPhone01Icon },
];

export function Safari({
  url,
  externalHref,
  secure = false,
  modeLabel,
  viewport = "desktop",
  onViewportChange,
  onReload,
  reloading = false,
  imageSrc,
  videoSrc,
  alt = "Deployment preview",
  children,
  className,
  ...props
}: SafariProps) {
  const showControls = Boolean(onViewportChange || onReload || externalHref);

  return (
    <div
      data-slot="safari"
      className={cn(
        "flex w-full flex-col overflow-hidden rounded-xl border border-border bg-card shadow-card",
        className,
      )}
      {...props}
    >
      <div className="flex h-11 shrink-0 items-center justify-between gap-2 border-b border-border bg-muted/55 px-3">
        {/* Traffic lights */}
        <div className="flex shrink-0 items-center gap-1.5" aria-hidden="true">
          <span className="size-2.5 rounded-full bg-[#ff5f57] ring-1 ring-black/10 dark:ring-white/10" />
          <span className="size-2.5 rounded-full bg-[#febc2e] ring-1 ring-black/10 dark:ring-white/10" />
          <span className="size-2.5 rounded-full bg-[#28c840] ring-1 ring-black/10 dark:ring-white/10" />
        </div>

        {/* Centered browser address bar */}
        <div className="mx-1 flex h-7 min-w-0 max-w-xl flex-1 items-center gap-2 rounded-md border border-border/80 bg-background px-2.5 shadow-xs">
          <HugeiconsIcon
            icon={secure ? LockIcon : Globe02Icon}
            className={cn(
              "size-3.5 shrink-0",
              secure ? "text-status-connected" : "text-muted-foreground",
            )}
            strokeWidth={1.85}
          />
          <span className="min-w-0 flex-1 truncate font-mono text-[11.5px] text-foreground/85">
            {url || "preview.local"}
          </span>
          {modeLabel && (
            <span className="hidden shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] font-medium text-muted-foreground sm:inline-flex">
              {modeLabel}
            </span>
          )}
        </div>

        {/* Viewport switcher, Reload, Open in new tab */}
        {showControls ? (
          <div className="flex shrink-0 items-center gap-1">
            {onViewportChange && (
              <div
                className="hidden items-center gap-0.5 rounded-md border border-border/70 bg-background p-0.5 md:flex"
                role="group"
                aria-label="Preview viewport width"
              >
                {VIEWPORT_OPTIONS.map((opt) => {
                  const active = viewport === opt.id;
                  return (
                    <button
                      key={opt.id}
                      type="button"
                      title={opt.label}
                      aria-label={opt.label}
                      aria-pressed={active}
                      onClick={() => onViewportChange(opt.id)}
                      className={cn(
                        "inline-flex size-6 items-center justify-center rounded transition-colors",
                        active
                          ? "bg-foreground text-background"
                          : "text-muted-foreground hover:bg-muted hover:text-foreground",
                      )}
                    >
                      <HugeiconsIcon icon={opt.icon} className="size-3.5" strokeWidth={1.75} />
                    </button>
                  );
                })}
              </div>
            )}

            {onReload && (
              <button
                type="button"
                title="Reload preview"
                aria-label="Reload preview"
                onClick={onReload}
                className="inline-flex size-7 items-center justify-center rounded-md border border-transparent text-muted-foreground transition-colors hover:border-border/70 hover:bg-background hover:text-foreground"
              >
                <HugeiconsIcon
                  icon={RefreshIcon}
                  className={cn("size-3.5", reloading && "animate-spin")}
                  strokeWidth={1.75}
                />
              </button>
            )}

            {externalHref && (
              <a
                href={externalHref}
                target="_blank"
                rel="noreferrer"
                title="Open in new tab"
                aria-label="Open in new tab"
                className="inline-flex size-7 items-center justify-center rounded-md border border-transparent text-muted-foreground transition-colors hover:border-border/70 hover:bg-background hover:text-foreground"
              >
                <HugeiconsIcon icon={ArrowUpRight01Icon} className="size-3.5" strokeWidth={1.75} />
              </a>
            )}
          </div>
        ) : (
          <div className="w-10 shrink-0" aria-hidden="true" />
        )}
      </div>

      <div
        className={cn(
          "relative w-full overflow-hidden bg-background",
          imageSrc || videoSrc
            ? "aspect-[16/10]"
            : viewport === "desktop"
              ? "h-[60vh] min-h-[420px] max-h-[720px]"
              : "flex h-[60vh] min-h-[420px] max-h-[720px] items-stretch justify-center bg-muted/35 p-3 sm:p-4",
        )}
      >
        {imageSrc ? (
          // eslint-disable-next-line @next/next/no-img-element
          <img
            src={imageSrc}
            alt={alt}
            className="size-full object-cover object-top"
          />
        ) : videoSrc ? (
          <video
            src={videoSrc}
            autoPlay
            loop
            muted
            playsInline
            className="size-full object-cover object-top"
          />
        ) : viewport === "desktop" ? (
          children
        ) : (
          <div
            className={cn(
              "flex h-full w-full flex-col overflow-hidden rounded-lg border border-border bg-background shadow-card transition-[max-width] duration-200",
              viewport === "tablet" ? "max-w-[768px]" : "max-w-[390px]",
            )}
          >
            {children}
          </div>
        )}
      </div>
    </div>
  );
}
