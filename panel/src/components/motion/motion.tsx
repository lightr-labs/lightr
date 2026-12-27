"use client";

import { MotionConfig, motion, type HTMLMotionProps } from "motion/react";
import type { ReactNode } from "react";

/** Strong UI ease-out curve for crisp, restrained interactions. */
export const MOTION_EASE = [0.23, 1, 0.32, 1] as const;

export function MotionProvider({ children }: { children: ReactNode }) {
  return (
    <MotionConfig
      reducedMotion="user"
      transition={{ duration: 0.18, ease: MOTION_EASE }}
    >
      {children}
    </MotionConfig>
  );
}

interface FadeInProps extends HTMLMotionProps<"div"> {
  delay?: number;
  offsetY?: number;
}

export function FadeIn({
  children,
  delay = 0,
  offsetY = 6,
  className,
  ...props
}: FadeInProps) {
  return (
    <motion.div
      initial={{ opacity: 0, y: offsetY }}
      animate={{ opacity: 1, y: 0 }}
      transition={{ duration: 0.2, delay, ease: MOTION_EASE }}
      className={className}
      {...props}
    >
      {children}
    </motion.div>
  );
}

interface SlidePanelProps extends HTMLMotionProps<"div"> {
  from?: "left" | "right" | "top" | "bottom";
}

export function SlidePanel({
  children,
  from = "left",
  className,
  ...props
}: SlidePanelProps) {
  const offset =
    from === "left"
      ? { x: -12, y: 0 }
      : from === "right"
        ? { x: 12, y: 0 }
        : from === "top"
          ? { x: 0, y: -12 }
          : { x: 0, y: 12 };

  return (
    <motion.div
      initial={{ opacity: 0, ...offset }}
      animate={{ opacity: 1, x: 0, y: 0 }}
      exit={{ opacity: 0, ...offset }}
      transition={{ duration: 0.2, ease: MOTION_EASE }}
      className={className}
      {...props}
    >
      {children}
    </motion.div>
  );
}
