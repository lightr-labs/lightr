"use client";

import {
  Activity01Icon,
  ArrowLeft01Icon,
  CommandLineIcon,
  Copy01Icon,
  EyeIcon,
  Globe02Icon,
  Home03Icon,
  Key01Icon,
  PlayIcon,
  RefreshIcon,
  Rocket01Icon,
  ScrollIcon,
  Settings02Icon,
  Shield01Icon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useQueryClient } from "@tanstack/react-query";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { HttpAccessPanel } from "@/components/domains/access";
import { AttachDomains } from "@/components/domains/attach";
import { LogsPanel } from "@/components/live/logs";
import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EnvEditor } from "@/components/shared/envs";
import { RuntimeMark } from "@/components/shared/marks";
import { ResourceMetrics } from "@/components/shared/metrics";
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
import { WorkloadPreview } from "@/components/workloads/preview";
import { errorMessage } from "@/lib/api/errors";
import { useCancelJob, useMounts, useUpdateServiceLimits } from "@/lib/api/platform";
import {
  useActivateBuild,
  useBuilds,
  useDeleteService,
  useDeployService,
  useDetectService,
  useDomainsWithTarget,
  useEnvs,
  useRules,
  useService,
  useServiceAction,
  useServiceJobs,
} from "@/lib/api/workloads";
import { BUILD_ENGINES } from "@/lib/learning";

export function WorkloadPage({ id }: { id: string }) {
  const qc = useQueryClient();
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: service, isLoading, error } = useService(id);
  const { data: buildData } = useBuilds(id);
  const { data: serviceJobs = [] } = useServiceJobs(id);
  const { data: domainMeta } = useDomainsWithTarget(id);
  const prevStateRef = useRef<string | undefined>(undefined);
  useEffect(() => {
    const cur = service?.state;
    const prev = prevStateRef.current;
    prevStateRef.current = cur;
    if (
      prev &&
      cur &&
      prev !== cur &&
      (prev === "queued" || prev === "building" || prev === "deploying" || prev === "restarting") &&
      (cur === "running" || cur === "failed" || cur === "stopped")
    ) {
      void qc.invalidateQueries({ queryKey: ["domains"] });
      void qc.invalidateQueries({ queryKey: ["domains-meta"] });
      void qc.invalidateQueries({ queryKey: ["builds"] });
      void qc.invalidateQueries({ queryKey: ["service-jobs"] });
      void qc.invalidateQueries({ queryKey: ["jobs"] });
    }
  }, [qc, service?.state]);
  const { data: envs = [] } = useEnvs(id);
  const { data: mounts = [] } = useMounts(id);
  const { data: rules = [] } = useRules();
  const action = useServiceAction();
  const deploy = useDeployService();
  const cancelJob = useCancelJob();
  const detect = useDetectService();
  const activate = useActivateBuild(id);
  const update = useUpdateServiceLimits();
  const del = useDeleteService();

  const [tab, setTab] = useState("overview");
  const [activeLogJobId, setActiveLogJobId] = useState("");
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [draftEnv, setDraftEnv] = useState("");
  const [draftEngine, setDraftEngine] = useState("");
  const [draftPort, setDraftPort] = useState("");
  const [draftAutoPort, setDraftAutoPort] = useState<boolean | null>(null);
  const [draftRestart, setDraftRestart] = useState("");

  if (isLoading) {
    return (
      <div className="flex flex-col gap-4">
        <Skeleton className="h-10 w-64" />
        <Skeleton className="h-9 w-full" />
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
          <Link href={href("/projects")}>
            <HugeiconsIcon icon={ArrowLeft01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Projects
          </Link>
        </Button>
        <div className="w-full rounded-lg border border-dashed py-12 text-center font-mono text-xs text-muted-foreground">
          {error ? errorMessage(error) : "Project not found."}
        </div>
      </div>
    );
  }

  const domains = domainMeta?.domains ?? [];
  const serverIpv4 = domainMeta?.serverIpv4;
  const serverIpv6 = domainMeta?.serverIpv6;
  const serverHostname = domainMeta?.serverHostname;

  const domainIdSet = new Set(domains.map((d) => d.id));
  const serviceRuleCount = rules.filter((r) => r.domain_id && domainIdSet.has(r.domain_id) && r.enabled).length;
  const previewDomains = domains.filter((d) => d.kind === "preview");

  const svcMeta = service as typeof service & {
    restart_policy?: string;
    queued_job_id?: string;
    queue_position?: number;
  };
  const displayName = service.name?.trim() || service.code;
  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;
  const isRunning =
    service.state === "running" ||
    service.state === "deploying" ||
    service.state === "redeploying";
  const builds = buildData?.builds ?? [];
  const activeDeployJob = serviceJobs.find(
    (j) => j.status === "running" && (j.kind === "deploy" || j.kind === "rollback"),
  );
  const queuedJobs = serviceJobs.filter((j) => j.status === "queued" && (j.kind === "deploy" || j.kind === "rollback"));
  const queuePos = svcMeta.queue_position || queuedJobs[0]?.queue_position || 0;
  const queuedJobId = svcMeta.queued_job_id || queuedJobs[0]?.id || "";
  const headerState =
    activeDeployJob && service.state === "running"
      ? "redeploying"
      : service.state;
  const effectiveName = draftName || displayName;
  const effectiveEnv = draftEnv || service.environment;
  const effectiveEngine = draftEngine || service.engine;
  const effectiveAutoPort = draftAutoPort ?? service.auto_port;
  const effectivePort = draftPort || String(service.port || "");
  const effectiveRestart = draftRestart || svcMeta.restart_policy || "unless-stopped";

  const triggerDeploy = () => {
    void deploy
      .mutateAsync({ id: service.id })
      .then((res) => {
        setActiveLogJobId(res.id);
        setTab("logs");
        toast.success(
          res.queue_position && res.queue_position > 0
            ? `Deploy queued (#${res.queue_position}) — on hold.`
            : "Deploy started.",
        );
      })
      .catch((err) => toast.error(errorMessage(err)));
  };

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
      });
      toast.success("Settings saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      {/* Cohesive full-width resource header */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex min-w-0 items-center gap-3">
          <RuntimeMark runtime={service.engine} size="md" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="truncate text-xl font-semibold tracking-tight text-foreground">
                {displayName}
              </h1>
              <StateBadge state={headerState} queuePosition={queuePos} />
              {queuePos > 0 && headerState !== "queued" && (
                <StateBadge state="queued" queuePosition={queuePos} />
              )}
              {queuePos > 0 && (
                <span className="text-xs text-muted-foreground">On hold</span>
              )}
            </div>
            <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">
              {service.engine} · {endpoint}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!isRunning ? (
            <Button
              size="sm"
              loading={action.isPending}
              onClick={() => {
                void action
                  .mutateAsync({ id: service.id, action: "start" })
                  .then((res) => {
                    const meta = res as typeof res & { queued_job_id?: string; queue_position?: number };
                    if (
                      res.state === "building" ||
                      res.state === "deploying" ||
                      res.state === "queued"
                    ) {
                      if (meta.queued_job_id) setActiveLogJobId(meta.queued_job_id);
                      setTab("logs");
                      toast.success(
                        meta.queue_position && meta.queue_position > 0
                          ? `Build queued (#${meta.queue_position}) — on hold.`
                          : "Build started.",
                      );
                    } else {
                      toast.success("Started.");
                    }
                  })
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
          {queuedJobId && (
            <Button
              variant="outline"
              size="sm"
              disabled={cancelJob.isPending}
              onClick={() => {
                void cancelJob
                  .mutateAsync(queuedJobId)
                  .then(() => toast.success("Queued deploy canceled."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              Cancel queued
            </Button>
          )}
          <Button
            variant={isRunning ? "default" : "outline"}
            size="sm"
            loading={deploy.isPending}
            onClick={triggerDeploy}
          >
            <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" strokeWidth={1.75} />
            {queuePos > 0 ? `Deploy (#${queuePos} queued)` : "Deploy"}
          </Button>
        </div>
      </div>

      {/* Exact 9-tab full-width workspace strip */}
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview">
            <HugeiconsIcon icon={Home03Icon} className="size-3.5" strokeWidth={1.75} />
            Overview
          </TabsTrigger>
          <TabsTrigger value="preview">
            <HugeiconsIcon icon={EyeIcon} className="size-3.5" strokeWidth={1.75} />
            Preview
          </TabsTrigger>
          <TabsTrigger value="environment">
            <HugeiconsIcon icon={Key01Icon} className="size-3.5" strokeWidth={1.75} />
            Environment
          </TabsTrigger>
          <TabsTrigger value="access">
            <HugeiconsIcon icon={Shield01Icon} className="size-3.5" strokeWidth={1.75} />
            HTTP Access
          </TabsTrigger>
          <TabsTrigger value="domains">
            <HugeiconsIcon icon={Globe02Icon} className="size-3.5" strokeWidth={1.75} />
            Domains
          </TabsTrigger>
          <TabsTrigger value="logs">
            <HugeiconsIcon icon={ScrollIcon} className="size-3.5" strokeWidth={1.75} />
            Logs
          </TabsTrigger>
          <TabsTrigger value="console">
            <HugeiconsIcon icon={CommandLineIcon} className="size-3.5" strokeWidth={1.75} />
            Console
          </TabsTrigger>
          <TabsTrigger value="monitor">
            <HugeiconsIcon icon={Activity01Icon} className="size-3.5" strokeWidth={1.75} />
            Monitor
          </TabsTrigger>
          <TabsTrigger value="settings">
            <HugeiconsIcon icon={Settings02Icon} className="size-3.5" strokeWidth={1.75} />
            Settings
          </TabsTrigger>
        </TabsList>

        {/* 1. Config-First Overview */}
        <TabsContent value="overview" className="flex flex-col gap-4 pt-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Runtime and endpoints</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Builder</span>
                  <span className="font-mono text-foreground">{service.engine}</span>
                </div>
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
                  <span className="shrink-0 text-muted-foreground">Active domains</span>
                  <button
                    type="button"
                    onClick={() => setTab("domains")}
                    className="font-mono text-foreground hover:underline"
                  >
                    {domains.length > 0 ? domains[0]?.hostname : "None configured"}
                  </button>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Preview URLs</span>
                  <button
                    type="button"
                    onClick={() => setTab("preview")}
                    className="font-mono tabular-nums text-foreground hover:underline"
                  >
                    {previewDomains.length}
                  </button>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Port mode</span>
                  <span className="font-mono text-foreground">
                    {service.auto_port ? "auto" : `pinned:${service.port}`}
                  </span>
                </div>
                {service.image && (
                  <div className="flex min-w-0 items-center justify-between gap-4">
                    <span className="shrink-0 text-muted-foreground">Image</span>
                    <span className="truncate font-mono text-foreground">{service.image}</span>
                  </div>
                )}
              </CardContent>
              <CardFooter className="flex-wrap gap-2 border-t py-3">
                <Button variant="outline" size="sm" onClick={() => setTab("domains")}>
                  Domains
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("preview")}>
                  Preview
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("access")}>
                  HTTP Access
                </Button>
              </CardFooter>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Active configuration</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Container status</span>
                  <div className="flex flex-wrap items-center gap-2">
                    <StateBadge state={service.state} queuePosition={queuePos} />
                    {queuePos > 0 && service.state !== "queued" && (
                      <StateBadge state="queued" queuePosition={queuePos} />
                    )}
                    {queuedJobId && (
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-6 px-2 text-[11px]"
                        disabled={cancelJob.isPending}
                        onClick={() => {
                          void cancelJob
                            .mutateAsync(queuedJobId)
                            .then(() => toast.success("Queued deploy canceled."))
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      >
                        Cancel
                      </Button>
                    )}
                  </div>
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
                  <span className="text-muted-foreground">Environment variables</span>
                  <span className="font-mono tabular-nums text-foreground">{envs.length}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Mounted volumes</span>
                  <span className="font-mono tabular-nums text-foreground">{mounts.length}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Active HTTP access rules</span>
                  <span className="font-mono tabular-nums text-foreground">{serviceRuleCount}</span>
                </div>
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
                  Logs
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("console")}>
                  Console
                </Button>
              </CardFooter>
            </Card>
          </div>
        </TabsContent>

        {/* 2. Preview */}
        <TabsContent value="preview" className="pt-4">
          <WorkloadPreview
            serviceId={service.id}
            service={service}
            domains={domains}
            onDeploy={triggerDeploy}
            deployPending={deploy.isPending}
            startPending={action.isPending}
            onStart={() => {
              void action
                .mutateAsync({ id: service.id, action: "start" })
                .then((res) => {
                  const meta = res as typeof res & { queued_job_id?: string; queue_position?: number };
                  if (
                    res.state === "building" ||
                    res.state === "deploying" ||
                    res.state === "queued"
                  ) {
                    if (meta.queued_job_id) setActiveLogJobId(meta.queued_job_id);
                    setTab("logs");
                    toast.success(
                      meta.queue_position && meta.queue_position > 0
                        ? `Build queued (#${meta.queue_position}) — on hold.`
                        : "Build started.",
                    );
                  } else {
                    toast.success("Started.");
                  }
                })
                .catch((err) => toast.error(errorMessage(err)));
            }}
          />
        </TabsContent>

        {/* 3. Environment */}
        <TabsContent value="environment" className="pt-4">
          <EnvEditor serviceId={service.id} />
        </TabsContent>

        {/* 4. HTTP Access */}
        <TabsContent value="access" className="pt-4">
          <HttpAccessPanel
            domains={domains}
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
          />
        </TabsContent>

        {/* 5. Domains */}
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

        {/* 6. Logs */}
        <TabsContent value="logs" className="pt-4">
          <LogsPanel
            key={activeLogJobId || "auto"}
            initialServiceId={service.id}
            initialJobId={activeLogJobId || undefined}
            hasContainer={Boolean(service.container_id)}
            serviceState={service.state}
            onRetryDeploy={triggerDeploy}
            retryDeployPending={deploy.isPending}
          />
        </TabsContent>

        {/* 7. Console */}
        <TabsContent value="console" className="pt-4">
          <TerminalPanel mode="exec" initialServiceId={service.id} hidePicker />
        </TabsContent>

        {/* 8. Monitor */}
        <TabsContent value="monitor" className="pt-4">
          <ResourceMetrics serviceId={service.id} />
        </TabsContent>

        {/* 9. Settings */}
        <TabsContent value="settings" className="flex flex-col gap-4 pt-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Workload settings</CardTitle>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 py-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-5">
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

          <MountsEditor serviceId={service.id} />

          {(queuedJobs.length > 0 || builds.length > 0) && (
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Deployments and rollback</CardTitle>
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
                    {queuedJobs.map((qj) => (
                      <TableRow key={qj.id}>
                        <TableCell className="py-2 font-mono text-xs">
                          {qj.commit_sha ? qj.commit_sha.slice(0, 7) : qj.id.slice(0, 8)}
                        </TableCell>
                        <TableCell className="py-2">
                          <div className="flex flex-wrap items-center gap-2">
                            <StateBadge state="queued" queuePosition={qj.queue_position} />
                            <span className="text-[11px] text-muted-foreground">On hold</span>
                          </div>
                        </TableCell>
                        <TableCell className="py-2 text-right">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 text-[11px]"
                            disabled={cancelJob.isPending}
                            onClick={() => {
                              void cancelJob
                                .mutateAsync(qj.id)
                                .then(() => toast.success("Queued deploy canceled."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Cancel
                          </Button>
                        </TableCell>
                      </TableRow>
                    ))}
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
                                  .then((res) =>
                                    toast.success(
                                      res.queue_position && res.queue_position > 0
                                        ? `Build queued (#${res.queue_position}) — on hold.`
                                        : "Build started.",
                                    ),
                                  )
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
      </Tabs>

      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete project"
        description={`${displayName} (${service.code})`}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          void del
            .mutateAsync(service.id)
            .then(() => {
              toast.success("Project deleted.");
              router.push(href("/projects"));
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
