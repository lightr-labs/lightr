"use client";

import {
  Add01Icon,
  Database01Icon,
  MoreHorizontalIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { CreateDatabaseDialog } from "@/components/databases/create";
import { DatabaseDetail } from "@/components/databases/detail";
import { UpgradeDialog } from "@/components/databases/upgrade";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { DatabaseMark } from "@/components/shared/marks";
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
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useDeleteService, useProjects, useServices } from "@/lib/api/workloads";

type Service = components["schemas"]["ServiceDTO"];

export function DatabasesView() {
  const router = useRouter();
  const { href } = useOrgContext();
  const [search, setSearch] = useState("");
  const [projectId, setProjectId] = useState("all");
  const [createOpen, setCreateOpen] = useState(false);
  const [selected, setSelected] = useState<Service | null>(null);
  const [upgrading, setUpgrading] = useState<Service | null>(null);
  const [toDelete, setToDelete] = useState<Service | null>(null);

  const { data: projects = [] } = useProjects();
  const { data: dbs = [], isLoading } = useServices(
    "database",
    projectId === "all" ? undefined : projectId,
    search.trim() || undefined,
  );
  const del = useDeleteService();

  const onDelete = async () => {
    if (!toDelete) return;
    try {
      await del.mutateAsync(toDelete.id);
      toast.success("Deleted database.");
      if (selected?.id === toDelete.id) setSelected(null);
      setToDelete(null);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Databases</h1>
        <Button size="sm" asChild={projects.length > 0} disabled={projects.length === 0}>
          {projects.length > 0 ? (
            <Link href={href("/databases/new")}>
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
        </div>
      ) : dbs.length === 0 ? (
        <EmptyState
          icon={Database01Icon}
          title="No databases"
          action={
            projects.length > 0 ? (
              <Button size="sm" variant="outline" asChild>
                <Link href={href("/databases/new")}>New database</Link>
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
                <TableHead className="h-9 text-xs">Engine</TableHead>
                <TableHead className="h-9 text-xs">Endpoint</TableHead>
                <TableHead className="h-9 text-xs">Env</TableHead>
                <TableHead className="h-9 text-xs">State</TableHead>
                <TableHead className="h-9 w-12 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {dbs.map((db) => (
                <TableRow
                  key={db.id}
                  className="cursor-pointer"
                  onClick={() => router.push(href(`/databases/${db.id}`))}
                >
                  <TableCell className="py-2.5 text-sm font-medium">
                    <span className="inline-flex items-center gap-2.5">
                      <DatabaseMark engine={db.engine} size="sm" />
                      <span>{db.name}</span>
                    </span>
                  </TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{db.engine}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                    {db.port > 0 ? `${db.code}:${db.port}` : db.code}
                  </TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                    {db.environment}
                  </TableCell>
                  <TableCell className="py-2.5">
                    <StateBadge state={db.state} />
                  </TableCell>
                  <TableCell className="py-2.5 text-right" onClick={(e) => e.stopPropagation()}>
                    <DropdownMenu>
                      <DropdownMenuTrigger asChild>
                        <Button variant="ghost" size="icon" className="size-7" aria-label="Actions">
                          <HugeiconsIcon icon={MoreHorizontalIcon} className="size-4" strokeWidth={1.75} />
                        </Button>
                      </DropdownMenuTrigger>
                      <DropdownMenuContent align="end">
                        <DropdownMenuGroup>
                          <DropdownMenuItem onSelect={() => router.push(href(`/databases/${db.id}`))}>
                            Open page
                          </DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => setSelected(db)}>Inspect</DropdownMenuItem>
                          <DropdownMenuItem onSelect={() => setUpgrading(db)}>Upgrade</DropdownMenuItem>
                        </DropdownMenuGroup>
                        <DropdownMenuSeparator />
                        <DropdownMenuGroup>
                          <DropdownMenuItem variant="destructive" onSelect={() => setToDelete(db)}>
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

      <CreateDatabaseDialog open={createOpen} onOpenChange={setCreateOpen} projects={projects} />
      <DatabaseDetail
        service={selected}
        onClose={() => setSelected(null)}
        onUpgrade={(sv) => setUpgrading(sv)}
      />
      <UpgradeDialog service={upgrading} onClose={() => setUpgrading(null)} />
      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(o) => !o && setToDelete(null)}
        title="Delete database"
        description={toDelete ? `${toDelete.name} (${toDelete.code})` : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => void onDelete()}
      />
    </FadeIn>
  );
}
