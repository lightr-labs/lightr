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
import { StorageMark } from "@/components/shared/marks";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import {
  useCreateProvider,
  useDeleteProvider,
  useProviders,
  useTestProvider,
} from "@/lib/api/platform";
import type { components } from "@/lib/api/schema";
import { cn } from "@/lib/utils";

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

function parseBucketHint(raw: string): string {
  try {
    const obj = JSON.parse(raw) as { bucket?: string; endpoint?: string; path?: string };
    return obj.bucket || obj.path || obj.endpoint || "";
  } catch {
    return "";
  }
}

export function BackupsView({
  initialTab = "archives",
}: {
  initialTab?: "archives" | "destinations" | "policy";
} = {}) {
  const router = useRouter();
  const { activeOrg, href } = useOrgContext();
  const { data: timeline, isLoading } = useSystemBackups();
  const { data: policyData } = useSystemBackupPolicy();
  const { data: storageProviders = [], isLoading: providersLoading } = useProviders(
    "storage",
    activeOrg?.id,
  );

  const createProvider = useCreateProvider();
  const testProvider = useTestProvider();
  const deleteProvider = useDeleteProvider();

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
  const [destToDelete, setDestToDelete] = useState<{ id: string; name: string } | null>(null);

  // Storage destination form state (Cloudflare R2, S3, Local)
  const [destKind, setDestKind] = useState<"r2" | "s3" | "local">("r2");
  const [destName, setDestName] = useState("");
  const [accountId, setAccountId] = useState("");
  const [endpoint, setEndpoint] = useState("");
  const [region, setRegion] = useState("auto");
  const [bucket, setBucket] = useState("");
  const [accessKey, setAccessKey] = useState("");
  const [secretKey, setSecretKey] = useState("");
  const [localPath, setLocalPath] = useState("/var/lib/lightr/backups");

  const policy = policyData?.policy;
  const [polEnabled, setPolEnabled] = useState<boolean | null>(null);
  const [polCron, setPolCron] = useState<string | null>(null);
  const [polTz, setPolTz] = useState<string | null>(null);
  const [polTarget, setPolTarget] = useState<string | null>(null);
  const [polRetention, setPolRetention] = useState<string | null>(null);
  const [polMaxAge, setPolMaxAge] = useState<string | null>(null);
  const [polPass, setPolPass] = useState("");

  const entries = timeline?.entries ?? [];

  const onAddDestination = async () => {
    if (!destName.trim()) return;
    if (destKind === "local") {
      try {
        await createProvider.mutateAsync({
          org_id: activeOrg?.id,
          kind: "storage",
          driver: "local",
          name: destName.trim(),
          config: JSON.stringify({ path: localPath.trim() || "/var/lib/lightr/backups" }),
          encrypted: false,
          enabled: true,
        });
        setDestName("");
        toast.success("Local destination added.");
      } catch (err) {
        toast.error(errorMessage(err));
      }
      return;
    }

    const resolvedEndpoint =
      destKind === "r2"
        ? `https://${accountId.trim()}.r2.cloudflarestorage.com`
        : endpoint.trim();

    if (!bucket.trim() || !accessKey.trim() || !secretKey.trim() || !resolvedEndpoint) {
      toast.error("Fill in endpoint or account ID, bucket, access key, and secret key.");
      return;
    }

    try {
      await createProvider.mutateAsync({
        org_id: activeOrg?.id,
        kind: "storage",
        driver: destKind === "r2" ? "r2" : "s3",
        name: destName.trim(),
        config: JSON.stringify({
          endpoint: resolvedEndpoint,
          region: region.trim() || (destKind === "r2" ? "auto" : "us-east-1"),
          bucket: bucket.trim(),
          access_key: accessKey.trim(),
          secret_key: secretKey.trim(),
        }),
        encrypted: true,
        enabled: true,
      });
      setDestName("");
      setAccountId("");
      setEndpoint("");
      setBucket("");
      setAccessKey("");
      setSecretKey("");
      toast.success(destKind === "r2" ? "Cloudflare R2 connected." : "S3 destination added.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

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
        retention_count:
          Number.parseInt(polRetention ?? String(policy?.retention_count ?? 7), 10) || 7,
        max_age_days:
          Number.parseInt(polMaxAge ?? String(policy?.max_age_days ?? 30), 10) || 30,
        passphrase: polPass.trim() || undefined,
      });
      setPolPass("");
      toast.success("Schedule saved.");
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
    <FadeIn className="flex flex-col gap-5 pb-8">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-xl font-semibold tracking-tight text-foreground">Backups</h1>
        <Button size="sm" onClick={() => setCreateOpen(true)}>
          <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
          Run backup
        </Button>
      </div>

      <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
        <Card className="gap-2 py-4">
          <CardHeader className="px-4 pb-0">
            <CardTitle className="text-xs font-medium text-muted-foreground">Snapshots</CardTitle>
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
            <CardTitle className="text-xs font-medium text-muted-foreground">Destinations</CardTitle>
          </CardHeader>
          <CardContent className="px-4 font-mono text-lg font-semibold tabular-nums text-foreground">
            {storageProviders.length + 1}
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
          router.replace(href(next === "archives" ? "/backups" : `/backups/${next}`), {
            scroll: false,
          });
        }}
      >
        <TabsList>
          <TabsTrigger value="archives">Snapshots</TabsTrigger>
          <TabsTrigger value="destinations">Destinations</TabsTrigger>
          <TabsTrigger value="policy">Schedule</TabsTrigger>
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
                No backups saved yet
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Created</TableHead>
                    <TableHead className="h-8 text-xs">Destination</TableHead>
                    <TableHead className="h-8 text-xs">Size</TableHead>
                    <TableHead className="h-8 text-xs">Verification</TableHead>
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
                      <TableCell className="py-2">
                        <span className="inline-flex items-center gap-2 font-mono text-xs text-foreground">
                          <StorageMark driver={entry.location} size="xs" />
                          <span className="truncate">{entry.location}</span>
                        </span>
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
                                .then(() => toast.success("Verification queued."))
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
                            Check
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

        <TabsContent value="destinations" className="flex w-full flex-col gap-4 pt-4">
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle className="text-sm">Add storage destination</CardTitle>
              <CardDescription className="text-xs">
                Connect Cloudflare R2, Amazon S3, or an S3-compatible bucket for off-site backups.
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-4 py-4">
              <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-3">
                {[
                  { id: "r2", label: "Cloudflare R2", meta: "Zero egress object storage" },
                  { id: "s3", label: "Amazon S3", meta: "AWS or S3-compatible API" },
                  { id: "local", label: "Local storage", meta: "Host disk directory" },
                ].map((opt) => (
                  <button
                    key={opt.id}
                    type="button"
                    onClick={() => {
                      setDestKind(opt.id as "r2" | "s3" | "local");
                      if (opt.id === "r2") setRegion("auto");
                      if (opt.id === "s3") setRegion("us-east-1");
                    }}
                    className={cn(
                      "flex items-center gap-2.5 rounded-lg border px-3 py-2.5 text-left transition-colors",
                      destKind === opt.id
                        ? "border-foreground bg-accent/80"
                        : "border-border bg-card hover:bg-accent/50",
                    )}
                  >
                    <StorageMark driver={opt.id} size="md" />
                    <span className="min-w-0">
                      <span className="block truncate text-xs font-semibold text-foreground">
                        {opt.label}
                      </span>
                      <span className="block truncate text-[10.5px] text-muted-foreground">
                        {opt.meta}
                      </span>
                    </span>
                  </button>
                ))}
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Display name</Label>
                  <Input
                    placeholder={destKind === "r2" ? "Production R2" : destKind === "s3" ? "Off-site S3" : "Local archive"}
                    value={destName}
                    onChange={(e) => setDestName(e.target.value)}
                    className="h-8 text-xs"
                  />
                </div>
                {destKind === "local" ? (
                  <div className="flex flex-col gap-1.5">
                    <Label className="text-xs">Directory path</Label>
                    <Input
                      value={localPath}
                      onChange={(e) => setLocalPath(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                ) : destKind === "r2" ? (
                  <div className="flex flex-col gap-1.5">
                    <Label className="text-xs">Cloudflare Account ID</Label>
                    <Input
                      placeholder="32-char account ID"
                      value={accountId}
                      onChange={(e) => setAccountId(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                ) : (
                  <div className="flex flex-col gap-1.5">
                    <Label className="text-xs">Endpoint URL</Label>
                    <Input
                      placeholder="https://s3.us-east-1.amazonaws.com"
                      value={endpoint}
                      onChange={(e) => setEndpoint(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                )}

                {destKind !== "local" && (
                  <>
                    <div className="flex flex-col gap-1.5">
                      <Label className="text-xs">Bucket name</Label>
                      <Input
                        placeholder="lightr-backups"
                        value={bucket}
                        onChange={(e) => setBucket(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label className="text-xs">Region</Label>
                      <Input
                        value={region}
                        onChange={(e) => setRegion(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label className="text-xs">Access Key ID</Label>
                      <Input
                        value={accessKey}
                        onChange={(e) => setAccessKey(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label className="text-xs">Secret Access Key</Label>
                      <Input
                        type="password"
                        value={secretKey}
                        onChange={(e) => setSecretKey(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                  </>
                )}
              </div>
            </CardContent>
            <CardFooter className="justify-end border-t py-3">
              <Button
                size="sm"
                disabled={!destName.trim()}
                loading={createProvider.isPending}
                onClick={() => void onAddDestination()}
              >
                <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Save destination
              </Button>
            </CardFooter>
          </Card>

          <div className="rounded-lg border bg-card shadow-card">
            <div className="border-b px-4 py-3 text-sm font-semibold">Configured destinations</div>
            {providersLoading ? (
              <div className="p-3">
                <Skeleton className="h-9 w-full" />
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Name</TableHead>
                    <TableHead className="h-8 text-xs">Provider</TableHead>
                    <TableHead className="h-8 text-xs">Bucket / Path</TableHead>
                    <TableHead className="h-8 w-36 text-right text-xs" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  <TableRow>
                    <TableCell className="py-2.5 text-sm font-medium">Server disk</TableCell>
                    <TableCell className="py-2.5">
                      <span className="inline-flex items-center gap-2 font-mono text-xs">
                        <StorageMark driver="local" size="xs" />
                        local
                      </span>
                    </TableCell>
                    <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                      /var/lib/lightr/backups
                    </TableCell>
                    <TableCell className="py-2.5 text-right font-mono text-[10.5px] text-muted-foreground">
                      default
                    </TableCell>
                  </TableRow>
                  {storageProviders.map((p) => (
                    <TableRow key={p.id}>
                      <TableCell className="py-2.5 text-sm font-medium">{p.name}</TableCell>
                      <TableCell className="py-2.5">
                        <span className="inline-flex items-center gap-2 font-mono text-xs">
                          <StorageMark driver={p.driver} size="xs" />
                          {p.driver}
                        </span>
                      </TableCell>
                      <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                        {parseBucketHint(p.config) || "configured"}
                      </TableCell>
                      <TableCell className="py-2.5 text-right">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            size="sm"
                            variant="outline"
                            className="h-7 text-[11px]"
                            disabled={testProvider.isPending}
                            onClick={() => {
                              void testProvider
                                .mutateAsync(p.id)
                                .then(() => toast.success(`${p.name} reachable.`))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            Test connection
                          </Button>
                          <Button
                            variant="ghost"
                            size="icon-sm"
                            aria-label="Remove destination"
                            onClick={() => setDestToDelete({ id: p.id, name: p.name })}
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
        </TabsContent>

        <TabsContent value="policy" className="pt-4">
          <Card className="w-full">
            <CardHeader className="flex flex-row items-center justify-between gap-3 pb-3">
              <CardTitle className="text-sm font-semibold">Automatic schedule</CardTitle>
              <Switch
                checked={polEnabled ?? policy?.enabled ?? false}
                onCheckedChange={setPolEnabled}
              />
            </CardHeader>
            <CardContent className="flex flex-col gap-3">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Cron expression</Label>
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
                  <Label className="text-xs">Destination</Label>
                  <Select value={polTarget ?? policy?.target ?? "local"} onValueChange={setPolTarget}>
                    <SelectTrigger className="h-8 w-full text-xs">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      <SelectGroup>
                        <SelectItem value="local" className="text-xs">
                          <StorageMark driver="local" size="xs" />
                          <span>Local disk</span>
                        </SelectItem>
                        <SelectItem value="remote" className="text-xs">
                          <StorageMark driver="r2" size="xs" />
                          <span>Remote (R2 / S3)</span>
                        </SelectItem>
                        <SelectItem value="both" className="text-xs">
                          <StorageMark driver="s3" size="xs" />
                          <span>Local + Remote</span>
                        </SelectItem>
                      </SelectGroup>
                    </SelectContent>
                  </Select>
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Keep last</Label>
                  <Input
                    value={polRetention ?? String(policy?.retention_count ?? 7)}
                    onChange={(e) => setPolRetention(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Max age (days)</Label>
                  <Input
                    value={polMaxAge ?? String(policy?.max_age_days ?? 30)}
                    onChange={(e) => setPolMaxAge(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Encryption passphrase</Label>
                  <Input
                    type="password"
                    placeholder={policy?.has_passphrase ? "Configured" : "Required for remote"}
                    value={polPass}
                    onChange={(e) => setPolPass(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              </div>
              <div className="flex justify-end pt-1">
                <Button size="sm" loading={savePolicy.isPending} onClick={() => void onSavePolicy()}>
                  Save schedule
                </Button>
              </div>
            </CardContent>
          </Card>
        </TabsContent>
      </Tabs>

      <Dialog open={createOpen} onOpenChange={setCreateOpen}>
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">Run backup</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Destination</Label>
              <Select value={target} onValueChange={setTarget}>
                <SelectTrigger className="h-8 w-full text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="local" className="text-xs">
                      <StorageMark driver="local" size="xs" />
                      <span>Local disk</span>
                    </SelectItem>
                    <SelectItem value="remote" className="text-xs">
                      <StorageMark driver="r2" size="xs" />
                      <span>Remote (R2 / S3)</span>
                    </SelectItem>
                    <SelectItem value="both" className="text-xs">
                      <StorageMark driver="s3" size="xs" />
                      <span>Local + Remote</span>
                    </SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Encryption passphrase</Label>
              <Input
                type="password"
                placeholder="Required for remote"
                value={passphrase}
                onChange={(e) => setPassphrase(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex items-center justify-between text-xs">
              <span>Verify archive after upload</span>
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
            <DialogTitle className="text-sm font-semibold">Restore backup</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <span className="truncate font-mono text-xs text-muted-foreground">
              {restoreTarget?.key}
            </span>
            <div className="flex flex-col gap-1">
              <Label className="text-xs">Encryption passphrase</Label>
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

      <ConfirmDialog
        open={Boolean(destToDelete)}
        onOpenChange={(o) => !o && setDestToDelete(null)}
        title="Remove storage destination"
        description={destToDelete?.name ?? ""}
        confirmLabel="Remove"
        destructive
        pending={deleteProvider.isPending}
        onConfirm={() => {
          if (!destToDelete) return;
          void deleteProvider
            .mutateAsync(destToDelete.id)
            .then(() => {
              setDestToDelete(null);
              toast.success("Destination removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
