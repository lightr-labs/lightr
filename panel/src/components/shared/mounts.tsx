"use client";

import { Add01Icon, Delete02Icon, LockPasswordIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/shared/confirm";
import { Button } from "@/components/ui/button";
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
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import { useCreateMount, useDeleteMount, useMounts } from "@/lib/api/platform";

export function MountsEditor({ serviceId }: { serviceId: string }) {
  const { data: mounts = [], isLoading } = useMounts(serviceId);
  const create = useCreateMount();
  const del = useDeleteMount();

  const [kind, setKind] = useState<"volume" | "bind" | "file">("volume");
  const [hostPath, setHostPath] = useState("");
  const [targetPath, setTargetPath] = useState("");
  const [readonly, setReadonly] = useState(false);
  const [encrypted, setEncrypted] = useState(false);
  const [content, setContent] = useState("");
  const [toDelete, setToDelete] = useState<{ id: string; target: string } | null>(null);

  const onCreate = async () => {
    if (!targetPath.trim()) return;
    try {
      await create.mutateAsync({
        service_id: serviceId,
        kind,
        host_path: hostPath.trim() || undefined,
        target_path: targetPath.trim(),
        readonly,
        encrypted: kind === "file" ? encrypted : false,
        content: kind === "file" ? content : undefined,
      });
      setHostPath("");
      setTargetPath("");
      setContent("");
      toast.success("Mount added.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-3 rounded-lg border bg-card p-4 shadow-card">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Kind</Label>
            <Select value={kind} onValueChange={(v) => setKind(v as "volume" | "bind" | "file")}>
              <SelectTrigger size="sm" className="w-full font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="volume" className="font-mono text-xs">volume</SelectItem>
                  <SelectItem value="bind" className="font-mono text-xs">bind</SelectItem>
                  <SelectItem value="file" className="font-mono text-xs">file</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Target path</Label>
            <Input
              placeholder="/var/lib/data"
              value={targetPath}
              onChange={(e) => setTargetPath(e.target.value)}
              className="h-8 font-mono text-xs"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Host path (optional)</Label>
            <Input
              placeholder="/var/lib/lightr/volumes/..."
              value={hostPath}
              onChange={(e) => setHostPath(e.target.value)}
              className="h-8 font-mono text-xs"
            />
          </div>
        </div>

        {kind === "file" && (
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">File content</Label>
            <Textarea
              placeholder="Config file contents"
              value={content}
              onChange={(e) => setContent(e.target.value)}
              className="min-h-24 font-mono text-xs"
            />
          </div>
        )}

        <div className="flex flex-wrap items-center justify-between gap-3 pt-1">
          <div className="flex items-center gap-4 text-xs">
            <div className="flex items-center gap-2">
              <Switch id="mount-ro" checked={readonly} onCheckedChange={setReadonly} />
              <Label htmlFor="mount-ro" className="text-xs font-normal">Read-only</Label>
            </div>
            {kind === "file" && (
              <div className="flex items-center gap-2">
                <Switch id="mount-enc" checked={encrypted} onCheckedChange={setEncrypted} />
                <Label htmlFor="mount-enc" className="text-xs font-normal">Encrypted</Label>
              </div>
            )}
          </div>
          <Button
            size="sm"
            disabled={!targetPath.trim()}
            loading={create.isPending}
            onClick={() => void onCreate()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Add mount
          </Button>
        </div>
      </div>

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-9 w-full" />
          <Skeleton className="h-9 w-full" />
        </div>
      ) : mounts.length === 0 ? (
        <div className="rounded-lg border border-dashed py-10 text-center text-xs text-muted-foreground">
          No mounts configured
        </div>
      ) : (
        <div className="rounded-lg border bg-card shadow-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Kind</TableHead>
                <TableHead className="h-8 text-xs">Target</TableHead>
                <TableHead className="h-8 text-xs">Host</TableHead>
                <TableHead className="h-8 text-xs">Flags</TableHead>
                <TableHead className="h-8 w-12 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {mounts.map((m) => (
                <TableRow key={m.id}>
                  <TableCell className="py-2 font-mono text-xs">{m.kind}</TableCell>
                  <TableCell className="py-2 font-mono text-xs">{m.target_path}</TableCell>
                  <TableCell className="truncate py-2 font-mono text-xs text-muted-foreground">
                    {m.host_path || "managed"}
                  </TableCell>
                  <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                    <span className="inline-flex items-center gap-1.5">
                      {m.encrypted && (
                        <HugeiconsIcon icon={LockPasswordIcon} className="size-3" strokeWidth={1.75} />
                      )}
                      {m.readonly ? "ro" : "rw"}
                    </span>
                  </TableCell>
                  <TableCell className="py-2 text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Delete mount"
                      onClick={() => setToDelete({ id: m.id, target: m.target_path })}
                    >
                      <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Delete mount"
        description={toDelete ? toDelete.target : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toDelete) return;
          void del
            .mutateAsync({ id: toDelete.id, serviceId })
            .then(() => {
              setToDelete(null);
              toast.success("Mount deleted.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}
