"use client";

import {
  CloudUploadIcon,
  Download04Icon,
  RefreshIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { StorageMark } from "@/components/shared/marks";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { errorMessage } from "@/lib/api/errors";
import {
  useBackupRuns,
  useProviders,
  useRestoreBackupRun,
  useSchedules,
  useVerifyBackupRun,
} from "@/lib/api/platform";

function fmtSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) return "—";
  const units = ["B", "KiB", "MiB", "GiB"];
  let v = bytes;
  let i = 0;
  while (v >= 1024 && i < units.length - 1) {
    v /= 1024;
    i += 1;
  }
  return `${v.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

export function ResourceBackups({ serviceId }: { serviceId: string }) {
  const { href } = useOrgContext();
  const { data: runs = [], refetch } = useBackupRuns(serviceId);
  const { data: schedules = [] } = useSchedules(serviceId);
  const { data: storageProviders = [] } = useProviders("storage");
  const restore = useRestoreBackupRun();
  const verify = useVerifyBackupRun();

  const [busy, setBusy] = useState(false);
  const [restoreId, setRestoreId] = useState<string | null>(null);

  const runBackup = async () => {
    setBusy(true);
    try {
      const res = await fetch(
        `/api/engine/v1/services/${encodeURIComponent(serviceId)}/backup`,
        { method: "POST", credentials: "same-origin" },
      );
      if (!res.ok) {
        const text = await res.text();
        let msg = `HTTP ${res.status}`;
        try {
          const parsed = JSON.parse(text) as { error?: string } | null;
          if (parsed?.error) msg = parsed.error;
        } catch {
          if (text.trim()) msg = text.trim();
        }
        throw new Error(msg);
      }
      toast.success("Backup queued.");
      void refetch();
    } catch (err) {
      toast.error(errorMessage(err));
    } finally {
      setBusy(false);
    }
  };

  const backupSchedules = schedules.filter((s) => s.kind === "backup");
  const activeDest = storageProviders[0];

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-1 gap-4 md:grid-cols-2">
        <Card className="gap-0 py-0">
          <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
            <div>
              <CardTitle className="text-sm font-semibold">Storage target</CardTitle>
              <CardDescription className="text-xs">
                {activeDest ? activeDest.name : "Local server disk"}
              </CardDescription>
            </div>
            <StorageMark driver={activeDest?.driver || "local"} size="sm" />
          </CardHeader>
          <CardContent className="flex items-center justify-between gap-2 py-3.5 text-xs">
            <span className="text-muted-foreground">
              {storageProviders.length > 0
                ? `${storageProviders.length} remote destination(s)`
                : "No remote R2/S3 target configured"}
            </span>
            <Button variant="outline" size="sm" asChild>
              <Link href={href("/backups/destinations")}>Configure</Link>
            </Button>
          </CardContent>
        </Card>

        <Card className="gap-0 py-0">
          <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
            <div>
              <CardTitle className="text-sm font-semibold">Backup policy</CardTitle>
              <CardDescription className="text-xs">
                {backupSchedules[0]
                  ? `${backupSchedules[0].cron} · ${backupSchedules[0].name}`
                  : "Manual snapshots only"}
              </CardDescription>
            </div>
            <Button size="sm" loading={busy} onClick={() => void runBackup()}>
              <HugeiconsIcon icon={CloudUploadIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
              Run backup
            </Button>
          </CardHeader>
          <CardContent className="py-3.5 text-xs text-muted-foreground">
            Verify-before-prune retention protects your newest verified snapshot.
          </CardContent>
        </Card>
      </div>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm font-semibold">Snapshot history</CardTitle>
        </CardHeader>
        <CardContent className="p-0">
          {runs.length === 0 ? (
            <div className="py-10 text-center text-xs text-muted-foreground">
              No backup snapshots yet
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">Created</TableHead>
                  <TableHead className="h-8 text-xs">Destination</TableHead>
                  <TableHead className="h-8 text-xs">Size</TableHead>
                  <TableHead className="h-8 text-xs">Status</TableHead>
                  <TableHead className="h-8 text-right text-xs">Actions</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {runs.map((j) => (
                  <TableRow key={j.id}>
                    <TableCell className="py-2 font-mono text-[11px] tabular-nums text-muted-foreground">
                      {j.created_at ? j.created_at.slice(0, 19).replace("T", " ") : j.id.slice(0, 8)}
                    </TableCell>
                    <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                      {j.provider_id ? "remote" : "local"}
                    </TableCell>
                    <TableCell className="py-2 font-mono text-xs tabular-nums">
                      {fmtSize(j.size_bytes)}
                    </TableCell>
                    <TableCell className="py-2">
                      <StateBadge state={j.status} />
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      <div className="inline-flex items-center gap-1">
                        {!j.provider_id && j.artifact_key && (
                          <Button variant="ghost" size="xs" asChild>
                            <a href={`/api/engine/v1/backups/runs/${encodeURIComponent(j.id)}/download`}>
                              <HugeiconsIcon icon={Download04Icon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                              Download
                            </a>
                          </Button>
                        )}
                        <Button
                          variant="ghost"
                          size="xs"
                          onClick={() => {
                            void verify
                              .mutateAsync(j.id)
                              .then(() => toast.success("Verify job queued."))
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        >
                          Verify
                        </Button>
                        <Button
                          variant="outline"
                          size="xs"
                          onClick={() => setRestoreId(j.id)}
                        >
                          <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                          Restore
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>
      </Card>

      <ConfirmDialog
        open={Boolean(restoreId)}
        onOpenChange={(o) => !o && setRestoreId(null)}
        title="Restore backup snapshot"
        description="Creates a safety snapshot before restoring this archive."
        confirmLabel="Restore"
        destructive
        pending={restore.isPending}
        onConfirm={() => {
          if (!restoreId) return;
          void restore
            .mutateAsync(restoreId)
            .then(() => {
              setRestoreId(null);
              toast.success("Restore job queued.");
              void refetch();
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}
