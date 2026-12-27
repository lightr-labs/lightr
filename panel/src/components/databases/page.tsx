"use client";

import {
  ArrowLeft01Icon,
  ArrowUp02Icon,
  Copy01Icon,
  PlayIcon,
  RefreshIcon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import { UpgradeDialog } from "@/components/databases/upgrade";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { EnvEditor } from "@/components/shared/envs";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { errorMessage } from "@/lib/api/errors";
import { useService, useServiceAction, useServiceJobs } from "@/lib/api/workloads";

export function DatabasePage({ id }: { id: string }) {
  const { href } = useOrgContext();
  const { data: service, isLoading, error } = useService(id);
  const { data: jobs = [] } = useServiceJobs(id);
  const action = useServiceAction();
  const [upgradeOpen, setUpgradeOpen] = useState(false);

  if (isLoading) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-8 w-48" />
        <Skeleton className="h-48 w-full rounded-lg" />
      </div>
    );
  }

  if (error || !service) {
    return (
      <div className="flex flex-col items-start gap-3">
        <Button variant="ghost" size="sm" asChild>
          <Link href={href("/databases")}>
            <HugeiconsIcon icon={ArrowLeft01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Databases
          </Link>
        </Button>
        <div className="w-full rounded-lg border border-dashed py-12 text-center font-mono text-xs text-muted-foreground">
          {error ? errorMessage(error) : "Database not found."}
        </div>
      </div>
    );
  }

  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <Button variant="ghost" size="icon-sm" asChild aria-label="Back to databases">
            <Link href={href("/databases")}>
              <HugeiconsIcon icon={ArrowLeft01Icon} className="size-4" strokeWidth={1.75} />
            </Link>
          </Button>
          <div className="min-w-0">
            <div className="flex items-center gap-2.5">
              <h1 className="truncate text-lg font-semibold tracking-tight">{service.name}</h1>
              <StateBadge state={service.state} />
            </div>
            <p className="truncate font-mono text-xs text-muted-foreground">{endpoint}</p>
          </div>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <Button size="sm" onClick={() => setUpgradeOpen(true)}>
            <HugeiconsIcon icon={ArrowUp02Icon} data-icon="inline-start" strokeWidth={1.75} />
            Upgrade
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link href={href(`/live/logs?service=${service.id}`)}>Logs</Link>
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link href={href(`/live/console?service=${service.id}`)}>Console</Link>
          </Button>
        </div>
      </div>

      <Tabs defaultValue="overview">
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="env">Env</TabsTrigger>
          <TabsTrigger value="jobs">Jobs</TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="flex flex-col gap-4 pt-4">
          <div className="flex flex-wrap gap-2">
            <Button
              size="sm"
              variant="outline"
              disabled={action.isPending}
              onClick={() => {
                void action
                  .mutateAsync({ id: service.id, action: "start" })
                  .then(() => toast.success("Started."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" strokeWidth={1.75} />
              Start
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={action.isPending}
              onClick={() => {
                void action
                  .mutateAsync({ id: service.id, action: "restart" })
                  .then(() => toast.success("Restarted."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" strokeWidth={1.75} />
              Restart
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={action.isPending}
              onClick={() => {
                void action
                  .mutateAsync({ id: service.id, action: "stop" })
                  .then(() => toast.success("Stopped."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={StopIcon} data-icon="inline-start" strokeWidth={1.75} />
              Stop
            </Button>
          </div>

          <Card className="max-w-2xl gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Connection</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 py-4 text-xs">
              <div className="flex min-w-0 items-center justify-between gap-4">
                <span className="shrink-0 text-muted-foreground">Endpoint</span>
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(endpoint);
                    toast.success("Copied.");
                  }}
                  className="inline-flex min-w-0 items-center gap-1.5 font-mono hover:underline"
                >
                  <span className="truncate">{endpoint}</span>
                  <HugeiconsIcon icon={Copy01Icon} className="size-3 shrink-0 text-muted-foreground" strokeWidth={1.75} />
                </button>
              </div>
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Engine</span>
                <span className="font-mono">{service.engine}</span>
              </div>
              {service.image && (
                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Image</span>
                  <span className="truncate font-mono">{service.image}</span>
                </div>
              )}
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Credentials</span>
                <span className="font-mono">{service.has_password ? "configured" : "none"}</span>
              </div>
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="env" className="max-w-3xl pt-4">
          <EnvEditor serviceId={service.id} />
        </TabsContent>

        <TabsContent value="jobs" className="max-w-3xl pt-4">
          {jobs.length === 0 ? (
            <div className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
              No jobs
            </div>
          ) : (
            <div className="rounded-lg border bg-card shadow-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Job</TableHead>
                    <TableHead className="h-8 text-xs">Kind</TableHead>
                    <TableHead className="h-8 text-xs">Status</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {jobs.map((j) => (
                    <TableRow key={j.id}>
                      <TableCell className="py-2 font-mono text-xs">{j.id.slice(0, 8)}</TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">{j.kind}</TableCell>
                      <TableCell className="py-2"><StateBadge state={j.status} /></TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>
      </Tabs>

      <UpgradeDialog service={upgradeOpen ? service : null} onClose={() => setUpgradeOpen(false)} />
    </FadeIn>
  );
}
