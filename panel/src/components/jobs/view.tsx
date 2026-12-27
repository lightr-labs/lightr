"use client";

import { Add01Icon, Clock01Icon, Delete02Icon, PlayIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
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
  useCancelJob,
  useCreateSchedule,
  useDeleteSchedule,
  useJobs,
  useSchedules,
  useTriggerSchedule,
  useUpdateSchedule,
} from "@/lib/api/platform";

export function JobsView({ initialTab = "jobs" }: { initialTab?: "jobs" | "cron" }) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: jobs = [], isLoading: jobsLoading } = useJobs();
  const { data: schedules = [], isLoading: schedLoading } = useSchedules();
  const cancel = useCancelJob();
  const createSched = useCreateSchedule();
  const updateSched = useUpdateSchedule();
  const deleteSched = useDeleteSchedule();
  const triggerSched = useTriggerSchedule();

  const [name, setName] = useState("");
  const [cron, setCron] = useState("0 * * * *");
  const [kind, setKind] = useState("command");
  const [command, setCommand] = useState("");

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
          <TabsTrigger value="jobs">Jobs</TabsTrigger>
          <TabsTrigger value="cron">Schedules</TabsTrigger>
        </TabsList>

        <TabsContent value="jobs" className="pt-4">
          <div className="rounded-lg border bg-card shadow-card">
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
                    <TableHead className="h-8 w-24 text-right text-xs" />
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
                        {(j.status === "running" || j.status === "queued") && (
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 text-[11px]"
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
                  <SelectItem value="command" className="font-mono text-xs">command</SelectItem>
                  <SelectItem value="backup" className="font-mono text-xs">backup</SelectItem>
                  <SelectItem value="http" className="font-mono text-xs">http</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <Input
              placeholder="Command or URL"
              value={command}
              onChange={(e) => setCommand(e.target.value)}
              className="h-8 font-mono text-xs"
            />
            <Button
              size="sm"
              disabled={!name.trim()}
              loading={createSched.isPending}
              onClick={() => void onCreateSched()}
            >
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
              Add
            </Button>
          </div>

          <div className="rounded-lg border bg-card shadow-card">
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
                    <TableHead className="h-8 text-xs">Enabled</TableHead>
                    <TableHead className="h-8 w-24 text-right text-xs" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {schedules.map((s) => (
                    <TableRow key={s.id}>
                      <TableCell className="py-2 text-xs font-medium">{s.name}</TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">{s.cron}</TableCell>
                      <TableCell className="py-2 font-mono text-xs">{s.kind}</TableCell>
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
      </Tabs>
    </FadeIn>
  );
}
