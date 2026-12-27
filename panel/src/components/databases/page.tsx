"use client";

import {
  ArrowLeft01Icon,
  ArrowUp02Icon,
  CloudUploadIcon,
  Copy01Icon,
  Globe02Icon,
  PlayIcon,
  RefreshIcon,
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
import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EnvEditor } from "@/components/shared/envs";
import { DatabaseMark } from "@/components/shared/marks";
import { MountsEditor } from "@/components/shared/mounts";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { useServiceConnection, useUpdateServiceLimits } from "@/lib/api/platform";
import {
  useDeleteService,
  useDeployService,
  useDomainsWithTarget,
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
  const action = useServiceAction();
  const deploy = useDeployService();
  const update = useUpdateServiceLimits();
  const del = useDeleteService();

  const [tab, setTab] = useState("overview");
  const [consoleMode, setConsoleMode] = useState<"console" | "exec">("console");
  const [upgradeOpen, setUpgradeOpen] = useState(false);
  const [deleteOpen, setDeleteOpen] = useState(false);
  const [backupBusy, setBackupBusy] = useState(false);
  const [showPass, setShowPass] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [draftEnv, setDraftEnv] = useState("");
  const [draftMem, setDraftMem] = useState("");
  const [draftCpu, setDraftCpu] = useState("");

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
  };
  const versionLabel =
    service.image ||
    `${service.engine}${conn?.version || svcMeta.db_version ? `:${conn?.version || svcMeta.db_version}` : ""}`;
  const effectiveName = draftName || displayName;
  const effectiveEnv = draftEnv || service.environment;
  const effectiveMem = draftMem || String(svcMeta.memory_mb || 512);
  const effectiveCpu = draftCpu || String(svcMeta.cpu_limit || 1);
  const latestBackup = jobs.find((j) => j.kind === "backup");
  const latestJob = jobs[0];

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

  const onRestart = () => {
    void action
      .mutateAsync({ id: service.id, action: "restart" })
      .then(() => toast.success("Restarted."))
      .catch((err) => toast.error(errorMessage(err)));
  };

  const onStop = () => {
    void action
      .mutateAsync({ id: service.id, action: "stop" })
      .then(() => toast.success("Stopped."))
      .catch((err) => toast.error(errorMessage(err)));
  };

  const runBackup = async () => {
    setBackupBusy(true);
    try {
      const res = await fetch(
        `/api/engine/v1/services/${encodeURIComponent(service.id)}/backup`,
        { method: "POST", credentials: "same-origin" },
      );
      if (!res.ok) {
        const text = await res.text();
        let errMsg = `HTTP ${res.status}`;
        try {
          const body = JSON.parse(text) as { error?: string } | null;
          if (body?.error) errMsg = body.error;
        } catch {
          if (text.trim()) errMsg = text.trim();
        }
        throw new Error(errMsg);
      }
      toast.success("Backup queued.");
    } catch (err) {
      toast.error(errorMessage(err));
    } finally {
      setBackupBusy(false);
    }
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      {/* Cohesive full-width resource header */}
      <div className="flex flex-wrap items-center justify-between gap-4">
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
                onClick={onRestart}
              >
                <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" strokeWidth={1.75} />
                Restart
              </Button>
              <Button
                variant="outline"
                size="sm"
                disabled={action.isPending}
                onClick={onStop}
              >
                <HugeiconsIcon icon={StopIcon} data-icon="inline-start" strokeWidth={1.75} />
                Stop
              </Button>
            </>
          )}
          <Button
            variant="outline"
            size="sm"
            loading={backupBusy}
            onClick={() => void runBackup()}
          >
            <HugeiconsIcon icon={CloudUploadIcon} data-icon="inline-start" strokeWidth={1.75} />
            Backup
          </Button>
          <Button variant="outline" size="sm" onClick={() => setUpgradeOpen(true)}>
            <HugeiconsIcon icon={ArrowUp02Icon} data-icon="inline-start" strokeWidth={1.75} />
            Upgrade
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

        <TabsContent value="overview" className="pt-4">
          <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Connection and credentials</CardTitle>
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
                  <span className="shrink-0 text-muted-foreground">Public access</span>
                  {domains.length > 0 ? (
                    <button
                      type="button"
                      onClick={() => setTab("domains")}
                      className="inline-flex min-w-0 items-center gap-1.5 font-mono text-foreground hover:underline"
                    >
                      <HugeiconsIcon icon={Globe02Icon} className="size-3 shrink-0 text-status-connected" strokeWidth={1.75} />
                      <span className="truncate">{domains[0]?.hostname}</span>
                    </button>
                  ) : conn?.expose_external && conn?.external_port ? (
                    <button
                      type="button"
                      onClick={() => setTab("domains")}
                      className="font-mono text-foreground hover:underline"
                    >
                      TCP :{conn.external_port}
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

                {conn?.db_name && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Database name</span>
                    <span className="font-mono text-foreground">{conn.db_name}</span>
                  </div>
                )}

                {conn?.username && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Username</span>
                    <span className="font-mono text-foreground">{conn.username}</span>
                  </div>
                )}

                {conn?.password && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Password</span>
                    <div className="flex items-center gap-2">
                      <span className="font-mono text-foreground">
                        {showPass ? conn.password : "••••••••••••"}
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
                          void navigator.clipboard.writeText(conn.password ?? "");
                          toast.success("Password copied.");
                        }}
                      >
                        <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                      </button>
                    </div>
                  </div>
                )}

                {conn?.connection_url ? (
                  <div className="flex flex-col gap-1.5 border-t pt-3">
                    <div className="flex items-center justify-between">
                      <span className="text-muted-foreground">Connection string</span>
                      <button
                        type="button"
                        className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                        onClick={() => {
                          void navigator.clipboard.writeText(conn.connection_url ?? "");
                          toast.success("Connection string copied.");
                        }}
                      >
                        <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                        Copy
                      </button>
                    </div>
                    <code className="block truncate rounded border bg-muted/40 px-2.5 py-1.5 font-mono text-[11px]">
                      {showPass
                        ? conn.connection_url
                        : conn.connection_url.replace(/:([^:@/]+)@/, ":••••••@")}
                    </code>
                  </div>
                ) : conn === null ? (
                  <div className="rounded-md border border-dashed px-3 py-2 text-[11px] text-muted-foreground">
                    Update the remote engine binary to expose live credentials and full connection strings.
                  </div>
                ) : null}
              </CardContent>
            </Card>

            <Card className="gap-0 py-0">
              <CardHeader className="border-b py-3.5">
                <CardTitle>Runtime and operations</CardTitle>
              </CardHeader>
              <CardContent className="flex flex-col gap-3 py-4 text-xs">
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Engine version</span>
                  <span className="font-mono text-foreground">{versionLabel}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Environment</span>
                  <span className="font-mono text-foreground">{service.environment}</span>
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Restart policy</span>
                  <span className="font-mono text-foreground">{svcMeta.restart_policy || "unless-stopped"}</span>
                </div>
                {conn?.network && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Isolated network</span>
                    <span className="font-mono text-foreground">{conn.network}</span>
                  </div>
                )}
                {(conn?.volume_path || svcMeta.volume_path) && (
                  <div className="flex items-center justify-between gap-4">
                    <span className="text-muted-foreground">Volume path</span>
                    <span className="font-mono text-foreground">{conn?.volume_path || svcMeta.volume_path}</span>
                  </div>
                )}
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Latest backup</span>
                  {latestBackup ? (
                    <StateBadge state={latestBackup.status} />
                  ) : (
                    <span className="text-muted-foreground">None</span>
                  )}
                </div>
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Recent job</span>
                  {latestJob ? (
                    <span className="inline-flex items-center gap-2">
                      <span className="font-mono text-muted-foreground">{latestJob.kind}</span>
                      <StateBadge state={latestJob.status} />
                    </span>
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
                <Button variant="outline" size="sm" onClick={() => setTab("domains")}>
                  Manage domains
                </Button>
              </CardFooter>
            </Card>
          </div>
        </TabsContent>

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

        <TabsContent value="console" className="flex flex-col gap-3 pt-4">
          <div className="inline-flex w-fit items-center gap-1 rounded-md border bg-muted/40 p-1">
            <Button
              size="sm"
              variant={consoleMode === "console" ? "secondary" : "ghost"}
              className="h-7 px-3 text-xs"
              onClick={() => setConsoleMode("console")}
            >
              DB Console
            </Button>
            <Button
              size="sm"
              variant={consoleMode === "exec" ? "secondary" : "ghost"}
              className="h-7 px-3 text-xs"
              onClick={() => setConsoleMode("exec")}
            >
              Shell Terminal
            </Button>
          </div>
          <TerminalPanel
            key={consoleMode}
            mode={consoleMode}
            initialServiceId={service.id}
            hidePicker
          />
        </TabsContent>

        <TabsContent value="logs" className="pt-4">
          <LogsPanel initialServiceId={service.id} />
        </TabsContent>

        <TabsContent value="settings" className="flex flex-col gap-4 pt-4">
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
                <CardTitle>Maintenance and upgrade</CardTitle>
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
                <div className="flex items-center justify-between gap-3 rounded-md border p-3">
                  <div>
                    <div className="font-medium text-foreground">Snapshot backup</div>
                    <div className="text-[11px] text-muted-foreground">
                      {latestBackup ? `Last status: ${latestBackup.status}` : "No backups yet"}
                    </div>
                  </div>
                  <Button variant="outline" size="sm" loading={backupBusy} onClick={() => void runBackup()}>
                    Run backup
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
              <CardTitle>Jobs and backup history</CardTitle>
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
