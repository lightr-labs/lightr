"use client"

import * as React from "react"
import { cn } from "cn"
import { motion } from "motion/react"

export interface SegmentOption<T extends string = string> {
  value: T
  label: React.ReactNode
  disabled?: boolean
}

export function Segment<T extends string = string>({
  value,
  onValueChange,
  options,
  ariaLabel,
  className,
}: {
  value: T
  onValueChange: (next: T) => void
  options: readonly SegmentOption<T>[]
  ariaLabel: string
  className?: string
}) {
  const id = React.useId()

  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      data-slot="segment"
      className={cn(
        "inline-flex h-9 w-fit items-center rounded-lg border border-border bg-muted p-[3px] text-muted-foreground",
        className
      )}
    >
      {options.map((opt) => {
        const active = opt.value === value
        return (
          <button
            key={opt.value}
            type="button"
            role="radio"
            aria-checked={active}
            disabled={opt.disabled}
            onClick={() => onValueChange(opt.value)}
            className={cn(
              "relative inline-flex h-full flex-1 items-center justify-center rounded-[5px] px-3 text-xs font-medium whitespace-nowrap transition-colors duration-150 outline-none focus-visible:ring-2 focus-visible:ring-ring/40 disabled:pointer-events-none disabled:opacity-50",
              active ? "text-foreground" : "text-muted-foreground hover:text-foreground"
            )}
          >
            {active && (
              <motion.span
                layoutId={`segment-${id}`}
                transition={{ duration: 0.18, ease: [0.23, 1, 0.32, 1] }}
                className="absolute inset-0 rounded-[5px] border border-border/80 bg-card"
                aria-hidden="true"
              />
            )}
            <span className="relative z-10 inline-flex items-center gap-1.5">
              {opt.label}
            </span>
          </button>
        )
      })}
    </div>
  )
}
