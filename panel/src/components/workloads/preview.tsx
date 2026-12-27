"use client";

import {
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useAssignMagicDomain } from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];

export function WorkloadPreview({
  serviceId,
  domains,
}: {
  serviceId: string;
  domains: Domain[];
}) {
  const { href } = useOrgContext();
  const magic = useAssignMagicDomain();
  const previews = domains.filter((d) => d.kind === "preview");

  return (
    <div className="flex flex-col gap-4">
      <Card className="gap-0 py-0">
        <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
          <div>
            <CardTitle className="text-sm font-semibold">Authenticated previews</CardTitle>
            <CardDescription className="text-xs">
              Preview URLs require an active signed-in workspace session and run under your wildcard preview domain.
            </CardDescription>
          </div>
          <Button
            size="sm"
            loading={magic.isPending}
            onClick={() => {
              void magic
                .mutateAsync(serviceId)
                .then((d) => toast.success(`Assigned ${d.hostname}`))
                .catch((err) => toast.error(errorMessage(err)));
            }}
          >
            <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Assign preview URL
          </Button>
        </CardHeader>
        <CardContent className="py-4">
          {previews.length === 0 ? (
            <div className="flex flex-col items-center gap-2 rounded-md border border-dashed py-8 text-xs text-muted-foreground">
              <HugeiconsIcon icon={Link01Icon} className="size-4" strokeWidth={1.5} />
              <span>No preview URLs assigned yet</span>
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {previews.map((d) => (
                <div
                  key={d.id}
                  className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 py-2.5 text-xs"
                >
                  <div className="flex min-w-0 items-center gap-2">
                    <a
                      href={`https://${d.hostname}`}
                      target="_blank"
                      rel="noreferrer"
                      className="truncate font-mono font-medium text-foreground hover:underline"
                    >
                      https://{d.hostname}
                    </a>
                    <button
                      type="button"
                      aria-label="Copy preview URL"
                      onClick={() => {
                        void navigator.clipboard.writeText(`https://${d.hostname}`);
                        toast.success("Copied.");
                      }}
                    >
                      <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                    </button>
                  </div>
                  <div className="flex items-center gap-2">
                    <StateBadge state={d.dns_status || "pending"} />
                    <StateBadge state={d.ssl_status || "pending"} />
                  </div>
                </div>
              ))}
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button variant="outline" size="sm" asChild>
            <Link href={href("/domains/preview")}>Configure wildcard domain</Link>
          </Button>
        </CardFooter>
      </Card>
    </div>
  );
}
