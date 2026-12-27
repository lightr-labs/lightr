"use client";

import {
  Activity01Icon,
  ArrowLeft01Icon,
  ArrowUp02Icon,
  CommandLineIcon,
  Copy01Icon,
  Globe02Icon,
  Home03Icon,
  PlayIcon,
  RefreshIcon,
  ScrollIcon,
  Settings02Icon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { AttachDomains } from "@/components/domains/attach";
import { UpgradeDialog } from "@/components/databases/upgrade";
import { LogsPanel } from "@/components/live/logs";
import { QueryWorkbench } from "@/components/live/query";
import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { ResourceBackups } from "@/components/shared/backups";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EnvEditor } from "@/components/shared/envs";
import { DatabaseMark } from "@/components/shared/marks";
import { ResourceMetrics } from "@/components/shared/metrics";
import { MountsEditor } from "@/components/shared/mounts";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Segment } from "@/components/ui/segment";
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
  useMounts,
  useServiceConnection,
  useUpdateServiceLimits,
  type ServiceConnectionDTO,
} from "@/lib/api/platform";
import {
  useDeleteService,
  useDeployService,
  useDomainsWithTarget,
  useEnvs,
  useService,
  useServiceAction,
  useServiceJobs,
} from "@/lib/api/workloads";

export function DatabasePage({ id }: { id: string }) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: service, isLoading, error } = useService(id);
  const { data: conn } = useServiceConnection(id);
  const { data: domainMeta } = useDomainsWithTarget(id);
  const { data: jobs = [] } = useServiceJobs(id);
  const { data: envs = [] } = useEnvs(id);
  const { data: mounts = [] } = useMounts(id);
  const action = useServiceAction();
  const deploy = useDeployService();
  const update = useUpdateServiceLimits();
  const del = useDeleteService();

  const [tab, setTab] = useState("overview");
  const [consoleMode, setConsoleMode] = useState<"query" | "console" | "exec">("query");
  const [upgradeOpen, setUpgradeOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [showPass, setShowPass] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [draftEnv, setDraftEnv] = useState("");
  const [draftMem, setDraftMem] = useState("");
  const [draftCpu, setDraftCpu] = useState("");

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

  const domains = domainMeta?.domains ?? [];
  const serverIpv4 = domainMeta?.serverIpv4;
  const serverIpv6 = domainMeta?.serverIpv6;
  const serverHostname = domainMeta?.serverHostname;

  const displayName = service.name?.trim() || service.code || service.engine;
  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;
  const isRunning = service.state === "running" || service.state === "deploying";
  const svcMeta = service as typeof service & {
    restart_policy?: string;
    memory_mb?: number;
    cpu_limit?: number;
    db_version?: string;
    volume_path?: string;
    connection?: ServiceConnectionDTO;
  };
  const dbConn: ServiceConnectionDTO | null | undefined = conn ?? svcMeta.connection;
  const dbNameVal = dbConn?.database || dbConn?.db_name || "";
  const dbUserVal = dbConn?.username || "";
  const dbPassVal = dbConn?.password || "";
  const internalURI = dbConn?.internal_uri || dbConn?.internal_url || dbConn?.connection_url || "";
  const internalHTTPURI = dbConn?.internal_http_uri || dbConn?.internal_http_url || "";
  const externalURI = dbConn?.external_uri || dbConn?.external_url || dbConn?.external_domain_url || "";
  const externalIPURI = dbConn?.external_ip_uri || dbConn?.external_ip_url || "";
  const externalHTTPURI = dbConn?.external_http_uri || dbConn?.external_http_url || "";
  const maskURI = (uri: string) =>
    uri.replace(/:\/\/([^:@/]*):([^@/]+)@/, (_, u: string) => `://${u}:••••••@`);
  const versionLabel =
    service.image ||
    `${service.engine}:${dbConn?.version || svcMeta.db_version || "latest"}`;
  const effectiveName = draftName || displayName;
  const effectiveEnv = draftEnv || service.environment;
  const effectiveMem = draftMem || String(svcMeta.memory_mb || 512);
  const effectiveCpu = draftCpu || String(svcMeta.cpu_limit || 1);
  const latestBackup = jobs.find((j) => j.kind === "backup");
  const extActive = Boolean((dbConn?.external_enabled ?? dbConn?.expose_external) && dbConn?.external_port);

  const onStart = () => {
    void action
      .mutateAsync({ id: service.id, action: "start" })
      .then(() => toast.success("Started."))
      .catch((err) => {
        const msg = errorMessage(err);
        if (msg.toLowerCase().includes("no active container")) {
          toast.info("No container yet. Deploying database...");
          void deploy
            .mutateAsync({ id: service.id, noCache: false })
            .then(() => toast.success("Database deployment queued."))
            .catch((dErr) => toast.error(errorMessage(dErr)));
          return;
        }
        toast.error(msg);
      });
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      {/* Cohesive full-width resource header */}
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div className="flex min-w-0 items-center gap-3">
          <DatabaseMark engine={service.engine} size="md" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="truncate text-xl font-semibold tracking-tight text-foreground">
                {displayName}
              </h1>
              <StateBadge state={service.state} />
            </div>
            <p className="mt-0.5 truncate font-mono text-xs text-muted-foreground">
              {versionLabel} · {endpoint}
            </p>
          </div>
        </div>

        <div className="flex flex-wrap items-center gap-2">
          {!isRunning ? (
            <Button
              size="sm"
              loading={action.isPending || deploy.isPending}
              onClick={onStart}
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
          <Button variant="outline" size="sm" onClick={() => setUpgradeOpen(true)}>
            <HugeiconsIcon icon={ArrowUp02Icon} data-icon="inline-start" strokeWidth={1.75} />
            Upgrade
          </Button>
        </div>
      </div>

      {/* Exact 6-tab full-width workspace strip */}
      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview">
            <HugeiconsIcon icon={Home03Icon} className="size-3.5" strokeWidth={1.75} />
            Overview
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
        <TabsContent value="overview" className="pt-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Connection and credentials</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Installed engine</span>
                  <span className="truncate font-mono text-foreground">{versionLabel}</span>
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
                  <span className="shrink-0 text-muted-foreground">External TCP access</span>
                  <button
                    type="button"
                    onClick={() => setTab("domains")}
                    className="font-mono text-foreground hover:underline"
                  >
                    {extActive
                      ? `TCP :${dbConn?.external_port}${dbConn?.tls_enabled ? " (TLS)" : ""}`
                      : "Internal only"}
                  </button>
                </div>
                {dbNameVal && (
                  <div className="flex min-w-0 items-center justify-between gap-4">
                    <span className="shrink-0 text-muted-foreground">Database name</span>
                    <button
                      type="button"
                      onClick={() => {
                        void navigator.clipboard.writeText(dbNameVal);
                        toast.success("Database name copied.");
                      }}
                      className="inline-flex min-w-0 items-center gap-1.5 font-mono text-foreground hover:underline"
                    >
                      <span className="truncate">{dbNameVal}</span>
                      <HugeiconsIcon icon={Copy01Icon} className="size-3 shrink-0 text-muted-foreground" strokeWidth={1.75} />
                    </button>
                  </div>
                )}
                {dbUserVal && (
                  <div className="flex min-w-0 items-center justify-between gap-4">
                    <span className="shrink-0 text-muted-foreground">Username</span>
                    <button
                      type="button"
                      onClick={() => {
                        void navigator.clipboard.writeText(dbUserVal);
                        toast.success("Username copied.");
                      }}
                      className="inline-flex min-w-0 items-center gap-1.5 font-mono text-foreground hover:underline"
                    >
                      <span className="truncate">{dbUserVal}</span>
                      <HugeiconsIcon icon={Copy01Icon} className="size-3 shrink-0 text-muted-foreground" strokeWidth={1.75} />
                    </button>
                  </div>
                )}
                {dbPassVal && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Password</span>
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-foreground">
                        {showPass ? dbPassVal : "••••••••••••"}
                      </span>
                      <button
                        type="button"
                        className="text-[11px] text-muted-foreground hover:text-foreground"
                        onClick={() => setShowPass((v) => !v)}
                      >
                        {showPass ? "Hide" : "Show"}
                      </button>
                      <button
                        type="button"
                        aria-label="Copy password"
                        onClick={() => {
                          void navigator.clipboard.writeText(dbPassVal);
                          toast.success("Password copied.");
                        }}
                      >
                        <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                      </button>
                    </div>
                  </div>
                )}
                {internalURI && (
                  <div className="flex flex-col gap-1.5 border-t pt-3">
                    <div className="flex items-center justify-between">
                      <span className="font-medium text-foreground">Internal (Private Network)</span>
                      <div className="flex items-center gap-2">
                        {dbPassVal && (
                          <button
                            type="button"
                            className="text-[11px] text-muted-foreground hover:text-foreground"
                            onClick={() => setShowPass((v) => !v)}
                          >
                            {showPass ? "Hide" : "Show"}
                          </button>
                        )}
                        <button
                          type="button"
                          className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                          onClick={() => {
                            void navigator.clipboard.writeText(internalURI);
                            toast.success("Internal URI copied.");
                          }}
                        >
                          <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                          Copy
                        </button>
                      </div>
                    </div>
                    <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                      {showPass ? internalURI : maskURI(internalURI)}
                    </code>
                    {internalHTTPURI && (
                      <div className="flex flex-col gap-1 pt-1">
                        <div className="flex items-center justify-between">
                          <span className="text-[11px] text-muted-foreground">HTTP endpoint (8123)</span>
                          <button
                            type="button"
                            className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                            onClick={() => {
                              void navigator.clipboard.writeText(internalHTTPURI);
                              toast.success("HTTP URI copied.");
                            }}
                          >
                            <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                            Copy
                          </button>
                        </div>
                        <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                          {showPass ? internalHTTPURI : maskURI(internalHTTPURI)}
                        </code>
                      </div>
                    )}
                  </div>
                )}

                <div className="flex flex-col gap-1.5 border-t pt-3">
                  <div className="flex items-center justify-between">
                    <span className="font-medium text-foreground">External (Public Access)</span>
                    {!extActive && (
                      <button
                        type="button"
                        className="text-[11px] text-muted-foreground hover:text-foreground hover:underline"
                        onClick={() => setTab("domains")}
                      >
                        Enable in Domains
                      </button>
                    )}
                  </div>
                  {!extActive ? (
                    <div className="rounded border border-dashed px-2.5 py-2 text-[11px] text-muted-foreground">
                      External access is disabled. Database is reachable only inside its private organization network.
                    </div>
                  ) : (
                    <div className="flex flex-col gap-2">
                      {externalURI && (
                        <div className="flex flex-col gap-1">
                          <div className="flex items-center justify-between">
                            <span className="text-[11px] text-muted-foreground">
                              {dbConn?.external_domain
                                ? `Domain (${dbConn.external_domain}:${dbConn.external_port})`
                                : `Public IP (${dbConn?.external_host}:${dbConn?.external_port})`}
                            </span>
                            <button
                              type="button"
                              className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                              onClick={() => {
                                void navigator.clipboard.writeText(externalURI);
                                toast.success("External URI copied.");
                              }}
                            >
                              <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                              Copy
                            </button>
                          </div>
                          <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                            {showPass ? externalURI : maskURI(externalURI)}
                          </code>
                        </div>
                      )}
                      {externalIPURI && externalIPURI !== externalURI && (
                        <div className="flex flex-col gap-1">
                          <div className="flex items-center justify-between">
                            <span className="text-[11px] text-muted-foreground">
                              Public IP ({dbConn?.external_ip}:{dbConn?.external_port})
                            </span>
                            <button
                              type="button"
                              className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                              onClick={() => {
                                void navigator.clipboard.writeText(externalIPURI);
                                toast.success("External IP URI copied.");
                              }}
                            >
                              <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                              Copy
                            </button>
                          </div>
                          <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                            {showPass ? externalIPURI : maskURI(externalIPURI)}
                          </code>
                        </div>
                      )}
                      {externalHTTPURI && (
                        <div className="flex flex-col gap-1">
                          <div className="flex items-center justify-between">
                            <span className="text-[11px] text-muted-foreground">
                              HTTP endpoint ({dbConn?.external_host}:{dbConn?.external_port})
                            </span>
                            <button
                              type="button"
                              className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                              onClick={() => {
                                void navigator.clipboard.writeText(externalHTTPURI);
                                toast.success("External HTTP URI copied.");
                              }}
                            >
                              <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                              Copy
                            </button>
                          </div>
                          <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                            {showPass ? externalHTTPURI : maskURI(externalHTTPURI)}
                          </code>
                        </div>
                      )}
                      {!externalURI && !externalIPURI && (
                        <div className="rounded border border-dashed px-2.5 py-2 text-[11px] text-muted-foreground">
                          Port :{dbConn?.external_port} enabled. Attach a custom domain or configure host public IP detection.
                        </div>
                      )}
                    </div>
                  )}
                </div>
              </CardContent>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Active configuration</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Container status</span>
                  <StateBadge state={service.state} />
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Environment</span>
                  <span className="font-mono text-foreground">{service.environment}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Restart policy</span>
                  <span className="font-mono text-foreground">{svcMeta.restart_policy || "unless-stopped"}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Resources</span>
                  <span className="font-mono tabular-nums text-foreground">
                    {effectiveMem} MiB · {effectiveCpu} CPU
                  </span>
                </div>
                {(conn?.volume_path || svcMeta.volume_path) && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Volume mount</span>
                    <span className="font-mono text-foreground">{conn?.volume_path || svcMeta.volume_path}</span>
                  </div>
                )}
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Mounted volumes</span>
                  <span className="font-mono tabular-nums text-foreground">{mounts.length}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Environment variables</span>
                  <span className="font-mono tabular-nums text-foreground">{envs.length}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Latest backup</span>
                  {latestBackup ? (
                    <StateBadge state={latestBackup.status} />
                  ) : (
                    <span className="text-muted-foreground">None</span>
                  )}
                </div>
              </CardContent>
              <CardFooter className="flex-wrap gap-2 border-t py-3">
                <Button variant="outline" size="sm" onClick={() => setTab("console")}>
                  Open console
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("logs")}>
                  View logs
                </Button>
                <Button variant="outline" size="sm" onClick={() => setTab("settings")}>
                  Backups and settings
                </Button>
              </CardFooter>
            </Card>
          </div>
        </TabsContent>

        {/* 2. Domains & External TCP Access */}
        <TabsContent value="domains" className="pt-4">
          <AttachDomains
            serviceId={service.id}
            defaultPort={service.port}
            domains={domains}
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
            isDatabase
            connection={conn}
          />
        </TabsContent>

        {/* 3. Logs */}
        <TabsContent value="logs" className="pt-4">
          <LogsPanel initialServiceId={service.id} />
        </TabsContent>

        {/* 4. Console (SQL Query Workbench + DB CLI + Shell Terminal) */}
        <TabsContent value="console" className="flex flex-col gap-3 pt-4">
          <Segment
            ariaLabel="Console mode"
            value={consoleMode}
            onValueChange={(v) => setConsoleMode(v as "query" | "console" | "exec")}
            options={[
              { value: "query", label: "SQL Query" },
              { value: "console", label: "DB CLI" },
              { value: "exec", label: "Shell Terminal" },
            ]}
          />
          {consoleMode === "query" ? (
            <QueryWorkbench serviceId={service.id} engine={service.engine} />
          ) : (
            <TerminalPanel
              key={consoleMode}
              mode={consoleMode}
              initialServiceId={service.id}
              hidePicker
            />
          )}
        </TabsContent>

        {/* 5. Monitor */}
        <TabsContent value="monitor" className="pt-4">
          <ResourceMetrics serviceId={service.id} />
        </TabsContent>

        {/* 6. Settings (Backups, Credentials/Env, Mounts, Limits, Jobs, Upgrade, Delete) */}
        <TabsContent value="settings" className="flex flex-col gap-4 pt-4">
          <ResourceBackups serviceId={service.id} />

          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Resources and identity</CardTitle>
              </CardHeader>
              <CardContent className="grid grid-cols-1 gap-3 py-4 sm:grid-cols-2">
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
                  <Label className="text-xs">Memory limit (MB)</Label>
                  <Input
                    type="number"
                    min={64}
                    value={effectiveMem}
                    onChange={(e) => setDraftMem(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">CPU limit (cores)</Label>
                  <Input
                    type="number"
                    step="0.25"
                    min={0.25}
                    value={effectiveCpu}
                    onChange={(e) => setDraftCpu(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </CardContent>
              <CardFooter className="justify-end border-t py-3">
                <Button
                  size="sm"
                  loading={update.isPending}
                  onClick={() => {
                    void update
                      .mutateAsync({
                        id: service.id,
                        name: effectiveName.trim() || undefined,
                        environment: effectiveEnv.trim() || undefined,
                        memory_mb: Number.parseInt(effectiveMem, 10) || undefined,
                        cpu_limit: Number.parseFloat(effectiveCpu) || undefined,
                      })
                      .then(() => toast.success("Settings saved."))
                      .catch((err) => toast.error(errorMessage(err)));
                  }}
                >
                  Save changes
                </Button>
              </CardFooter>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Maintenance and danger zone</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-3 rounded-md border p-3">
                  <div>
                    <div className="font-medium text-foreground">Version upgrade</div>
                    <div className="text-[11px] text-muted-foreground">Current: {versionLabel}</div>
                  </div>
                  <Button variant="outline" size="sm" onClick={() => setUpgradeOpen(true)}>
                    Upgrade
                  </Button>
                </div>
                <div className="flex items-center justify-between gap-3 rounded-md border border-destructive/30 p-3">
                  <div>
                    <div className="font-medium text-destructive">Delete database</div>
                    <div className="text-[11px] text-muted-foreground">Removes container and metadata.</div>
                  </div>
                  <Button variant="destructive" size="sm" onClick={() => setDeleteOpen(true)}>
                    Delete
                  </Button>
                </div>
              </CardContent>
            </Card>
          </div>

          <EnvEditor serviceId={service.id} />
          <MountsEditor serviceId={service.id} />

          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Jobs history</CardTitle>
            </CardHeader>
            <CardContent className="p-0">
              {jobs.length === 0 ? (
                <div className="py-8 text-center text-xs text-muted-foreground">
                  No jobs yet
                </div>
              ) : (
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
              )}
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <UpgradeDialog service={upgradeOpen ? service : null} onClose={() => setUpgradeOpen(false)} />
      <ConfirmDialog
        open={deleteOpen}
        onOpenChange={setDeleteOpen}
        title="Delete database"
        description={`${displayName} (${service.code})`}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          void del
            .mutateAsync(service.id)
            .then(() => {
              toast.success("Database deleted.");
              router.push(href("/databases"));
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
