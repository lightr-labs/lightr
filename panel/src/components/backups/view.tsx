"use client";

import {
  Add01Icon,
  CloudUploadIcon,
  Delete02Icon,
  PinIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import {
  Dialog,
  DialogContent,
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
import {
  useAnalyzeSystemBackup,
  useDeleteSystemBackup,
  usePinSystemBackup,
  useRestoreSystemBackup,
  useSaveSystemBackupPolicy,
  useSystemBackupPolicy,
  useSystemBackups,
  useTriggerSystemBackup,
  useVerifySystemBackup,
} from "@/lib/api/defense";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type BackupEntry = components["schemas"]["SystemBackupEntry"];

function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let val = bytes;
  let i = 0;
  while (val >= 1024 && i < units.length - 1) {
    val /= 1024;
    i += 1;
  }
  return `${val.toFixed(val >= 10 || i === 0 ? 0 : 1)} ${units[i]}`;
}

export function BackupsView({ initialTab = "archives" }: { initialTab?: "archives" | "policy" } = {}) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: timeline, isLoading } = useSystemBackups();
  const { data: policyData } = useSystemBackupPolicy();
  const trigger = useTriggerSystemBackup();
  const savePolicy = useSaveSystemBackupPolicy();
  const pin = usePinSystemBackup();
  const verify = useVerifySystemBackup();
  const analyze = useAnalyzeSystemBackup();
  const restore = useRestoreSystemBackup();
  const del = useDeleteSystemBackup();

  const [createOpen, setCreateOpen] = useState(false);
  const [passphrase, setPassphrase] = useState("");
  const [target, setTarget] = useState("local");
  const [verifyAfter, setVerifyAfter] = useState(true);

  const [restoreTarget, setRestoreTarget] = useState<BackupEntry | null>(null);
  const [restorePass, setRestorePass] = useState("");
  const [deleteTarget, setDeleteTarget] = useState<BackupEntry | null>(null);

  const policy = policyData?.policy;
  const [polEnabled, setPolEnabled] = useState<boolean | null>(null);
  const [polCron, setPolCron] = useState<string | null>(null);
  const [polTz, setPolTz] = useState<string | null>(null);
  const [polTarget, setPolTarget] = useState<string | null>(null);
  const [polRetention, setPolRetention] = useState<string | null>(null);
  const [polMaxAge, setPolMaxAge] = useState<string | null>(null);
  const [polPass, setPolPass] = useState("");

  const entries = timeline?.entries ?? [];

  const onTrigger = async () => {
    try {
      const job = await trigger.mutateAsync({
        passphrase: passphrase.trim() || undefined,
        target,
        verify_after: verifyAfter,
      });
      setPassphrase("");
      setCreateOpen(false);
      toast.success(`Backup job ${job.id.slice(0, 8)} queued.`);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onSavePolicy = async () => {
    try {
      await savePolicy.mutateAsync({
        enabled: polEnabled ?? policy?.enabled ?? false,
        cron: (polCron ?? policy?.cron ?? "0 3 * * *").trim(),
        timezone: (polTz ?? policy?.timezone ?? "UTC").trim(),
        target: polTarget ?? policy?.target ?? "local",
        verify_after: policy?.verify_after ?? true,
        retention_count: Number.parseInt(polRetention ?? String(policy?.retention_count ?? 7), 10) || 7,
        max_age_days: Number.parseInt(polMaxAge ?? String(policy?.max_age_days ?? 30), 10) || 30,
        passphrase: polPass.trim() || undefined,
      });
      setPolPass("");
      toast.success("Policy saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onRestore = async () => {
    if (!restoreTarget) return;
    try {
      await restore.mutateAsync({
        id: restoreTarget.id,
        passphrase: restorePass.trim() || undefined,
        confirm_warnings: true,
      });
      setRestoreTarget(null);
      setRestorePass("");
      toast.success("Restore job queued.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onDelete = async () => {
    if (!deleteTarget) return;
    try {
      await del.mutateAsync(deleteTarget.id);
      setDeleteTarget(null);
      toast.success("Backup deleted.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">Backups</h1>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
          Run backup
        </Button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Archives</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-lg font-semibold tabular-nums text-foreground">
            {timeline?.total_count ?? 0} / {timeline?.retention_limit ?? 0}
          </CardContent>
        </Card>
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Total size</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-lg font-semibold tabular-nums text-foreground">
            {formatBytes(timeline?.total_bytes ?? 0)}
          </CardContent>
        </Card>
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Latest</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-xs text-foreground">
            {timeline?.latest_at ? timeline.latest_at.slice(0, 16).replace("T", " ") : "—"}
          </CardContent>
        </Card>
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Next run</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-xs text-foreground">
            {timeline?.next_run_at ? timeline.next_run_at.slice(0, 16).replace("T", " ") : "manual"}
          </CardContent>
        </Card>
      </div>

      <Tabs
        value={initialTab}
        onValueChange={(next) => {
          router.replace(href(next === "archives" ? "/backups" : `/backups/${next}`), { scroll: false });
        }}
      >
        <TabsList>
          <TabsTrigger value="archives">Archives</TabsTrigger>
          <TabsTrigger value="policy">Schedule &amp; retention</TabsTrigger>
        </TabsList>

        <TabsContent value="archives" className="pt-4">
          <div className="rounded-lg border bg-card shadow-card">
            {isLoading ? (
              <div className="flex flex-col gap-2 p-3">
                <Skeleton className="h-9 w-full" />
                <Skeleton className="h-9 w-full" />
              </div>
            ) : entries.length === 0 ? (
              <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
                <HugeiconsIcon icon={CloudUploadIcon} className="size-4" strokeWidth={1.5} />
                No backups
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Created</TableHead>
                    <TableHead className="h-8 text-xs">Target</TableHead>
                    <TableHead className="h-8 text-xs">Size</TableHead>
                    <TableHead className="h-8 text-xs">Status</TableHead>
                    <TableHead className="h-8 text-right text-xs">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {entries.map((entry) => (
                    <TableRow key={entry.id}>
                      <TableCell className="py-2 font-mono text-xs tabular-nums">
                        <div className="flex items-center gap-2">
                          <span>{entry.created_at.slice(0, 16).replace("T", " ")}</span>
                          {entry.pinned && (
                            <span className="font-mono text-[10px] text-muted-foreground">pinned</span>
                          )}
                        </div>
                      </TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                        {entry.location}
                      </TableCell>
                      <TableCell className="py-2 font-mono text-xs tabular-nums text-muted-foreground">
                        {formatBytes(entry.size_bytes)}
                      </TableCell>
                      <TableCell className="py-2">
                        <StateBadge
                          state={entry.verified ? "verified" : "pending"}
                          label={entry.verified ? "verified" : "unverified"}
                        />
                      </TableCell>
                      <TableCell className="py-2 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label={entry.pinned ? "Unpin" : "Pin"}
                            onClick={() => {
                              void pin
                                .mutateAsync({ id: entry.id, pinned: !entry.pinned })
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            <HugeiconsIcon icon={PinIcon} strokeWidth={1.75} />
                          </Button>
                          <Button
                            variant="secondary"
                            size="xs"
                            onClick={() => {
                              void verify
                                .mutateAsync(entry.id)
                                .then(() => toast.success("Verify queued."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Verify
                          </Button>
                          <Button
                            variant="secondary"
                            size="xs"
                            onClick={() => {
                              void analyze
                                .mutateAsync({ id: entry.id })
                                .then((rep) => {
                                  if (rep.allowed) toast.success("Restore check passed.");
                                  else toast.error(rep.blocks?.[0] ?? "Restore blocked.");
                                })
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Analyze
                          </Button>
                          <Button
                            variant="secondary"
                            size="xs"
                            onClick={() => setRestoreTarget(entry)}
                          >
                            Restore
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Delete backup"
                            onClick={() => setDeleteTarget(entry)}
                          >
                            <HugeiconsIcon icon={Delete02Icon} className="text-destructive" strokeWidth={1.75} />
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

        <TabsContent value="policy" className="pt-4">
          <Card className="max-w-lg">
            <CardHeader className="flex flex-row items-center justify-between gap-3 pb-3">
              <CardTitle className="text-sm font-semibold">System backup schedule</CardTitle>
              <Switch
                checked={polEnabled ?? policy?.enabled ?? false}
                onCheckedChange={setPolEnabled}
              />
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <div className="grid grid-cols-2 gap-3">
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Cron</Label>
                  <Input
                    value={polCron ?? policy?.cron ?? "0 3 * * *"}
                    onChange={(e) => setPolCron(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Timezone</Label>
                  <Input
                    value={polTz ?? policy?.timezone ?? "UTC"}
                    onChange={(e) => setPolTz(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Target</Label>
                  <Select value={polTarget ?? policy?.target ?? "local"} onValueChange={setPolTarget}>
                    <SelectTrigger className="h-8 w-full font-mono text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        <SelectItem value="local" className="font-mono text-xs">local</SelectItem>
                        <SelectItem value="remote" className="font-mono text-xs">remote</SelectItem>
                        <SelectItem value="both" className="font-mono text-xs">both</SelectItem>
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Retention count</Label>
                  <Input
                    value={polRetention ?? String(policy?.retention_count ?? 7)}
                    onChange={(e) => setPolRetention(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <div className="grid grid-cols-2 gap-3">
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Max age (days)</Label>
                  <Input
                    value={polMaxAge ?? String(policy?.max_age_days ?? 30)}
                    onChange={(e) => setPolMaxAge(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Recovery passphrase</Label>
                  <Input
                    type="password"
                    placeholder={policy?.has_passphrase ? "configured" : "required for remote"}
                    value={polPass}
                    onChange={(e) => setPolPass(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <div className="flex justify-end pt-1">
                <Button size="sm" loading={savePolicy.isPending} onClick={() => void onSavePolicy()}>
                  Save policy
                </Button>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">Run full-system backup</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Target</Label>
              <Select value={target} onValueChange={setTarget}>
                <SelectTrigger className="h-8 w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="local" className="font-mono text-xs">local</SelectItem>
                    <SelectItem value="remote" className="font-mono text-xs">remote</SelectItem>
                    <SelectItem value="both" className="font-mono text-xs">both</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Recovery passphrase</Label>
              <Input
                type="password"
                placeholder="Required for remote"
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex items-center justify-between text-xs">
              <span>Verify after archive</span>
              <Switch checked={verifyAfter} onCheckedChange={setVerifyAfter} />
            </div>
          </div>
          <DialogFooter>
            <Button variant="secondary" size="sm" onClick={() => setCreateOpen(false)}>
              Cancel
            </Button>
            <Button size="sm" loading={trigger.isPending} onClick={() => void onTrigger()}>
              Start backup
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog open={Boolean(restoreTarget)} onOpenChange={(o) => !o && setRestoreTarget(null)}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">Restore full-system backup</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <span className="truncate font-mono text-xs text-muted-foreground">
              {restoreTarget?.key}
            </span>
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Recovery passphrase</Label>
              <Input
                type="password"
                placeholder="Passphrase"
                value={restorePass}
                onChange={(e) => setRestorePass(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          </div>
          <DialogFooter>
            <Button variant="secondary" size="sm" onClick={() => setRestoreTarget(null)}>
              Cancel
            </Button>
            <Button
              variant="destructive"
              size="sm"
              loading={restore.isPending}
              onClick={() => void onRestore()}
            >
              Confirm restore
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(o) => !o && setDeleteTarget(null)}
        title="Delete backup"
        description={deleteTarget?.key ?? ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => void onDelete()}
      />
    </FadeIn>
  );
}
