"use client";

import { Activity01Icon, FloppyDiskIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useSearchParams } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { EventsPanel } from "@/components/live/events";
import { LogsPanel } from "@/components/live/logs";
import { TelemetryPanel } from "@/components/live/telemetry";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import {
  type ThresholdsDTO,
  useMonitorAlerts,
  useMonitorOverview,
  useSaveThresholds,
  useThresholds,
} from "@/lib/api/platform";

function ThresholdsCard({ initial }: { initial: ThresholdsDTO }) {
  const save = useSaveThresholds();
  const [cpu, setCpu] = useState(String(initial.cpu_pct ?? 85));
  const [mem, setMem] = useState(String(initial.memory_pct ?? 85));
  const [disk, setDisk] = useState(String(initial.disk_pct ?? 90));
  const [cooldown, setCooldown] = useState(String(initial.alert_cooldown_sec ?? 300));

  const onSave = async () => {
    try {
      await save.mutateAsync({
        cpu_pct: Number(cpu) || 85,
        memory_pct: Number(mem) || 85,
        disk_pct: Number(disk) || 90,
        alert_cooldown_sec: Number(cooldown) || 300,
      });
      toast.success("Thresholds saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-3.5">
        <CardTitle className="text-sm">Alert thresholds</CardTitle>
      </CardHeader>
      <CardContent className="grid grid-cols-2 gap-3 py-4 sm:grid-cols-4">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="th-cpu" className="text-xs">CPU %</Label>
          <Input id="th-cpu" type="number" value={cpu} onChange={(e) => setCpu(e.target.value)} className="h-8 font-mono text-xs" />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="th-mem" className="text-xs">Memory %</Label>
          <Input id="th-mem" type="number" value={mem} onChange={(e) => setMem(e.target.value)} className="h-8 font-mono text-xs" />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="th-disk" className="text-xs">Disk %</Label>
          <Input id="th-disk" type="number" value={disk} onChange={(e) => setDisk(e.target.value)} className="h-8 font-mono text-xs" />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="th-cool" className="text-xs">Cooldown (s)</Label>
          <Input id="th-cool" type="number" value={cooldown} onChange={(e) => setCooldown(e.target.value)} className="h-8 font-mono text-xs" />
        </div>
      </CardContent>
      <CardFooter className="justify-end border-t py-3">
        <Button size="sm" loading={save.isPending} onClick={() => void onSave()}>
          <HugeiconsIcon icon={FloppyDiskIcon} data-icon="inline-start" strokeWidth={1.75} />
          Save
        </Button>
      </CardFooter>
    </Card>
  );
}

const VALID_TABS = new Set(["metrics", "logs", "events"]);

export function MonitorView({ initialTab }: { initialTab?: string } = {}) {
  const params = useSearchParams();
  const requested = initialTab ?? params.get("tab") ?? "metrics";
  const [tab, setTab] = useState(VALID_TABS.has(requested) ? requested : "metrics");
  const serviceId = params.get("service") ?? undefined;
  const jobId = params.get("job") ?? undefined;

  const { data: overview, isLoading: overviewLoading } = useMonitorOverview();
  const { data: alerts, isLoading: alertsLoading } = useMonitorAlerts();
  const { data: thresholds, isLoading: thLoading } = useThresholds();

  const scalarMetrics = overview
    ? Object.entries(overview).filter(
        ([, v]) => typeof v === "number" || typeof v === "string" || typeof v === "boolean",
      )
    : [];

  const activeAlerts = alerts?.active ?? [];
  const transitions = alerts?.transitions ?? [];

  return (
    <FadeIn className="flex flex-col gap-5 pb-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-foreground">Monitoring</h1>
        <span className="font-mono text-[11px] text-muted-foreground">
          {activeAlerts.length} active alerts
        </span>
      </div>

      <Tabs value={tab} onValueChange={setTab} className="gap-4">
        <TabsList>
          <TabsTrigger value="metrics">Metrics</TabsTrigger>
          <TabsTrigger value="logs">Logs</TabsTrigger>
          <TabsTrigger value="events">Events</TabsTrigger>
        </TabsList>

        <TabsContent value="metrics" className="flex flex-col gap-5 pt-2">
          <TelemetryPanel />

          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle className="text-sm">Host snapshot</CardTitle>
            </CardHeader>
            <CardContent className="py-4">
              {overviewLoading ? (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  <Skeleton className="h-14 w-full" />
                  <Skeleton className="h-14 w-full" />
                  <Skeleton className="h-14 w-full" />
                  <Skeleton className="h-14 w-full" />
                </div>
              ) : scalarMetrics.length === 0 ? (
                <p className="text-xs text-muted-foreground">No metrics reported.</p>
              ) : (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
                  {scalarMetrics.map(([k, v]) => (
                    <div key={k} className="rounded-md border px-3 py-2.5">
                      <div className="truncate text-[11px] font-medium text-muted-foreground">{k}</div>
                      <div className="mt-1 font-mono text-sm font-medium text-foreground">
                        {typeof v === "number" && !Number.isInteger(v) ? v.toFixed(2) : String(v)}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>

          {thLoading ? (
            <Skeleton className="h-36 w-full" />
          ) : (
            <ThresholdsCard key={JSON.stringify(thresholds ?? {})} initial={thresholds ?? {}} />
          )}

          <div className="rounded-lg border bg-card shadow-card">
            <div className="border-b px-4 py-3 text-sm font-semibold">Active alerts</div>
            {alertsLoading ? (
              <div className="p-3">
                <Skeleton className="h-9 w-full" />
              </div>
            ) : activeAlerts.length === 0 ? (
              <div className="flex flex-col items-center gap-2 py-10 text-xs text-muted-foreground">
                <HugeiconsIcon icon={Activity01Icon} className="size-4" strokeWidth={1.5} />
                All clear
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-9 text-xs">Rule</TableHead>
                    <TableHead className="h-9 text-xs">State</TableHead>
                    <TableHead className="h-9 text-xs">Detail</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {activeAlerts.map((a, idx) => (
                    <TableRow key={String(a.id ?? a.key ?? idx)}>
                      <TableCell className="py-2.5 font-mono text-xs font-medium">
                        {String(a.rule ?? a.metric ?? a.key ?? "alert")}
                      </TableCell>
                      <TableCell className="py-2.5">
                        <StateBadge state={String(a.severity ?? a.state ?? "active")} />
                      </TableCell>
                      <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                        {String(a.message ?? a.detail ?? a.value ?? "—")}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>

          {transitions.length > 0 && (
            <div className="rounded-lg border bg-card shadow-card">
              <div className="border-b px-4 py-3 text-sm font-semibold">Recent transitions</div>
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-9 text-xs">Key</TableHead>
                    <TableHead className="h-9 text-xs">State</TableHead>
                    <TableHead className="h-9 text-xs">At</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {transitions.slice(0, 20).map((t, idx) => (
                    <TableRow key={String(t.id ?? idx)}>
                      <TableCell className="py-2 font-mono text-xs">{String(t.key ?? t.metric ?? "—")}</TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                        {String(t.state ?? t.to ?? "—")}
                      </TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                        {String(t.at ?? t.timestamp ?? "—")}
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="logs" className="pt-2">
          <LogsPanel initialServiceId={serviceId} initialJobId={jobId} />
        </TabsContent>

        <TabsContent value="events" className="pt-2">
          <EventsPanel />
        </TabsContent>
      </Tabs>
    </FadeIn>
  );
}
