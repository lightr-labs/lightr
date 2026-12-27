"use client";

import {
  ArrowUp02Icon,
  Copy01Icon,
  PlayIcon,
  RefreshIcon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { EnvEditor } from "@/components/shared/envs";
import { Button } from "@/components/ui/button";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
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
import type { components } from "@/lib/api/schema";
import { useServiceAction, useServiceJobs } from "@/lib/api/workloads";

type Service = components["schemas"]["ServiceDTO"];

function JobsTab({ serviceId }: { serviceId: string }) {
  const { data: jobs = [], isLoading } = useServiceJobs(serviceId);

  if (isLoading) return <p className="text-xs text-muted-foreground">Loading...</p>;
  if (jobs.length === 0) {
    return (
      <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
        No jobs
      </div>
    );
  }
  return (
    <div className="rounded-lg border">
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
  );
}

export function DatabaseDetail({
  service,
  onClose,
  onUpgrade,
}: {
  service: Service | null;
  onClose: () => void;
  onUpgrade: (sv: Service) => void;
}) {
  const action = useServiceAction();
  if (!service) return null;

  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;

  return (
    <Sheet open={Boolean(service)} onOpenChange={(o) => !o && onClose()}>
      <SheetContent side="right" className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader className="border-b pb-4">
          <div className="flex items-center justify-between gap-3 pr-6">
            <SheetTitle className="truncate text-base font-semibold">{service.name}</SheetTitle>
            <StateBadge state={service.state} />
          </div>
          <SheetDescription className="font-mono text-xs">{endpoint}</SheetDescription>
        </SheetHeader>

        <Tabs defaultValue="overview" className="px-4 pt-4">
          <TabsList className="grid w-full grid-cols-3">
            <TabsTrigger value="overview">Overview</TabsTrigger>
            <TabsTrigger value="env">Env</TabsTrigger>
            <TabsTrigger value="jobs">Jobs</TabsTrigger>
          </TabsList>

          <TabsContent value="overview" className="flex flex-col gap-4 py-4">
            <div className="flex flex-wrap gap-2">
              <Button size="sm" onClick={() => onUpgrade(service)}>
                <HugeiconsIcon icon={ArrowUp02Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Upgrade
              </Button>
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
                <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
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
                <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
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
                <HugeiconsIcon icon={StopIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Stop
              </Button>
            </div>

            <div className="flex flex-col gap-2.5 rounded-lg border p-3 text-xs">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Endpoint</span>
                <button
                  type="button"
                  onClick={() => {
                    void navigator.clipboard.writeText(endpoint);
                    toast.success("Copied.");
                  }}
                  className="inline-flex items-center gap-1.5 font-mono hover:underline"
                >
                  {endpoint}
                  <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                </button>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Engine</span>
                <span className="font-mono">{service.engine}</span>
              </div>
              {service.image && (
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Image</span>
                  <span className="truncate font-mono">{service.image}</span>
                </div>
              )}
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Env</span>
                <span className="font-mono">{service.environment}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Credentials</span>
                <span className="font-mono">{service.has_password ? "encrypted" : "none"}</span>
              </div>
            </div>
          </TabsContent>

          <TabsContent value="env" className="py-4">
            <EnvEditor serviceId={service.id} />
          </TabsContent>

          <TabsContent value="jobs" className="py-4">
            <JobsTab serviceId={service.id} />
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  );
}
