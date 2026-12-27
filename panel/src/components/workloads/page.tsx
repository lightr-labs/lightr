"use client";

import {
  ArrowLeft01Icon,
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
  PlayIcon,
  RefreshIcon,
  Rocket01Icon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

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
import {
  useActivateBuild,
  useAssignMagicDomain,
  useBuilds,
  useDeployService,
  useDetectService,
  useRotateHook,
  useService,
  useServiceAction,
} from "@/lib/api/workloads";

export function WorkloadPage({ id }: { id: string }) {
  const { href } = useOrgContext();
  const { data: service, isLoading, error } = useService(id);
  const { data: buildData } = useBuilds(id);
  const action = useServiceAction();
  const deploy = useDeployService();
  const detect = useDetectService();
  const magic = useAssignMagicDomain();
  const rotateHook = useRotateHook();
  const activate = useActivateBuild(id);
  const [hookToken, setHookToken] = useState<string | null>(null);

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
          <Link href={href("/workloads")}>
            <HugeiconsIcon icon={ArrowLeft01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Workloads
          </Link>
        </Button>
        <div className="w-full rounded-lg border border-dashed py-12 text-center font-mono text-xs text-muted-foreground">
          {error ? errorMessage(error) : "Workload not found."}
        </div>
      </div>
    );
  }

  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;
  const builds = buildData?.builds ?? [];

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex min-w-0 items-center gap-3">
          <Button variant="ghost" size="icon-sm" asChild aria-label="Back to workloads">
            <Link href={href("/workloads")}>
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
          <Button
            size="sm"
            loading={deploy.isPending}
            onClick={() => {
              void deploy
                .mutateAsync({ id: service.id })
                .then(() => toast.success("Deploy queued."))
                .catch((err) => toast.error(errorMessage(err)));
            }}
          >
            <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Deploy
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link href={href(`/live/logs?service=${service.id}`)}>Logs</Link>
          </Button>
          <Button variant="outline" size="sm" asChild>
            <Link href={href(`/live/terminal?service=${service.id}`)}>Terminal</Link>
          </Button>
        </div>
      </div>

      <Tabs defaultValue="config">
        <TabsList>
          <TabsTrigger value="config">Config</TabsTrigger>
          <TabsTrigger value="env">Env</TabsTrigger>
          <TabsTrigger value="builds">Builds</TabsTrigger>
        </TabsList>

        <TabsContent value="config" className="flex flex-col gap-4 pt-4">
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
            <Button
              size="sm"
              variant="outline"
              loading={detect.isPending}
              onClick={() => {
                void detect
                  .mutateAsync(service.id)
                  .then((res) => toast.success(res.engine ? `Detected: ${res.engine}` : "Detected runtime."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              Detect
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={magic.isPending}
              onClick={() => {
                void magic
                  .mutateAsync(service.id)
                  .then((d) => toast.success(d.hostname))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" strokeWidth={1.75} />
              Magic domain
            </Button>
            <Button
              size="sm"
              variant="outline"
              disabled={rotateHook.isPending}
              onClick={() => {
                void rotateHook
                  .mutateAsync(service.id)
                  .then((res) => {
                    if (typeof res.token === "string") setHookToken(res.token);
                    toast.success("Hook rotated.");
                  })
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={Link01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Rotate hook
            </Button>
          </div>

          <Card className="max-w-2xl gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Runtime metadata</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-2.5 py-4 text-xs">
              <div className="flex items-center justify-between gap-4">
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
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Builder</span>
                <span className="font-mono">{service.engine}</span>
              </div>
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Environment</span>
                <span className="font-mono">{service.environment}</span>
              </div>
              <div className="flex items-center justify-between gap-4">
                <span className="text-muted-foreground">Port mode</span>
                <span className="font-mono">
                  {service.auto_port ? "auto" : `pinned:${service.port}`}
                </span>
              </div>
              {service.image && (
                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Image</span>
                  <span className="truncate font-mono">{service.image}</span>
                </div>
              )}
              <div className="flex min-w-0 items-center justify-between gap-4">
                <span className="shrink-0 text-muted-foreground">ID</span>
                <span className="truncate font-mono">{service.id}</span>
              </div>
            </CardContent>
          </Card>

          {hookToken && (
            <div className="flex max-w-2xl items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 font-mono text-[11px]">
              <span className="truncate">/v1/hooks/{hookToken}</span>
              <Button
                size="icon-xs"
                variant="ghost"
                aria-label="Copy webhook path"
                onClick={() => {
                  void navigator.clipboard.writeText(`/v1/hooks/${hookToken}`);
                  toast.success("Copied.");
                }}
              >
                <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
              </Button>
            </div>
          )}
        </TabsContent>

        <TabsContent value="env" className="max-w-3xl pt-4">
          <EnvEditor serviceId={service.id} />
        </TabsContent>

        <TabsContent value="builds" className="max-w-3xl pt-4">
          {builds.length === 0 ? (
            <div className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
              No builds
            </div>
          ) : (
            <div className="rounded-lg border bg-card shadow-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Build</TableHead>
                    <TableHead className="h-8 text-xs">Status</TableHead>
                    <TableHead className="h-8 text-right text-xs">Action</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {builds.map((b) => (
                    <TableRow key={b.job_id}>
                      <TableCell className="py-2 font-mono text-xs">
                        {b.commit_sha ? b.commit_sha.slice(0, 7) : b.job_id.slice(0, 8)}
                      </TableCell>
                      <TableCell className="py-2">
                        <StateBadge state={b.status} />
                      </TableCell>
                      <TableCell className="py-2 text-right">
                        {!b.active && (
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 text-[11px]"
                            onClick={() => {
                              void activate
                                .mutateAsync(b.job_id)
                                .then(() => toast.success("Build queued."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Activate
                          </Button>
                        )}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>
      </Tabs>
    </FadeIn>
  );
}
