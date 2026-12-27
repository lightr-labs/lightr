import * as React from "react"
import { Loading03Icon } from "@hugeicons/core-free-icons"
import { HugeiconsIcon } from "@hugeicons/react"
import { cva, type VariantProps } from "class-variance-authority"
import { cn } from "cn"
import { Slot } from "radix-ui"

const buttonVariants = cva(
  "relative inline-flex shrink-0 cursor-pointer items-center justify-center gap-2 rounded-lg border bg-clip-padding text-sm font-medium whitespace-nowrap shadow-none outline-none transition-[color,background-color,border-color,box-shadow] duration-150 ease-[var(--ease-out-ui)] before:pointer-events-none before:absolute before:inset-0 before:rounded-[calc(var(--radius-lg)-1px)] focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-1 focus-visible:ring-offset-background disabled:pointer-events-none disabled:opacity-50 aria-invalid:border-destructive aria-invalid:ring-destructive/25 [&_svg]:pointer-events-none [&_svg]:shrink-0 [&_svg:not([class*='size-'])]:size-4",
  {
    variants: {
      variant: {
        default:
          "border-primary bg-primary text-primary-foreground before:shadow-[inset_0_1px_0_rgba(255,255,255,0.18)] hover:bg-primary/90 active:before:shadow-[inset_0_1px_0_rgba(0,0,0,0.14)] disabled:border-border disabled:bg-muted disabled:text-muted-foreground disabled:opacity-100 disabled:before:shadow-none dark:before:shadow-[inset_0_1px_0_rgba(0,0,0,0.08)] dark:active:before:shadow-[inset_0_1px_0_rgba(0,0,0,0.16)]",
        secondary:
          "border-border bg-secondary text-secondary-foreground before:shadow-[inset_0_1px_0_rgba(255,255,255,0.7)] hover:bg-secondary/80 active:bg-secondary/70 dark:before:shadow-[inset_0_1px_0_rgba(255,255,255,0.06)]",
        outline:
          "border-input bg-card text-foreground before:shadow-[inset_0_1px_0_rgba(255,255,255,0.65)] hover:border-foreground/20 hover:bg-accent/70 active:bg-accent dark:before:shadow-[inset_0_1px_0_rgba(255,255,255,0.05)]",
        ghost:
          "border-transparent bg-transparent text-foreground hover:bg-accent hover:text-accent-foreground active:bg-accent/80",
        destructive:
          "border-destructive bg-destructive text-destructive-foreground before:shadow-[inset_0_1px_0_rgba(255,255,255,0.18)] hover:bg-destructive/90 active:before:shadow-[inset_0_1px_0_rgba(0,0,0,0.14)] focus-visible:ring-destructive/30",
        link:
          "border-transparent bg-transparent text-foreground underline-offset-4 hover:underline",
      },
      size: {
        default: "h-9 px-3 text-sm sm:h-8 sm:text-[13px]",
        xs: "h-7 gap-1 rounded-md px-2 text-xs before:rounded-[calc(var(--radius-md)-1px)] sm:h-6 [&_svg:not([class*='size-'])]:size-3",
        sm: "h-8 gap-1.5 rounded-md px-2.5 text-[13px] before:rounded-[calc(var(--radius-md)-1px)] sm:h-7 sm:text-xs [&_svg:not([class*='size-'])]:size-3.5",
        lg: "h-10 px-4 text-[15px] sm:h-9 sm:text-sm",
        icon: "size-9 sm:size-8",
        "icon-xs": "size-7 rounded-md before:rounded-[calc(var(--radius-md)-1px)] sm:size-6 [&_svg:not([class*='size-'])]:size-3",
        "icon-sm": "size-8 rounded-md before:rounded-[calc(var(--radius-md)-1px)] sm:size-7 [&_svg:not([class*='size-'])]:size-3.5",
        "icon-lg": "size-10 sm:size-9",
      },
    },
    defaultVariants: {
      variant: "default",
      size: "default",
    },
  }
)

function Button({
  className,
  variant = "default",
  size = "default",
  asChild = false,
  loading = false,
  disabled,
  children,
  ...props
}: React.ComponentProps<"button"> &
  VariantProps<typeof buttonVariants> & {
    asChild?: boolean
    loading?: boolean
  }) {
  if (asChild) {
    return (
      <Slot.Root
        data-slot="button"
        data-variant={variant}
        data-size={size}
        className={cn(buttonVariants({ variant, size, className }))}
        {...props}
      >
        {children}
      </Slot.Root>
    )
  }

  return (
    <button
      data-slot="button"
      data-variant={variant}
      data-size={size}
      data-loading={loading ? "true" : undefined}
      disabled={disabled || loading}
      aria-busy={loading || undefined}
      className={cn(buttonVariants({ variant, size, className }))}
      {...props}
    >
      <span
        className={cn(
          "inline-flex items-center justify-center gap-1.5",
          loading && "[&_[data-icon=inline-start]]:hidden [&_svg[data-icon=inline-start]]:hidden [&>svg:first-child]:hidden",
        )}
      >
        {children}
      </span>
      {loading && (
        <HugeiconsIcon
          icon={Loading03Icon}
          data-icon="inline-end"
          className="size-3.5 shrink-0 animate-spin"
          strokeWidth={1.75}
          aria-hidden="true"
        />
      )}
    </button>
  )
}

export { Button, buttonVariants }
