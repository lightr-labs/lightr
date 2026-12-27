import * as React from "react"
import { cn } from "cn"

export interface SafariProps extends React.ComponentProps<"div"> {
  url?: string
  imageSrc?: string
  videoSrc?: string
  alt?: string
  children?: React.ReactNode
}

export function Safari({
  url,
  imageSrc,
  videoSrc,
  alt = "Deployment preview",
  children,
  className,
  ...props
}: SafariProps) {
  return (
    <div
      data-slot="safari"
      className={cn(
        "flex w-full flex-col overflow-hidden rounded-lg border border-border bg-card shadow-card",
        className
      )}
      {...props}
    >
      <div className="flex h-9 shrink-0 items-center gap-3 border-b border-border bg-muted/60 px-3">
        <div className="flex items-center gap-1.5" aria-hidden="true">
          <span className="size-2.5 rounded-full bg-border" />
          <span className="size-2.5 rounded-full bg-border" />
          <span className="size-2.5 rounded-full bg-border" />
        </div>
        <div className="mx-auto flex h-6 w-full max-w-sm min-w-0 items-center justify-center rounded-md border border-border/70 bg-background px-2.5">
          <span className="truncate font-mono text-[11px] text-muted-foreground">
            {url || "preview.local"}
          </span>
        </div>
        <div className="w-10 shrink-0" aria-hidden="true" />
      </div>

      <div className="relative aspect-[16/10] w-full overflow-hidden bg-background">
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
        ) : (
          children
        )}
      </div>
    </div>
  )
}
