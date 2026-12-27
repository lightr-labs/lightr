"use client";

import { ArrowDataTransferHorizontalIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import {
  useMigrateReceive,
  useMigrateResume,
  useMigrateStatus,
  useRecoveryStatus,
} from "@/lib/api/defense";
import { errorMessage } from "@/lib/api/errors";

export function MigrationView() {
  const { data: status } = useMigrateStatus();
  const { data: recovery } = useRecoveryStatus();
  const receive = useMigrateReceive();
  const resume = useMigrateResume();

  const [key, setKey] = useState("");
  const [confirmOpen, setConfirmOpen] = useState(false);

  const onReceive = async () => {
    try {
      await receive.mutateAsync(key.trim());
      setKey("");
      setConfirmOpen(false);
      toast.success("Migration started.");
    } catch (err) {
      setConfirmOpen(false);
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">Migration</h1>
        <StateBadge
          state={status?.active ? "deploying" : status?.can_migrate ? "ok" : "idle"}
          label={status?.status || (status?.can_migrate ? "ready" : "locked")}
        />
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Live migration</CardTitle>
          </CardHeader>
          <CardContent className="px-4">
            <StateBadge
              state={status?.can_migrate ? "active" : "idle"}
              label={status?.can_migrate ? "fresh server" : "initialized"}
            />
          </CardContent>
        </Card>
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Disaster recovery</CardTitle>
          </CardHeader>
          <CardContent className="px-4">
            <StateBadge
              state={recovery?.can_recover ? "active" : "idle"}
              label={recovery?.can_recover ? "available" : "locked"}
            />
          </CardContent>
        </Card>
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Engine target</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-xs font-semibold text-foreground">
            {status ? `${status.version} (${status.arch})` : "—"}
          </CardContent>
        </Card>
      </div>

      <Card className="max-w-xl">
        <CardHeader className="flex flex-col gap-1.5">
          <CardTitle className="flex items-center gap-2 text-sm font-semibold">
            <HugeiconsIcon icon={ArrowDataTransferHorizontalIcon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
            Pinned-TLS 1:1 receive
          </CardTitle>
          <CardDescription>
            Accepts a one-time migration key on uninitialized instances only.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3">
          {status?.last_error && (
            <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
              {status.last_error}
            </div>
          )}
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="mig-key" className="text-xs">Migration key</Label>
            <Input
              id="mig-key"
              type="password"
              placeholder="Paste one-time migration key"
              value={key}
              onChange={(e) => setKey(e.target.value)}
              disabled={!status?.can_migrate}
              className="h-8 font-mono text-xs"
            />
          </div>
        </CardContent>
        <CardFooter className="flex items-center justify-between gap-3 border-t">
          <Button
            variant="secondary"
            size="sm"
            loading={resume.isPending}
            onClick={() => {
              void resume
                .mutateAsync()
                .then(() => toast.success("Migration resumed."))
                .catch((err) => toast.error(errorMessage(err)));
            }}
          >
            Resume
          </Button>
          <Button
            size="sm"
            disabled={!status?.can_migrate || !key.trim()}
            loading={receive.isPending}
            onClick={() => setConfirmOpen(true)}
          >
            Start migration
          </Button>
        </CardFooter>
      </Card>

      <ConfirmDialog
        open={confirmOpen}
        onOpenChange={setConfirmOpen}
        title="Start 1:1 server migration"
        description="Replaces instance state, keys, and workloads from source server."
        confirmLabel="Confirm migration"
        destructive
        pending={receive.isPending}
        onConfirm={() => void onReceive()}
      />
    </FadeIn>
  );
}
