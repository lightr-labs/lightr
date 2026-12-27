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
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { AttachDomains } from "@/components/domains/attach";
import { LogsPanel } from "@/components/live/logs";
import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EnvEditor } from "@/components/shared/envs";
import { MountsEditor } from "@/components/shared/mounts";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { Skeleton } from "@/components/ui/skeleton";
import { Switch } from "@/components/ui/switch";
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
import { useUpdateServiceLimits } from "@/lib/api/platform";
import {
  useActivateBuild,
  useAssignMagicDomain,
  useBuilds,
  useDeleteService,
  useDeployService,
  useDetectService,
  useDomainsWithTarget,
  useRotateHook,
  useService,
  useServiceAction,
} from "@/lib/api/workloads";
import { BUILD_ENGINES } from "@/lib/learning";

export function WorkloadPage({ id }: { id: string }) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: service, isLoading, error } = useService(id);
  const { data: buildData } = useBuilds(id);
  const { data: domainMeta } = useDomainsWithTarget(id);
  const action = useServiceAction();
  const deploy = useDeployService();
  const detect = useDetectService();
  const magic = useAssignMagicDomain();
  const rotateHook = useRotateHook();
  const activate = useActivateBuild(id);
  const update = useUpdateServiceLimits();
  const del = useDeleteService();

  const [tab, setTab] = useState("overview");
  const [hookToken, setHookToken] = useState<string | null>(null);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [draftEnv, setDraftEnv] = useState("");
  const [draftEngine, setDraftEngine] = useState("");
  const [draftPort, setDraftPort] = useState("");
  const [draftAutoPort, setDraftAutoPort] = useState<boolean | null>(null);
  const [draftRestart, setDraftRestart] = useState("");
  const [draftMem, setDraftMem] = useState("");
  const [draftCpu, setDraftCpu] = useState("");
  const [draftPids, setDraftPids] = useState("");

  if (isLoading) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-10 w-64" />
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <Skeleton className="h-56 w-full rounded-lg" />
          <Skeleton className="h-56 w-full rounded-lg" />
        </div>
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

  const domains = domainMeta?.domains ?? [];
  const serverIpv4 = domainMeta?.serverIpv4;
  const serverIpv6 = domainMeta?.serverIpv6;
  const serverHostname = domainMeta?.serverHostname;

  const svcMeta = service as typeof service & {
    restart_policy?: string;
    memory_mb?: number;
    cpu_limit?: number;
    pids_limit?: number;
  };
  const displayName = service.name?.trim() || service.code;
  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;
  const isRunning = service.state === "running" || service.state === "deploying";
  const builds = buildData?.builds ?? [];
  const effectiveName = draftName || displayName;
  const effectiveEnv = draftEnv || service.environment;
  const effectiveEngine = draftEngine || service.engine;
  const effectiveAutoPort = draftAutoPort ?? service.auto_port;
  const effectivePort = draftPort || String(service.port || "");
  const effectiveRestart = draftRestart || svcMeta.restart_policy || "unless-stopped";
  const effectiveMem = draftMem || String(svcMeta.memory_mb || 512);
  const effectiveCpu = draftCpu || String(svcMeta.cpu_limit || 1);
  const effectivePids = draftPids || String(svcMeta.pids_limit || 256);

  const saveSettings = async () => {
    try {
      await update.mutateAsync({
        id: service.id,
        name: effectiveName.trim() || undefined,
        environment: effectiveEnv.trim() || undefined,
        engine: effectiveEngine || undefined,
        auto_port: effectiveAutoPort,
        port: effectiveAutoPort ? 0 : Number.parseInt(effectivePort, 10) || service.port,
        restart_policy: effectiveRestart,
        memory_mb: Number.parseInt(effectiveMem, 10) || undefined,
        cpu_limit: Number.parseFloat(effectiveCpu) || undefined,
        pids_limit: Number.parseInt(effectivePids, 10) || undefined,
      });
      toast.success("Settings saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      {/* Cohesive full-width resource header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2.5">
            <h1 className="truncate text-xl font-semibold tracking-tight text-foreground">
              {displayName}
            </h1>
            <StateBadge state={service.state} />
          </div>
          <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">
            {service.engine} · {endpoint}
          </p>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!isRunning ? (
            <Button
              size="sm"
              loading={action.isPending}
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
          ) : (
            <>
              <Button
                variant="outline"
                size="sm"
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
                variant="outline"
                size="sm"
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
            </>
          )}
          <Button
            variant={isRunning ? "default" : "outline"}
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
        </div>
      </div>

      {/* 5 cohesive tabs */}
      <Tabs value={tab} onValueChange={setTab} className="w-full">
        <div className="overflow-x-auto pb-0.5">
          <TabsList>
            <TabsTrigger value="overview">Overview</TabsTrigger>
            <TabsTrigger value="domains">Domains</TabsTrigger>
            <TabsTrigger value="console">Console</TabsTrigger>
            <TabsTrigger value="logs">Logs</TabsTrigger>
            <TabsTrigger value="settings">Settings</TabsTrigger>
          </TabsList>
        </div>

        <TabsContent value="overview" className="flex flex-col gap-4 pt-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Endpoints and access</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Internal endpoint</span>
                  <button
                    type="button"
                    onClick={() => {
                      void navigator.clipboard.writeText(endpoint);
                      toast.success("Copied.");
                    }}
                    className="inline-flex min-w-0 items-center gap-1.5 font-mono text-foreground hover:underline"
                  >
                    <span className="truncate">{endpoint}</span>
                    <HugeiconsIcon icon={Copy01Icon} className="size-3 shrink-0 text-muted-foreground" strokeWidth={1.75} />
                  </button>
                </div>

                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Public domain</span>
                  {domains.length > 0 ? (
                    <button
                      type="button"
                      onClick={() => setTab("domains")}
                      className="inline-flex min-w-0 items-center gap-1.5 font-mono text-foreground hover:underline"
                    >
                      <HugeiconsIcon icon={Globe02Icon} className="size-3 shrink-0 text-status-connected" strokeWidth={1.75} />
                      <span className="truncate">{domains[0]?.hostname}</span>
                    </button>
                  ) : (
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-6 px-2 text-[11px]"
                      onClick={() => setTab("domains")}
                    >
                      Add domain
                    </Button>
                  )}
                </div>

                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Port mode</span>
                  <span className="font-mono text-foreground">
                    {service.auto_port ? "auto" : `pinned:${service.port}`}
                  </span>
                </div>

                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Service ID</span>
                  <span className="truncate font-mono text-foreground">{service.id}</span>
                </div>

                {hookToken && (
                  <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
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
              </CardContent>
              <CardFooter className="flex-wrap gap-2 border-t py-3">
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
                  Rotate webhook
                </Button>
              </CardFooter>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Runtime and deployments</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Builder</span>
                  <span className="font-mono text-foreground">{service.engine}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Environment</span>
                  <span className="font-mono text-foreground">{service.environment}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Restart policy</span>
                  <span className="font-mono text-foreground">{effectiveRestart}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Resource limits</span>
                  <span className="font-mono text-foreground">
                    {effectiveMem} MiB · {effectiveCpu} CPU · {effectivePids} PIDs
                  </span>
                </div>
                {service.image && (
                  <div className="flex min-w-0 items-center justify-between gap-4">
                    <span className="shrink-0 text-muted-foreground">Image</span>
                    <span className="truncate font-mono text-foreground">{service.image}</span>
                  </div>
                )}
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Latest build</span>
                  {builds[0] ? (
                    <StateBadge state={builds[0].status} />
                  ) : (
                    <span className="text-muted-foreground">None</span>
                  )}
                </div>
              </CardContent>
              <CardFooter className="flex-wrap gap-2 border-t py-3">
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
                  Detect runtime
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("logs")}>
                  View logs
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("console")}>
                  Open console
                </Button>
              </CardFooter>
            </Card>
          </div>

          {builds.length > 0 && (
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Recent deployments</CardTitle>
              </CardHeader>
              <CardContent className="p-0">
                <Table>
                  <TableHeader>
                    <TableRow>
                      <TableHead className="h-8 text-xs">Build</TableHead>
                      <TableHead className="h-8 text-xs">Status</TableHead>
                      <TableHead className="h-8 text-right text-xs">Action</TableHead>
                    </TableRow>
                  </TableHeader>
                  <TableBody>
                    {builds.slice(0, 10).map((b) => (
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
              </CardContent>
            </Card>
          )}
        </TabsContent>

        <TabsContent value="domains" className="pt-4">
          <AttachDomains
            serviceId={service.id}
            defaultPort={service.port}
            domains={domains}
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
          />
        </TabsContent>

        <TabsContent value="console" className="pt-4">
          <TerminalPanel mode="exec" initialServiceId={service.id} hidePicker />
        </TabsContent>

        <TabsContent value="logs" className="pt-4">
          <LogsPanel initialServiceId={service.id} />
        </TabsContent>

        <TabsContent value="settings" className="flex flex-col gap-4 pt-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Workload settings</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 py-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Name</Label>
                  <Input
                    value={effectiveName}
                    onChange={(e) => setDraftName(e.target.value)}
                    className="h-8 text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Environment</Label>
                  <Input
                    value={effectiveEnv}
                    onChange={(e) => setDraftEnv(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Builder</Label>
                  <Select value={effectiveEngine} onValueChange={setDraftEngine}>
                    <SelectTrigger size="sm" className="w-full font-mono text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        {BUILD_ENGINES.map((eng) => (
                          <SelectItem key={eng} value={eng} className="font-mono text-xs">
                            {eng}
                          </SelectItem>
                        ))}
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Port</Label>
                  <Input
                    disabled={effectiveAutoPort}
                    value={effectivePort}
                    onChange={(e) => setDraftPort(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Restart policy</Label>
                  <Select value={effectiveRestart} onValueChange={setDraftRestart}>
                    <SelectTrigger size="sm" className="w-full font-mono text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        <SelectItem value="unless-stopped" className="font-mono text-xs">unless-stopped</SelectItem>
                        <SelectItem value="always" className="font-mono text-xs">always</SelectItem>
                        <SelectItem value="on-failure" className="font-mono text-xs">on-failure</SelectItem>
                        <SelectItem value="no" className="font-mono text-xs">no</SelectItem>
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Memory (MiB)</Label>
                  <Input
                    type="number"
                    min={64}
                    value={effectiveMem}
                    onChange={(e) => setDraftMem(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">CPU (cores)</Label>
                  <Input
                    type="number"
                    step="0.25"
                    min={0.25}
                    value={effectiveCpu}
                    onChange={(e) => setDraftCpu(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">PIDs limit</Label>
                  <Input
                    type="number"
                    min={32}
                    value={effectivePids}
                    onChange={(e) => setDraftPids(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <div className="flex items-center justify-between rounded-md border px-3 py-2 text-xs">
                <span>Auto-detect exposed port</span>
                <Switch checked={effectiveAutoPort} onCheckedChange={setDraftAutoPort} />
              </div>
            </CardContent>
            <CardFooter className="justify-between border-t py-3">
              <Button variant="destructive" size="sm" onClick={() => setDeleteOpen(true)}>
                Delete workload
              </Button>
              <Button size="sm" loading={update.isPending} onClick={() => void saveSettings()}>
                Save changes
              </Button>
            </CardFooter>
          </Card>

          <EnvEditor serviceId={service.id} />
          <MountsEditor serviceId={service.id} />
        </TabsContent>
      </Tabs>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete workload"
        description={`${displayName} (${service.code})`}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          void del
            .mutateAsync(service.id)
            .then(() => {
              toast.success("Workload deleted.");
              router.push(href("/workloads"));
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
