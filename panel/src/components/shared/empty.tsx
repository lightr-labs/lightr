import { HugeiconsIcon } from "@hugeicons/react";
import type { IconSvgElement } from "@hugeicons/react";
import type { ReactNode } from "react";

export function EmptyState({
  icon,
  title,
  action,
}: {
  icon: IconSvgElement;
  title: string;
  action?: ReactNode;
}) {
  return (
    <div className="flex flex-col items-center justify-center gap-3 rounded-lg border border-dashed py-12 text-center">
      <HugeiconsIcon
        icon={icon}
        className="size-5 text-muted-foreground"
        strokeWidth={1.5}
      />
      <p className="text-sm font-medium text-foreground">{title}</p>
      {action}
    </div>
  );
}
