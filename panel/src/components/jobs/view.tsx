"use client";

import {
  Add01Icon,
  Clock01Icon,
  Delete02Icon,
  Edit02Icon,
  FileScriptIcon,
  PlayIcon,
  RefreshIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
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
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import {
  type QueueConfigDTO,
  type ScheduleDTO,
  useCancelJob,
  useCreateSchedule,
  useDeleteSchedule,
  useJobLogs,
  useJobs,
  useJobsConfig,
  useRetryJob,
  useSchedules,
  useTriggerSchedule,
  useUpdateJobsConfig,
  useUpdateSchedule,
} from "@/lib/api/platform";

const SCHEDULE_KINDS = [
  { value: "exec", label: "exec", desc: "Run command inside service" },
  { value: "backup", label: "backup", desc: "Scheduled database/service backup" },
  { value: "http", label: "http", desc: "SSRF-safe HTTP webhook" },
  { value: "prune", label: "prune", desc: "Clean unused images and cache" },
  { value: "reconcile", label: "reconcile", desc: "Reconcile runtime state and proxy" },
  { value: "state", label: "state", desc: "Periodic state snapshot" },
  { value: "oneoff", label: "oneoff", desc: "Single scheduled execution" },
] as const;

function JobLogsDialog({
  jobId,
  onClose,
}: {
  jobId: string | null;
  onClose: () => void;
}) {
  const { data, isLoading } = useJobLogs(jobId);

  return (
    <Dialog open={Boolean(jobId)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-3xl">
        <DialogHeader>
          <DialogTitle className="font-mono text-sm">
            Job logs {jobId ? `(${jobId.slice(0, 8)})` : ""}
          </DialogTitle>
          <DialogDescription className="text-xs">
            Persisted output lines from the engine job runner.
          </DialogDescription>
        </DialogHeader>
        <div className="max-h-[420px] overflow-auto rounded-md border bg-neutral-950 p-3 font-mono text-[11px] leading-relaxed text-neutral-100">
          {isLoading ? (
            <div className="text-neutral-400">Loading logs...</div>
          ) : !data || data.lines.length === 0 ? (
            <div className="text-neutral-400">No log output recorded for this job.</div>
          ) : (
            data.lines.map((ln, idx) => (
              <div key={idx} className="flex gap-2 whitespace-pre-wrap break-words">
                {ln.ts && (
                  <span className="shrink-0 text-neutral-500">
                    {ln.ts.slice(11, 19)}
                  </span>
                )}
                <span
                  className={
                    ln.stream === "stderr" ? "text-amber-300" : "text-neutral-100"
                  }
                >
                  {ln.line}
                </span>
              </div>
            ))
          )}
        </div>
        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>
            Close
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function QueueConfigPanel() {
  const { data: cfg, isLoading } = useJobsConfig();
  const update = useUpdateJobsConfig();

  const [draft, setDraft] = useState<QueueConfigDTO | null>(null);
  const current: QueueConfigDTO = draft ?? cfg ?? {
    concurrency: 1,
    timeout_sec: 900,
    max_retries: 0,
    backoff_sec: 30,
    retention_days: 14,
    max_history: 500,
  };

  const setNum = (field: keyof QueueConfigDTO, raw: string) => {
    const parsed = Number.parseInt(raw, 10);
    setDraft({
      ...current,
      [field]: Number.isFinite(parsed) ? parsed : 0,
    });
  };

  const onSave = async () => {
    try {
      const saved = await update.mutateAsync(current);
      setDraft(saved);
      toast.success("Queue configuration saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  if (isLoading) {
    return (
      <div className="flex flex-col gap-2">
        <Skeleton className="h-44 w-full" />
      </div>
    );
  }

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-3.5">
        <CardTitle className="text-sm font-semibold">Queue and retention policy</CardTitle>
        <CardDescription className="text-xs">
          Tune worker concurrency, execution timeouts, retry backoff, and persisted run history.
        </CardDescription>
      </CardHeader>
      <CardContent className="grid grid-cols-1 gap-4 py-4 sm:grid-cols-2 lg:grid-cols-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-concurrency" className="text-xs">Worker concurrency (1–8)</Label>
          <Input
            id="jc-concurrency"
            type="number"
            min={1}
            max={8}
            value={current.concurrency}
            onChange={(e) => setNum("concurrency", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-timeout" className="text-xs">Timeout (seconds)</Label>
          <Input
            id="jc-timeout"
            type="number"
            min={10}
            max={86400}
            value={current.timeout_sec}
            onChange={(e) => setNum("timeout_sec", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-retries" className="text-xs">Max retries</Label>
          <Input
            id="jc-retries"
            type="number"
            min={0}
            max={10}
            value={current.max_retries}
            onChange={(e) => setNum("max_retries", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-backoff" className="text-xs">Retry backoff (seconds)</Label>
          <Input
            id="jc-backoff"
            type="number"
            min={5}
            max={3600}
            value={current.backoff_sec}
            onChange={(e) => setNum("backoff_sec", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-retention" className="text-xs">Log retention (days)</Label>
          <Input
            id="jc-retention"
            type="number"
            min={1}
            max={365}
            value={current.retention_days}
            onChange={(e) => setNum("retention_days", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="jc-history" className="text-xs">Max history entries</Label>
          <Input
            id="jc-history"
            type="number"
            min={50}
            max={10000}
            value={current.max_history}
            onChange={(e) => setNum("max_history", e.target.value)}
            className="h-8 text-xs tabular-nums"
          />
        </div>
      </CardContent>
      <CardFooter className="justify-between border-t py-3">
        <span className="text-[11px] text-muted-foreground">
          Default concurrency is 1 (strict FIFO deploy queue).
        </span>
        <Button size="sm" loading={update.isPending} onClick={() => void onSave()}>
          Save configuration
        </Button>
      </CardFooter>
    </Card>
  );
}

export function JobsView({
  initialTab = "jobs",
}: {
  initialTab?: "jobs" | "cron" | "config";
}) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: jobs = [], isLoading: jobsLoading } = useJobs();
  const { data: schedules = [], isLoading: schedLoading } = useSchedules();
  const cancel = useCancelJob();
  const retry = useRetryJob();
  const createSched = useCreateSchedule();
  const updateSched = useUpdateSchedule();
  const deleteSched = useDeleteSchedule();
  const triggerSched = useTriggerSchedule();

  const [name, setName] = useState("");
  const [cron, setCron] = useState("0 * * * *");
  const [kind, setKind] = useState("exec");
  const [command, setCommand] = useState("");
  const [logJobId, setLogJobId] = useState<string | null>(null);
  const [editTarget, setEditTarget] = useState<ScheduleDTO | null>(null);
  const [editName, setEditName] = useState("");
  const [editCron, setEditCron] = useState("");
  const [editCmd, setEditCmd] = useState("");

  const onCreateSched = async () => {
    if (!name.trim() || !cron.trim()) return;
    try {
      await createSched.mutateAsync({
        name: name.trim(),
        cron: cron.trim(),
        kind,
        command: command.trim() || undefined,
        enabled: true,
      });
      setName("");
      setCommand("");
      toast.success("Schedule created.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const openEdit = (s: ScheduleDTO) => {
    setEditTarget(s);
    setEditName(s.name);
    setEditCron(s.cron);
    setEditCmd(s.command ?? "");
  };

  const onSaveEdit = async () => {
    if (!editTarget) return;
    try {
      await updateSched.mutateAsync({
        id: editTarget.id,
        name: editName.trim() || editTarget.name,
        cron: editCron.trim() || editTarget.cron,
        command: editCmd.trim() || undefined,
      });
      setEditTarget(null);
      toast.success("Schedule updated.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Jobs</h1>
      </div>

      <Tabs
        value={initialTab}
        onValueChange={(next) => {
          router.replace(href(next === "jobs" ? "/jobs" : `/jobs/${next}`), { scroll: false });
        }}
      >
        <TabsList>
          <TabsTrigger value="jobs">Queue &amp; Runs</TabsTrigger>
          <TabsTrigger value="cron">Schedules</TabsTrigger>
          <TabsTrigger value="config">Configuration</TabsTrigger>
        </TabsList>

        <TabsContent value="jobs" className="pt-4">
          <div className="overflow-x-auto rounded-lg border bg-card shadow-card">
            {jobsLoading ? (
              <div className="flex flex-col gap-2 p-3">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </div>
            ) : jobs.length === 0 ? (
              <div className="py-12 text-center text-xs text-muted-foreground">No jobs</div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Job</TableHead>
                    <TableHead className="h-8 text-xs">Kind</TableHead>
                    <TableHead className="h-8 text-xs">Status</TableHead>
                    <TableHead className="h-8 text-xs">Created</TableHead>
                    <TableHead className="h-8 text-right text-xs">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {jobs.map((j) => (
                    <TableRow key={j.id}>
                      <TableCell className="py-2 font-mono text-xs">{j.id.slice(0, 8)}</TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">{j.kind}</TableCell>
                      <TableCell className="py-2">
                        <div className="flex flex-wrap items-center gap-2">
                          <StateBadge state={j.status} queuePosition={j.queue_position} />
                          {j.status === "queued" && (
                            <span className="text-[11px] text-muted-foreground">On hold</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                        {j.created_at ? j.created_at.slice(0, 19).replace("T", " ") : "—"}
                      </TableCell>
                      <TableCell className="py-2 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            size="sm"
                            variant="ghost"
                            className="h-7 px-2 text-[11px]"
                            onClick={() => setLogJobId(j.id)}
                          >
                            <HugeiconsIcon icon={FileScriptIcon} className="size-3.5" strokeWidth={1.75} />
                            Logs
                          </Button>
                          {(j.status === "failed" || j.status === "cancelled") && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="h-7 px-2 text-[11px]"
                              disabled={retry.isPending}
                              onClick={() => {
                                void retry
                                  .mutateAsync(j.id)
                                  .then(() => toast.success("Retry queued."))
                                  .catch((err) => toast.error(errorMessage(err)));
                              }}
                            >
                              <HugeiconsIcon icon={RefreshIcon} className="size-3" strokeWidth={1.75} />
                              Retry
                            </Button>
                          )}
                          {(j.status === "running" || j.status === "queued") && (
                            <Button
                              size="sm"
                              variant="outline"
                              className="h-7 px-2 text-[11px]"
                              disabled={cancel.isPending}
                              onClick={() => {
                                void cancel
                                  .mutateAsync(j.id)
                                  .then(() =>
                                    toast.success(
                                      j.status === "queued" ? "Queued deploy canceled." : "Canceled.",
                                    ),
                                  )
                                  .catch((err) => toast.error(errorMessage(err)));
                              }}
                            >
                              Cancel
                            </Button>
                          )}
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>
        </TabsContent>

        <TabsContent value="cron" className="flex flex-col gap-4 pt-4">
          <div className="grid grid-cols-1 gap-2 rounded-lg border bg-card p-3 shadow-card sm:grid-cols-2 lg:grid-cols-5">
            <Input
              placeholder="Schedule name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="h-8 text-xs"
            />
            <Input
              placeholder="0 * * * *"
              value={cron}
              onChange={(e) => setCron(e.target.value)}
              className="h-8 font-mono text-xs"
            />
            <Select value={kind} onValueChange={setKind}>
              <SelectTrigger size="sm" className="w-full font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {SCHEDULE_KINDS.map((k) => (
                    <SelectItem key={k.value} value={k.value} className="text-xs">
                      <span className="font-mono font-medium">{k.label}</span>
                      <span className="ml-2 text-[10.5px] text-muted-foreground">{k.desc}</span>
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <Input
              placeholder={kind === "http" ? "https://example.com/hook" : "Command or target"}
              value={command}
              onChange={(e) => setCommand(e.target.value)}
              className="h-8 font-mono text-xs"
            />
            <Button
              size="sm"
              disabled={!name.trim() || !cron.trim()}
              loading={createSched.isPending}
              onClick={() => void onCreateSched()}
            >
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Add schedule
            </Button>
          </div>

          <div className="overflow-x-auto rounded-lg border bg-card shadow-card">
            {schedLoading ? (
              <div className="flex flex-col gap-2 p-3">
                <Skeleton className="h-8 w-full" />
              </div>
            ) : schedules.length === 0 ? (
              <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
                <HugeiconsIcon icon={Clock01Icon} className="size-4" strokeWidth={1.5} />
                No schedules
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Name</TableHead>
                    <TableHead className="h-8 text-xs">Cron</TableHead>
                    <TableHead className="h-8 text-xs">Kind</TableHead>
                    <TableHead className="h-8 text-xs">Next run</TableHead>
                    <TableHead className="h-8 text-xs">Enabled</TableHead>
                    <TableHead className="h-8 w-28 text-right text-xs" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {schedules.map((s) => (
                    <TableRow key={s.id}>
                      <TableCell className="py-2 text-xs font-medium">{s.name}</TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">{s.cron}</TableCell>
                      <TableCell className="py-2 font-mono text-xs">{s.kind}</TableCell>
                      <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                        {s.next_run_at ? s.next_run_at.slice(0, 19).replace("T", " ") : "—"}
                      </TableCell>
                      <TableCell className="py-2">
                        <Switch
                          checked={s.enabled}
                          aria-label={`Toggle ${s.name}`}
                          onCheckedChange={(enabled) => {
                            void updateSched
                              .mutateAsync({ id: s.id, enabled })
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        />
                      </TableCell>
                      <TableCell className="py-2 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Edit schedule"
                            onClick={() => openEdit(s)}
                          >
                            <HugeiconsIcon icon={Edit02Icon} className="size-3.5" strokeWidth={1.75} />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Run now"
                            onClick={() => {
                              void triggerSched
                                .mutateAsync(s.id)
                                .then(() => toast.success("Triggered."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            <HugeiconsIcon icon={PlayIcon} className="size-3.5" strokeWidth={1.75} />
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Delete schedule"
                            onClick={() => {
                              void deleteSched
                                .mutateAsync(s.id)
                                .then(() => toast.success("Deleted."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                          </Button>
                        </div>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>
        </TabsContent>

        <TabsContent value="config" className="pt-4">
          <QueueConfigPanel />
        </TabsContent>
      </Tabs>

      <JobLogsDialog jobId={logJobId} onClose={() => setLogJobId(null)} />

      <Dialog open={Boolean(editTarget)} onOpenChange={(o) => !o && setEditTarget(null)}>
        <DialogContent className="max-w-md">
          <DialogHeader>
            <DialogTitle className="text-sm">Edit schedule</DialogTitle>
            <DialogDescription className="text-xs">
              Update schedule name, cron expression, or command/URL.
            </DialogDescription>
          </DialogHeader>
          <div className="flex flex-col gap-3 py-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="es-name" className="text-xs">Name</Label>
              <Input
                id="es-name"
                value={editName}
                onChange={(e) => setEditName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="es-cron" className="text-xs">Cron expression</Label>
              <Input
                id="es-cron"
                value={editCron}
                onChange={(e) => setEditCron(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="es-cmd" className="text-xs">Command or URL</Label>
              <Input
                id="es-cmd"
                value={editCmd}
                onChange={(e) => setEditCmd(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setEditTarget(null)}>
              Cancel
            </Button>
            <Button size="sm" loading={updateSched.isPending} onClick={() => void onSaveEdit()}>
              Save changes
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </FadeIn>
  );
}
