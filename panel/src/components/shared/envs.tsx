"use client";

import {
  Add01Icon,
  Delete02Icon,
  EyeIcon,
  Loading03Icon,
  LockPasswordIcon,
  Upload01Icon,
  ViewOffIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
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
import { Textarea } from "@/components/ui/textarea";
import {
  useBulkEnvs,
  useDeleteEnv,
  useEnvs,
  useRevealEnv,
  useUpsertEnv,
} from "@/lib/api/workloads";
import { errorMessage } from "@/lib/api/errors";

export function EnvEditor({
  serviceId,
  projectId,
}: {
  serviceId?: string;
  projectId?: string;
}) {
  const { data: envs = [], isLoading } = useEnvs(serviceId, projectId);
  const upsert = useUpsertEnv();
  const bulk = useBulkEnvs();
  const reveal = useRevealEnv();
  const del = useDeleteEnv();

  const [key, setKey] = useState("");
  const [value, setValue] = useState("");
  const [encrypted, setEncrypted] = useState(true);
  const [buildArg, setBuildArg] = useState(false);
  const [bulkOpen, setBulkOpen] = useState(false);
  const [bulkRaw, setBulkRaw] = useState("");
  const [revealed, setRevealed] = useState<Record<string, string>>({});

  const onAdd = async () => {
    if (!key.trim()) return;
    try {
      await upsert.mutateAsync({
        service_id: serviceId,
        project_id: projectId,
        key: key.trim(),
        value,
        encrypted,
        build_arg: buildArg,
      });
      setKey("");
      setValue("");
      toast.success("Saved variable.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onBulk = async () => {
    if (!bulkRaw.trim()) return;
    try {
      const saved = await bulk.mutateAsync({
        service_id: serviceId,
        project_id: projectId,
        raw: bulkRaw,
        encrypted,
        build_arg: buildArg,
      });
      setBulkRaw("");
      setBulkOpen(false);
      toast.success(`Imported ${saved.length}.`);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const toggleReveal = async (id: string) => {
    if (id in revealed) {
      setRevealed((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
      return;
    }
    try {
      const res = await reveal.mutateAsync(id);
      setRevealed((prev) => ({ ...prev, [id]: res.value }));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onDelete = async (id: string) => {
    try {
      await del.mutateAsync(id);
      toast.success("Deleted variable.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2.5 rounded-lg border p-3">
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <Input
            placeholder="KEY"
            value={key}
            onChange={(e) => setKey(e.target.value)}
            className="h-8 font-mono text-xs"
          />
          <Input
            placeholder="value"
            type={encrypted ? "password" : "text"}
            value={value}
            onChange={(e) => setValue(e.target.value)}
            className="h-8 font-mono text-xs"
          />
        </div>
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-4 text-xs">
            <label className="flex items-center gap-1.5">
              <Switch checked={encrypted} onCheckedChange={setEncrypted} />
              <Label className="text-xs font-normal">Encrypted</Label>
            </label>
            <label className="flex items-center gap-1.5">
              <Switch checked={buildArg} onCheckedChange={setBuildArg} />
              <Label className="text-xs font-normal">Build arg</Label>
            </label>
          </div>
          <div className="flex items-center gap-1.5">
            <Button
              variant="outline"
              size="sm"
              className="h-7 text-xs"
              onClick={() => setBulkOpen((v) => !v)}
            >
              <HugeiconsIcon icon={Upload01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
              Bulk
            </Button>
            <Button
              size="sm"
              className="h-7 text-xs"
              disabled={!key.trim() || upsert.isPending}
              onClick={() => void onAdd()}
            >
              {upsert.isPending ? (
                <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
              ) : (
                <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
              )}
              Save
            </Button>
          </div>
        </div>
        {bulkOpen && (
          <div className="flex flex-col gap-2 border-t pt-2.5">
            <Textarea
              placeholder="KEY=value"
              value={bulkRaw}
              onChange={(e) => setBulkRaw(e.target.value)}
              className="min-h-24 font-mono text-xs"
            />
            <div className="flex justify-end">
              <Button size="sm" className="h-7 text-xs" disabled={bulk.isPending} onClick={() => void onBulk()}>
                Import
              </Button>
            </div>
          </div>
        )}
      </div>

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-full" />
        </div>
      ) : envs.length === 0 ? (
        <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          No variables
        </div>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Key</TableHead>
                <TableHead className="h-8 text-xs">Value</TableHead>
                <TableHead className="h-8 w-20 text-right text-xs">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {envs.map((env) => {
                const isOpen = env.id in revealed;
                return (
                  <TableRow key={env.id}>
                    <TableCell className="py-2 font-mono text-xs">
                      <div className="flex items-center gap-1.5">
                        {env.encrypted && (
                          <HugeiconsIcon icon={LockPasswordIcon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                        )}
                        <span className="truncate">{env.key}</span>
                        {env.build_arg && (
                          <Badge variant="outline" className="h-4 px-1 font-mono text-[10px]">
                            build
                          </Badge>
                        )}
                      </div>
                    </TableCell>
                    <TableCell className="max-w-[180px] truncate py-2 font-mono text-xs text-muted-foreground">
                      {isOpen ? revealed[env.id] : env.value}
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      <div className="inline-flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="icon"
                          className="size-7"
                          aria-label={isOpen ? "Hide value" : "Reveal value"}
                          onClick={() => void toggleReveal(env.id)}
                        >
                          <HugeiconsIcon
                            icon={isOpen ? ViewOffIcon : EyeIcon}
                            className="size-3.5"
                            strokeWidth={1.75}
                          />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon"
                          className="size-7 text-destructive hover:text-destructive"
                          aria-label="Delete variable"
                          onClick={() => void onDelete(env.id)}
                        >
                          <HugeiconsIcon icon={Delete02Icon} className="size-3.5" strokeWidth={1.75} />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}
