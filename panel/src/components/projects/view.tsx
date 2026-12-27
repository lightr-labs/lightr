"use client";

import { Add01Icon, Delete02Icon, Folder01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Skeleton } from "@/components/ui/skeleton";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { errorMessage } from "@/lib/api/errors";
import { useCreateProject, useDeleteProject } from "@/lib/api/platform";
import { useProjects } from "@/lib/api/workloads";

export function ProjectsView() {
  const { activeOrg, href } = useOrgContext();
  const { data: projects = [], isLoading } = useProjects();
  const create = useCreateProject();
  const del = useDeleteProject();

  const [name, setName] = useState("");
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      await create.mutateAsync({ org_id: activeOrg?.id, name: name.trim() });
      setName("");
      toast.success("Project created.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Projects</h1>
        <span className="font-mono text-[11px] text-muted-foreground">
          {projects.length} total
        </span>
      </div>

      <div className="flex w-full items-center gap-2">
        <Input
          placeholder="New project name"
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="h-8 text-xs"
        />
        <Button
          size="sm"
          disabled={!name.trim()}
          loading={create.isPending}
          onClick={() => void onCreate()}
        >
          <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
          Create
        </Button>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : projects.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
            <HugeiconsIcon icon={Folder01Icon} className="size-4" strokeWidth={1.5} />
            No projects yet
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Network</TableHead>
                <TableHead className="h-9 text-xs">ID</TableHead>
                <TableHead className="h-9 w-28 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {projects.map((p) => (
                <TableRow key={p.id}>
                  <TableCell className="py-2.5 text-sm font-medium">{p.name}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{p.network}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{p.id.slice(0, 8)}</TableCell>
                  <TableCell className="py-2.5 text-right">
                    <div className="inline-flex items-center gap-1">
                      <Button variant="ghost" size="sm" asChild className="h-7 text-xs">
                        <Link href={href("/workloads")}>Services</Link>
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="Delete project"
                        onClick={() => setToDelete({ id: p.id, name: p.name })}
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

      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Delete project"
        description={toDelete ? toDelete.name : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toDelete) return;
          void del
            .mutateAsync(toDelete.id)
            .then(() => {
              setToDelete(null);
              toast.success("Project deleted.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
