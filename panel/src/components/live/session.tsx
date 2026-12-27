"use client";

import Link from "next/link";

import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { useOrgContext } from "@/components/shell/context";

export function TerminalSession({
  mode,
  title,
  backHref,
  backLabel,
  serviceId,
  nodeId,
}: {
  mode: "exec" | "console" | "node";
  title: string;
  backHref: string;
  backLabel: string;
  serviceId?: string;
  nodeId?: string;
}) {
  const { href } = useOrgContext();

  return (
    <FadeIn className="flex flex-col gap-4 pb-6">
      <div className="flex flex-col gap-1">
        <Link
          href={href(backHref)}
          className="w-fit font-mono text-[11px] text-muted-foreground transition-colors hover:text-foreground"
        >
          {backLabel}
        </Link>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">
          {title}
        </h1>
      </div>

      <TerminalPanel
        mode={mode}
        initialServiceId={serviceId}
        nodeId={nodeId}
        hidePicker
        autoConnect
      />
    </FadeIn>
  );
}
