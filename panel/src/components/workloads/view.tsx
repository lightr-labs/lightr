"use client";

import {
  Add01Icon,
  Layers01Icon,
  MoreHorizontalIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EmptyState } from "@/components/shared/empty";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/menu";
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { CreateWorkloadDialog } from "@/components/workloads/create";
import { WorkloadDetail } from "@/components/workloads/detail";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import {
  useDeleteService,
  useDeployService,
  useProjects,
  useServiceAction,
  useServices,
} from "@/lib/api/workloads";

type Service = components["schemas"]["ServiceDTO"];

export function WorkloadsView() {
  const router = useRouter();
  const { href } = useOrgContext();
  const [search, setSearch] = useState("");
  const [projectId, setProjectId] = useState("all");
  const [createOpen, setCreateOpen] = useState(false);
  const [selected, setSelected] = useState<Service | null>(null);
  const [toDelete, setToDelete] = useState<Service | null>(null);

  const { data: projects = [] } = useProjects();
  const { data: services = [], isLoading } = useServices(
    "app",
    projectId === "all" ? undefined : projectId,
    search.trim() || undefined,
  );
  const action = useServiceAction();
  const deploy = useDeployService();
  const del = useDeleteService();

  const onDelete = async () => {
    if (!toDelete) return;
    try {
      await del.mutateAsync(toDelete.id);
      toast.success("Deleted workload.");
      if (selected?.id === toDelete.id) setSelected(null);
      setToDelete(null);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Workloads</h1>
        <Button size="sm" asChild={projects.length > 0} disabled={projects.length === 0}>
          {projects.length > 0 ? (
            <Link href={href("/workloads/new")}>
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-4" strokeWidth={1.75} />
              New
            </Link>
          ) : (
            <>
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-4" strokeWidth={1.75} />
              New
            </>
          )}
        </Button>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <div className="relative min-w-[200px] flex-1">
          <HugeiconsIcon
            icon={Search01Icon}
            className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
            strokeWidth={1.75}
          />
          <Input
            placeholder="Search"
            value={search}
            onChange={(e) => setSearch(e.target.value)}
            className="h-8 pl-8 text-xs"
          />
        </div>
        <Select value={projectId} onValueChange={setProjectId}>
          <SelectTrigger className="h-8 w-[180px] text-xs">
            <SelectValue placeholder="All projects" />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              <SelectItem value="all">All projects</SelectItem>
              {projects.map((p) => (
                <SelectItem key={p.id} value={p.id}>
                  {p.name}
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      </div>

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
          <Skeleton className="h-10 w-full" />
        </div>
      ) : services.length === 0 ? (
        <EmptyState
          icon={Layers01Icon}
          title="No workloads"
          action={
            projects.length > 0 ? (
              <Button size="sm" variant="outline" asChild>
                <Link href={href("/workloads/new")}>New workload</Link>
              </Button>
            ) : undefined
          }
        />
      ) : (
        <div className="rounded-lg border bg-card shadow-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Endpoint</TableHead>
                <TableHead className="h-9 text-xs">Builder</TableHead>
                <TableHead className="h-9 text-xs">Env</TableHead>
                <TableHead className="h-9 text-xs">State</TableHead>
                <TableHead className="h-9 w-12 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {services.map((sv) => (
                <TableRow
                  key={sv.id}
                  className="cursor-pointer"
                  onClick={() => router.push(href(`/workloads/${sv.id}`))}
                >
                  <TableCell className="py-2.5 text-sm font-medium">{sv.name}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                    {sv.port > 0 ? `${sv.code}:${sv.port}` : sv.code}
                  </TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{sv.engine}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                    {sv.environment}
                  </TableCell>
                  <TableCell className="py-2.5">
                    <StateBadge state={sv.state} />
                  </TableCell>
                  <TableCell
                    className="py-2.5 text-right"
                    onClick={(e) => e.stopPropagation()}
                  >
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon" className="size-7" aria-label="Actions">
                          <HugeiconsIcon icon={MoreHorizontalIcon} className="size-4" strokeWidth={1.75} />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuGroup>
                          <DropdownMenuItem onSelect={() => router.push(href(`/workloads/${sv.id}`))}>
                            Open page
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => setSelected(sv)}>Inspect</DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => {
                              void deploy
                                .mutateAsync({ id: sv.id })
                                .then(() => toast.success("Deploy queued."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Deploy
                          </DropdownMenuItem>
                          <DropdownMenuItem
                            onSelect={() => {
                              void action
                                .mutateAsync({ id: sv.id, action: "restart" })
                                .then(() => toast.success("Restarted."))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Restart
                          </DropdownMenuItem>
                        </DropdownMenuGroup>
                        <DropdownMenuSeparator />
                        <DropdownMenuGroup>
                          <DropdownMenuItem
                            variant="destructive"
                            onSelect={() => setToDelete(sv)}
                          >
                            Delete
                          </DropdownMenuItem>
                        </DropdownMenuGroup>
                      </DropdownMenuContent>
                    </DropdownMenu>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <CreateWorkloadDialog open={createOpen} onOpenChange={setCreateOpen} projects={projects} />
      <WorkloadDetail service={selected} onClose={() => setSelected(null)} />
      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(o) => !o && setToDelete(null)}
        title="Delete workload"
        description={toDelete ? `${toDelete.name} (${toDelete.code})` : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => void onDelete()}
      />
    </FadeIn>
  );
}
