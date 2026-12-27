"use client";

import { Moon02Icon, Sun03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useTheme } from "next-themes";
import { useSyncExternalStore, type ReactNode } from "react";

import { FadeIn } from "@/components/motion/motion";
import { BrandMark } from "@/components/shell/brand";
import { Button } from "@/components/ui/button";
import { BRAND_NAME } from "@/lib/brand";

const emptySubscribe = () => () => {};

function useMounted() {
  return useSyncExternalStore(
    emptySubscribe,
    () => true,
    () => false,
  );
}

interface AuthFrameProps {
  panelVersion: string;
  title: string;
  description: string;
  children: ReactNode;
  footer?: ReactNode;
}

export function AuthFrame({
  panelVersion,
  title,
  description,
  children,
  footer,
}: AuthFrameProps) {
  const { resolvedTheme, setTheme } = useTheme();
  const mounted = useMounted();

  return (
    <div className="flex min-h-screen w-full flex-col bg-background text-foreground">
      <header className="flex h-14 shrink-0 items-center justify-between border-b px-5">
        <Link
          href="/"
          className="inline-flex items-center transition-opacity hover:opacity-80"
          aria-label={BRAND_NAME}
        >
          <BrandMark />
        </Link>
        <div className="flex items-center gap-2">
          <span className="font-mono text-[11px] text-muted-foreground">
            v{panelVersion}
          </span>
          <Button
            variant="ghost"
            size="icon"
            className="size-8 active:scale-[0.97] motion-reduce:transform-none"
            onClick={() => setTheme(resolvedTheme === "dark" ? "light" : "dark")}
            aria-label="Toggle theme"
          >
            <HugeiconsIcon
              icon={mounted && resolvedTheme === "dark" ? Sun03Icon : Moon02Icon}
              className="size-4"
              strokeWidth={1.75}
            />
          </Button>
        </div>
      </header>

      <main className="flex flex-1 items-center justify-center px-4 py-10">
        <FadeIn className="flex w-full max-w-md flex-col gap-5">
          <div className="flex flex-col gap-1">
            <h1 className="text-xl font-semibold tracking-tight text-foreground">{title}</h1>
            <p className="text-xs text-muted-foreground">{description}</p>
          </div>
          {children}
          {footer && (
            <div className="flex items-center justify-between text-xs text-muted-foreground">
              {footer}
            </div>
          )}
        </FadeIn>
      </main>
    </div>
  );
}
