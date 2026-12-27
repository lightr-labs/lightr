"use client";

import {
  ArrowLeft01Icon,
  Delete02Icon,
  File01Icon,
  Folder01Icon,
  HardDriveIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { errorMessage } from "@/lib/api/errors";
import {
  useDockerList,
  useDockerOverview,
  useDockerPrune,
  useFiles,
} from "@/lib/api/platform";

export type StorageTab =
  | "overview"
  | "containers"
  | "images"
  | "volumes"
  | "networks"
  | "files";

function formatBytes(value: unknown): string {
  const num = typeof value === "number" ? value : Number(value);
  if (!Number.isFinite(num) || num <= 0) return "0 B";
  const units = ["B", "KB", "MB", "GB", "TB"];
  let n = num;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i += 1;
  }
  return `${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
}

function readStr(row: Record<string, unknown>, ...keys: string[]): string {
  for (const k of keys) {
    const v = row[k];
    if (typeof v === "string" && v.trim()) return v;
    if (typeof v === "number") return String(v);
  }
  return "—";
}

function readNames(row: Record<string, unknown>): string {
  const raw = row.Names ?? row.names ?? row.Name ?? row.name;
  if (Array.isArray(raw)) {
    return raw.map((v) => String(v).replace(/^\//, "")).join(", ") || "—";
  }
  if (typeof raw === "string" && raw.trim()) return raw.replace(/^\//, "");
  return "—";
}

function DockerResourceTable({
  resource,
}: {
  resource: "containers" | "images" | "volumes" | "networks";
}) {
  const { data: items = [], isLoading, error } = useDockerList(resource);

  if (isLoading) {
    return (
      <div className="flex flex-col gap-2 rounded-lg border bg-card p-3 shadow-card">
        <Skeleton className="h-9 w-full" />
        <Skeleton className="h-9 w-full" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="rounded-lg border bg-card px-4 py-8 text-center text-xs text-destructive shadow-card">
        {errorMessage(error)}
      </div>
    );
  }

  if (items.length === 0) {
    return (
      <div className="flex flex-col items-center gap-2 rounded-lg border bg-card py-12 text-xs text-muted-foreground shadow-card">
        <HugeiconsIcon icon={HardDriveIcon} className="size-4" strokeWidth={1.5} />
        No {resource}
      </div>
    );
  }

  return (
    <div className="rounded-lg border bg-card shadow-card">
      <Table>
        <TableHeader>
          <TableRow>
            <TableHead className="h-9 text-xs">Name / ID</TableHead>
            <TableHead className="h-9 text-xs">
              {resource === "containers"
                ? "Image"
                : resource === "images"
                  ? "Tag"
                  : resource === "volumes"
                    ? "Driver"
                    : "Driver / Scope"}
            </TableHead>
            <TableHead className="h-9 text-xs">
              {resource === "containers"
                ? "State"
                : resource === "images"
                  ? "Size"
                  : "Mount / Subnet"}
            </TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          {items.map((row, idx) => {
            const id = readStr(row, "Id", "ID", "id", "Name", "name");
            const key = id === "—" ? `${resource}-${idx}` : `${id}-${idx}`;
            const label =
              resource === "images"
                ? readStr(row, "Id", "ID", "id").slice(0, 19)
                : readNames(row);
            const col2 =
              resource === "containers"
                ? readStr(row, "Image", "image")
                : resource === "images"
                  ? Array.isArray(row.RepoTags) && row.RepoTags.length > 0
                    ? String(row.RepoTags[0])
                    : readStr(row, "RepoTags", "tag", "repository")
                  : resource === "volumes"
                    ? readStr(row, "Driver", "driver")
                    : `${readStr(row, "Driver", "driver")} · ${readStr(row, "Scope", "scope")}`;

            return (
              <TableRow key={key}>
                <TableCell className="py-2.5 font-mono text-xs font-medium">{label}</TableCell>
                <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{col2}</TableCell>
                <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                  {resource === "containers" ? (
                    <StateBadge
                      state={readStr(row, "State", "state", "Status", "status")}
                    />
                  ) : resource === "images" ? (
                    formatBytes(row.Size ?? row.size)
                  ) : resource === "volumes" ? (
                    readStr(row, "Mountpoint", "mountpoint")
                  ) : (
                    readStr(row, "Id", "ID", "id").slice(0, 12)
                  )}
                </TableCell>
              </TableRow>
            );
          })}
        </TableBody>
      </Table>
    </div>
  );
}

function FilesBrowser() {
  const [dir, setDir] = useState(".");
  const { data: entries = [], isLoading, error } = useFiles(dir);

  const goUp = () => {
    if (!dir || dir === "." || dir === "/") return;
    const parts = dir.replace(/\/+$/, "").split("/").filter(Boolean);
    parts.pop();
    setDir(parts.length > 0 ? parts.join("/") : ".");
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="flex items-center justify-between gap-2 rounded-lg border bg-card px-3 py-2 shadow-card">
        <div className="flex min-w-0 items-center gap-2">
          <Button
            variant="ghost"
            size="icon-sm"
            disabled={!dir || dir === "." || dir === "/"}
            aria-label="Parent directory"
            onClick={goUp}
          >
            <HugeiconsIcon icon={ArrowLeft01Icon} className="size-3.5" strokeWidth={1.75} />
          </Button>
          <span className="truncate font-mono text-xs text-foreground">{dir}</span>
        </div>
        <span className="font-mono text-[11px] text-muted-foreground">owner-only</span>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : error ? (
          <div className="px-4 py-8 text-center text-xs text-destructive">
            {errorMessage(error)}
          </div>
        ) : entries.length === 0 ? (
          <div className="py-10 text-center text-xs text-muted-foreground">Empty directory</div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Mode</TableHead>
                <TableHead className="h-9 text-right text-xs">Size</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {entries.map((entry) => (
                <TableRow
                  key={entry.path || entry.name}
                  className={entry.is_dir ? "cursor-pointer" : undefined}
                  onClick={() => {
                    if (entry.is_dir) setDir(entry.path || `${dir}/${entry.name}`);
                  }}
                >
                  <TableCell className="py-2 text-xs font-medium">
                    <span className="inline-flex items-center gap-2">
                      <HugeiconsIcon
                        icon={entry.is_dir ? Folder01Icon : File01Icon}
                        className="size-3.5 text-muted-foreground"
                        strokeWidth={1.75}
                      />
                      <span className="font-mono">{entry.name}</span>
                    </span>
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {entry.mode || "—"}
                  </TableCell>
                  <TableCell className="py-2 text-right font-mono text-xs text-muted-foreground">
                    {entry.is_dir ? "—" : formatBytes(entry.size)}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  );
}

export function StorageView({ initialTab = "overview" }: { initialTab?: StorageTab }) {
  const [tab, setTab] = useState<string>(initialTab);
  const [pruneTarget, setPruneTarget] = useState("images");
  const [confirmPrune, setConfirmPrune] = useState(false);

  const { data: overview, isLoading: overviewLoading } = useDockerOverview();
  const prune = useDockerPrune();

  const overviewEntries = overview
    ? Object.entries(overview).filter(
        ([, v]) => typeof v === "number" || typeof v === "string" || typeof v === "boolean",
      )
    : [];

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Storage</h1>
        <div className="flex items-center gap-2">
          <Select value={pruneTarget} onValueChange={setPruneTarget}>
            <SelectTrigger size="sm" className="w-[140px] font-mono text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="containers" className="font-mono text-xs">containers</SelectItem>
                <SelectItem value="images" className="font-mono text-xs">images</SelectItem>
                <SelectItem value="volumes" className="font-mono text-xs">volumes</SelectItem>
                <SelectItem value="networks" className="font-mono text-xs">networks</SelectItem>
                <SelectItem value="buildcache" className="font-mono text-xs">buildcache</SelectItem>
                <SelectItem value="all" className="font-mono text-xs">all</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <Button
            variant="outline"
            size="sm"
            onClick={() => setConfirmPrune(true)}
          >
            <HugeiconsIcon icon={Delete02Icon} data-icon="inline-start" strokeWidth={1.75} />
            Prune
          </Button>
        </div>
      </div>

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="overview">Overview</TabsTrigger>
          <TabsTrigger value="containers">Containers</TabsTrigger>
          <TabsTrigger value="images">Images</TabsTrigger>
          <TabsTrigger value="volumes">Volumes</TabsTrigger>
          <TabsTrigger value="networks">Networks</TabsTrigger>
          <TabsTrigger value="files">Files</TabsTrigger>
        </TabsList>

        <TabsContent value="overview" className="pt-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle className="text-sm">Disk usage</CardTitle>
            </CardHeader>
            <CardContent className="py-4">
              {overviewLoading ? (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                  <Skeleton className="h-14 w-full" />
                  <Skeleton className="h-14 w-full" />
                  <Skeleton className="h-14 w-full" />
                </div>
              ) : overviewEntries.length === 0 ? (
                <p className="text-xs text-muted-foreground">No disk usage reported.</p>
              ) : (
                <div className="grid grid-cols-2 gap-3 sm:grid-cols-3">
                  {overviewEntries.map(([k, v]) => (
                    <div key={k} className="rounded-md border px-3 py-2.5">
                      <div className="text-[11px] font-medium text-muted-foreground">{k}</div>
                      <div className="mt-1 font-mono text-sm font-medium text-foreground">
                        {k.toLowerCase().includes("byte") || k.toLowerCase().includes("size")
                          ? formatBytes(v)
                          : String(v)}
                      </div>
                    </div>
                  ))}
                </div>
              )}
            </CardContent>
          </Card>
        </TabsContent>

        <TabsContent value="containers" className="pt-4">
          <DockerResourceTable resource="containers" />
        </TabsContent>
        <TabsContent value="images" className="pt-4">
          <DockerResourceTable resource="images" />
        </TabsContent>
        <TabsContent value="volumes" className="pt-4">
          <DockerResourceTable resource="volumes" />
        </TabsContent>
        <TabsContent value="networks" className="pt-4">
          <DockerResourceTable resource="networks" />
        </TabsContent>
        <TabsContent value="files" className="pt-4">
          <FilesBrowser />
        </TabsContent>
      </Tabs>

      <ConfirmDialog
        open={confirmPrune}
        onOpenChange={setConfirmPrune}
        title="Prune Docker resources"
        description={`Target: ${pruneTarget}`}
        confirmLabel="Prune"
        destructive
        pending={prune.isPending}
        onConfirm={() => {
          void prune
            .mutateAsync(pruneTarget)
            .then(() => {
              setConfirmPrune(false);
              toast.success("Prune job queued.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
