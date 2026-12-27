"use client";

import { Alert02Icon, ArrowUp02Icon, Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useUpgradePreflight, useUpgradeService } from "@/lib/api/workloads";

type Service = components["schemas"]["ServiceDTO"];
type UpgradePlan = components["schemas"]["UpgradePlan"];

export function UpgradeDialog({
  service,
  onClose,
}: {
  service: Service | null;
  onClose: () => void;
}) {
  const preflight = useUpgradePreflight();
  const upgrade = useUpgradeService();

  const [targetVersion, setTargetVersion] = useState("");
  const [plan, setPlan] = useState<UpgradePlan | null>(null);

  if (!service) return null;

  const resetAndClose = () => {
    setTargetVersion("");
    setPlan(null);
    onClose();
  };

  const onPreflight = async () => {
    if (!targetVersion.trim()) return;
    try {
      const res = await preflight.mutateAsync({
        id: service.id,
        targetVersion: targetVersion.trim(),
      });
      setPlan(res);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onConfirm = async () => {
    if (!plan) return;
    try {
      const res = await upgrade.mutateAsync({
        id: service.id,
        targetVersion: plan.to_version,
      });
      toast.success(`Upgrade job ${res.job.id.slice(0, 8)} queued.`);
      resetAndClose();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Dialog open={Boolean(service)} onOpenChange={(o) => !o && resetAndClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex items-center gap-2 text-sm font-semibold">
            <HugeiconsIcon icon={ArrowUp02Icon} className="size-4" strokeWidth={1.75} />
            Upgrade {service.name}
          </DialogTitle>
        </DialogHeader>

        <div className="flex flex-col gap-3.5">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="target-ver" className="text-xs">Target version</Label>
            <div className="flex gap-2">
              <Input
                id="target-ver"
                placeholder="18-alpine"
                value={targetVersion}
                onChange={(e) => {
                  setTargetVersion(e.target.value);
                  setPlan(null);
                }}
                className="font-mono text-xs"
              />
              <Button
                variant="outline"
                size="sm"
                disabled={!targetVersion.trim() || preflight.isPending}
                onClick={() => void onPreflight()}
              >
                {preflight.isPending && (
                  <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
                )}
                Preflight
              </Button>
            </div>
          </div>

          {plan && (
            <div className="flex flex-col gap-3 rounded-lg border p-3 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-mono text-muted-foreground">
                  {plan.from_version || "current"} → {plan.to_version}
                </span>
                <Badge
                  variant={plan.upgrade_type === "major_db" ? "destructive" : "secondary"}
                  className="font-mono text-[10px]"
                >
                  {plan.upgrade_type}
                </Badge>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Logical dump</span>
                <span className="font-mono">{plan.requires_logical_dump ? "required" : "no"}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Volume quarantine</span>
                <span className="font-mono">{plan.quarantine_hours}h</span>
              </div>
              {plan.warnings && plan.warnings.length > 0 && (
                <Alert variant="warning">
                  <HugeiconsIcon icon={Alert02Icon} strokeWidth={1.75} />
                  <AlertTitle>Checks</AlertTitle>
                  <AlertDescription>
                    {plan.warnings.map((w) => (
                      <span key={w}>{w}</span>
                    ))}
                  </AlertDescription>
                </Alert>
              )}
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" onClick={resetAndClose}>
            Cancel
          </Button>
          <Button
            size="sm"
            variant={plan?.upgrade_type === "major_db" ? "destructive" : "default"}
            disabled={!plan || upgrade.isPending}
            onClick={() => void onConfirm()}
          >
            {upgrade.isPending && (
              <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
            )}
            Confirm upgrade
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
