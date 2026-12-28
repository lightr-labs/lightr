"use client";

import {
  Copy01Icon,
  Delete02Icon,
  Globe02Icon,
  Link01Icon,
  PencilEdit02Icon,
  PinIcon,
  PlayIcon,
  RefreshIcon,
  Rocket01Icon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EnvEditor } from "@/components/shared/envs";
import { useOrgContext } from "@/components/shell/context";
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
import { Separator } from "@/components/ui/separator";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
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
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import {
  useActivateBuild,
  useAssignMagicDomain,
  useBuildRetention,
  useBuilds,
  useCreatePreview,
  useDeletePreview,
  useDeployService,
  useDetectService,
  usePinBuild,
  usePreviewDomain,
  useRotateHook,
  useServiceAction,
  useServices,
  useUpdateService,
} from "@/lib/api/workloads";
import { BUILD_ENGINES } from "@/lib/learning";

type Service = components["schemas"]["ServiceDTO"];
type DetectionResult = components["schemas"]["DetectionResult"];

function BuildsTab({ serviceId }: { serviceId: string }) {
  const { data, isLoading } = useBuilds(serviceId);
  const activate = useActivateBuild(serviceId);
  const pin = usePinBuild(serviceId);
  const retention = useBuildRetention(serviceId);
  const [limit, setLimit] = useState("");

  const policy = data?.policy;
  const builds = data?.builds ?? [];

  return (
    <div className="flex flex-col gap-4">
      {policy && (
        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border px-3 py-2 text-xs">
          <label className="flex items-center gap-2">
            <Switch
              checked={policy.auto_prune}
              onCheckedChange={(checked) => {
                void retention
                  .mutateAsync({ auto_prune: checked })
                  .then(() => toast.success("Updated policy."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            />
            <span>Auto prune</span>
          </label>
          <div className="flex items-center gap-1.5">
            <Input
              type="number"
              inputMode="numeric"
              min={1}
              aria-label="Image retention count"
              placeholder={String(policy.image_retention)}
              value={limit}
              onChange={(e) => setLimit(e.target.value)}
              className="h-7 w-16 font-mono text-xs"
            />
            <Button
              size="sm"
              variant="outline"
              className="h-7 text-xs"
              onClick={() => {
                const n = Number.parseInt(limit, 10);
                if (!Number.isFinite(n) || n <= 0) return;
                void retention
                  .mutateAsync({ image_retention: n })
                  .then(() => {
                    setLimit("");
                    toast.success("Retention saved.");
                  })
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              Keep
            </Button>
          </div>
        </div>
      )}

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-full" />
        </div>
      ) : builds.length === 0 ? (
        <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          No builds
        </div>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Build</TableHead>
                <TableHead className="h-8 text-xs">Status</TableHead>
                <TableHead className="h-8 text-right text-xs">Actions</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {builds.map((b) => (
                <TableRow key={b.job_id}>
                  <TableCell className="py-2 font-mono text-xs">
                    <div className="flex items-center gap-1.5">
                      <span>{b.commit_sha ? b.commit_sha.slice(0, 7) : b.job_id.slice(0, 8)}</span>
                      {b.active && <span className="font-mono text-[10px] font-medium text-status-connected">active</span>}
                      {b.pinned && <span className="font-mono text-[10px] text-muted-foreground">pinned</span>}
                    </div>
                  </TableCell>
                  <TableCell className="py-2">
                    <StateBadge state={b.status} />
                  </TableCell>
                  <TableCell className="py-2 text-right">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        variant="ghost"
                        size="icon"
                        className="size-7"
                        aria-label={b.pinned ? "Unpin" : "Pin"}
                        onClick={() => {
                          void pin
                            .mutateAsync({ jobId: b.job_id, pinned: !b.pinned })
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      >
                        <HugeiconsIcon icon={PinIcon} className="size-3.5" strokeWidth={1.75} />
                      </Button>
                      {!b.active && (
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-7 text-[11px]"
                          onClick={() => {
                            void activate
                              .mutateAsync(b.job_id)
                              .then((res) =>
                                toast.success(
                                  res.queue_position && res.queue_position > 0
                                    ? `Build queued (#${res.queue_position}) — on hold.`
                                    : "Build started.",
                                ),
                              )
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        >
                          Activate
                        </Button>
                      )}
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
    </div>
  );
}

function PreviewsTab({ serviceId }: { serviceId: string }) {
  const { data: allPreviews = [], isLoading } = useServices("preview");
  const createPreview = useCreatePreview();
  const deletePreview = useDeletePreview();
  const [branch, setBranch] = useState("");
  const [prNum, setPrNum] = useState("");
  const [previewToDelete, setPreviewToDelete] = useState<{ id: string; name: string } | null>(null);

  const previews = allPreviews.filter((pv) => pv.parent_id === serviceId);

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-col gap-2 rounded-lg border p-3">
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
          <Input
            placeholder="branch"
            value={branch}
            onChange={(e) => setBranch(e.target.value)}
            className="h-8 font-mono text-xs"
          />
          <Input
            placeholder="PR #"
            value={prNum}
            onChange={(e) => setPrNum(e.target.value)}
            className="h-8 font-mono text-xs"
          />
        </div>
        <Button
          size="sm"
          className="self-end"
          loading={createPreview.isPending}
          onClick={() => {
            void createPreview
              .mutateAsync({
                serviceId,
                branch: branch.trim() || undefined,
                pr_number: prNum ? Number.parseInt(prNum, 10) || undefined : undefined,
              })
              .then((res) => {
                setBranch("");
                setPrNum("");
                toast.success(res.url);
              })
              .catch((err) => toast.error(errorMessage(err)));
          }}
        >
          Create preview
        </Button>
      </div>

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-8 w-full" />
        </div>
      ) : previews.length === 0 ? (
        <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          No previews
        </div>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Name</TableHead>
                <TableHead className="h-8 text-xs">State</TableHead>
                <TableHead className="h-8 w-12 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {previews.map((pv) => (
                <TableRow key={pv.id}>
                  <TableCell className="py-2 font-mono text-xs">{pv.name}</TableCell>
                  <TableCell className="py-2">
                    <StateBadge state={pv.state} />
                  </TableCell>
                  <TableCell className="py-2 text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      className="text-destructive hover:text-destructive"
                      aria-label="Delete preview"
                      disabled={deletePreview.isPending}
                      onClick={() => setPreviewToDelete({ id: pv.id, name: pv.name })}
                    >
                      <HugeiconsIcon icon={Delete02Icon} className="size-3.5" strokeWidth={1.75} />
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(previewToDelete)}
        onOpenChange={(next) => !next && setPreviewToDelete(null)}
        title="Delete preview"
        description={previewToDelete ? previewToDelete.name : ""}
        confirmLabel="Delete"
        destructive
        pending={deletePreview.isPending}
        onConfirm={() => {
          if (!previewToDelete) return;
          void deletePreview
            .mutateAsync({ serviceId, previewId: previewToDelete.id })
            .then(() => {
              setPreviewToDelete(null);
              toast.success("Deleted preview.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}

export function WorkloadDetail({
  service,
  onClose,
}: {
  service: Service | null;
  onClose: () => void;
}) {
  if (!service) return null;
  return <WorkloadDetailBody key={service.id} service={service} onClose={onClose} />;
}

function WorkloadDetailBody({
  service,
  onClose,
}: {
  service: Service;
  onClose: () => void;
}) {
  const { href } = useOrgContext();
  const action = useServiceAction();
  const deploy = useDeployService();
  const detect = useDetectService();
  const rotateHook = useRotateHook();
  const magic = useAssignMagicDomain();
  const { data: previewCfg } = usePreviewDomain();
  const wildcardConfigured = Boolean(previewCfg?.wildcard_domain?.trim());
  const update = useUpdateService();

  const [hookToken, setHookToken] = useState<string | null>(null);
  const [detected, setDetected] = useState<DetectionResult | null>(null);
  const [editing, setEditing] = useState(false);
  const [draftName, setDraftName] = useState("");
  const [draftEnv, setDraftEnv] = useState("");
  const [draftEngine, setDraftEngine] = useState("");
  const [draftPort, setDraftPort] = useState("");
  const [draftAutoPort, setDraftAutoPort] = useState(true);
  const [draftImage, setDraftImage] = useState("");

  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;

  const copy = (val: string) => {
    void navigator.clipboard.writeText(val);
    toast.success("Copied.");
  };

  const openEdit = () => {
    setDraftName(service.name);
    setDraftEnv(service.environment);
    setDraftEngine(service.engine);
    setDraftPort(String(service.port || ""));
    setDraftAutoPort(service.auto_port);
    setDraftImage(service.image ?? "");
    setEditing(true);
  };

  const saveEdit = async () => {
    try {
      await update.mutateAsync({
        id: service.id,
        name: draftName.trim() || undefined,
        environment: draftEnv.trim() || undefined,
        engine: draftEngine || undefined,
        auto_port: draftAutoPort,
        port: draftAutoPort ? 0 : Number.parseInt(draftPort, 10) || service.port,
        image: draftImage.trim() || undefined,
      });
      setEditing(false);
      toast.success("Updated workload.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Sheet open={Boolean(service)} onOpenChange={(o) => !o && onClose()}>
      <SheetContent side="right" className="w-full overflow-y-auto sm:max-w-xl">
        <SheetHeader className="border-b pb-4">
          <div className="flex items-center justify-between gap-3 pr-6">
            <SheetTitle className="truncate text-base font-semibold">{service.name}</SheetTitle>
            <StateBadge state={service.state} />
          </div>
          <SheetDescription className="font-mono text-xs">{endpoint}</SheetDescription>
        </SheetHeader>

        <Tabs defaultValue="config" className="px-4 pt-3">
          <TabsList className="grid w-full grid-cols-4">
            <TabsTrigger value="config">Config</TabsTrigger>
            <TabsTrigger value="env">Env</TabsTrigger>
            <TabsTrigger value="builds">Builds</TabsTrigger>
            <TabsTrigger value="previews">Previews</TabsTrigger>
          </TabsList>

          <TabsContent value="config" className="flex flex-col gap-4 py-4">
            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                loading={deploy.isPending}
                onClick={() => {
                  void deploy
                    .mutateAsync({ id: service.id })
                    .then((res) =>
                      toast.success(
                        res.queue_position && res.queue_position > 0
                          ? `Deploy queued (#${res.queue_position}) — on hold.`
                          : "Deploy started.",
                      ),
                    )
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Deploy
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={deploy.isPending}
                onClick={() => {
                  void deploy
                    .mutateAsync({ id: service.id, noCache: true })
                    .then((res) =>
                      toast.success(
                        res.queue_position && res.queue_position > 0
                          ? `Rebuild queued (#${res.queue_position}) — on hold.`
                          : "Rebuild started.",
                      ),
                    )
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                No cache
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={action.isPending}
                onClick={() => {
                  void action
                    .mutateAsync({ id: service.id, action: "start" })
                    .then(() => toast.success("Started."))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" strokeWidth={1.75} />
                Start
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={action.isPending}
                onClick={() => {
                  void action
                    .mutateAsync({ id: service.id, action: "restart" })
                    .then(() => toast.success("Restarted."))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" strokeWidth={1.75} />
                Restart
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={action.isPending}
                onClick={() => {
                  void action
                    .mutateAsync({ id: service.id, action: "stop" })
                    .then(() => toast.success("Stopped."))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={StopIcon} data-icon="inline-start" strokeWidth={1.75} />
                Stop
              </Button>
              <Button size="sm" variant="outline" onClick={openEdit}>
                <HugeiconsIcon icon={PencilEdit02Icon} data-icon="inline-start" strokeWidth={1.75} />
                Edit
              </Button>
              <Button size="sm" variant="ghost" asChild>
                <Link href={href(`/projects/${service.id}`)}>Open page</Link>
              </Button>
              <Button size="sm" variant="ghost" asChild>
                <Link href={href(`/live/logs?service=${service.id}`)}>Logs</Link>
              </Button>
              <Button size="sm" variant="ghost" asChild>
                <Link href={href(`/live/terminal?service=${service.id}`)}>Terminal</Link>
              </Button>
            </div>

            {editing && (
              <div className="flex flex-col gap-3 rounded-lg border p-3">
                <div className="grid grid-cols-1 gap-2 sm:grid-cols-2">
                  <div className="flex flex-col gap-1">
                    <Label className="text-xs">Name</Label>
                    <Input value={draftName} onChange={(e) => setDraftName(e.target.value)} className="h-8 text-xs" />
                  </div>
                  <div className="flex flex-col gap-1">
                    <Label className="text-xs">Env</Label>
                    <Input value={draftEnv} onChange={(e) => setDraftEnv(e.target.value)} className="h-8 font-mono text-xs" />
                  </div>
                  <div className="flex flex-col gap-1">
                    <Label className="text-xs">Builder</Label>
                    <Select value={draftEngine} onValueChange={setDraftEngine}>
                      <SelectTrigger className="h-8 w-full font-mono text-xs">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          {BUILD_ENGINES.map((eng) => (
                            <SelectItem key={eng} value={eng} className="font-mono text-xs">
                              {eng}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="flex flex-col gap-1">
                    <Label className="text-xs">Port</Label>
                    <Input
                      value={draftPort}
                      disabled={draftAutoPort}
                      onChange={(e) => setDraftPort(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                </div>
                <div className="flex flex-col gap-1">
                  <Label className="text-xs">Image</Label>
                  <Input value={draftImage} onChange={(e) => setDraftImage(e.target.value)} className="h-8 font-mono text-xs" />
                </div>
                <div className="flex items-center justify-between text-xs">
                  <span>Auto port</span>
                  <Switch checked={draftAutoPort} onCheckedChange={setDraftAutoPort} />
                </div>
                <div className="flex justify-end gap-2">
                  <Button size="sm" variant="outline" onClick={() => setEditing(false)}>Cancel</Button>
                  <Button size="sm" disabled={update.isPending} onClick={() => void saveEdit()}>Save</Button>
                </div>
              </div>
            )}

            <div className="flex flex-col gap-2.5 rounded-lg border p-3 text-xs">
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Endpoint</span>
                <button
                  type="button"
                  onClick={() => copy(endpoint)}
                  className="inline-flex items-center gap-1.5 font-mono hover:underline"
                >
                  {endpoint}
                  <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                </button>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Builder</span>
                <span className="font-mono">{service.engine}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Env</span>
                <span className="font-mono">{service.environment}</span>
              </div>
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">Port mode</span>
                <span className="font-mono">{service.auto_port ? "auto" : `pinned:${service.port}`}</span>
              </div>
              {service.image && (
                <div className="flex min-w-0 items-center justify-between gap-4">
                  <span className="shrink-0 text-muted-foreground">Image</span>
                  <span className="truncate font-mono">{service.image}</span>
                </div>
              )}
              <div className="flex min-w-0 items-center justify-between gap-4">
                <span className="shrink-0 text-muted-foreground">ID</span>
                <span className="truncate font-mono">{service.id}</span>
              </div>
            </div>

            <Separator />

            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                loading={detect.isPending}
                onClick={() => {
                  void detect
                    .mutateAsync(service.id)
                    .then((res) => {
                      setDetected(res);
                      toast.success(res.engine ? `Detected: ${res.engine}` : "Detected runtime.");
                    })
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                Detect
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={magic.isPending || !wildcardConfigured}
                title={
                  wildcardConfigured
                    ? "Assign a 6-char preview URL under your wildcard domain"
                    : "Configure a wildcard preview domain under Domains -> Preview first"
                }
                onClick={() => {
                  void magic
                    .mutateAsync(service.id)
                    .then((d) => toast.success(d.hostname))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" strokeWidth={1.75} />
                Magic domain
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={rotateHook.isPending}
                onClick={() => {
                  void rotateHook
                    .mutateAsync(service.id)
                    .then((res) => {
                      const tok = typeof res.token === "string" ? res.token : null;
                      setHookToken(tok);
                      toast.success("Hook rotated.");
                    })
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={Link01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Rotate hook
              </Button>
            </div>

            {detected && (
              <div className="flex flex-wrap items-center gap-3 rounded-md border bg-muted/30 px-3 py-2 font-mono text-[11px]">
                {detected.engine && <span>engine:{detected.engine}</span>}
                {detected.runtime && <span>runtime:{detected.runtime}</span>}
                {detected.root_dir && <span>root:{detected.root_dir}</span>}
                {detected.port ? <span>port:{detected.port}</span> : null}
              </div>
            )}

            {hookToken && (
              <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 font-mono text-[11px]">
                <span className="truncate">/v1/hooks/{hookToken}</span>
                <Button
                  size="icon-xs"
                  variant="ghost"
                  aria-label="Copy webhook path"
                  onClick={() => copy(`/v1/hooks/${hookToken}`)}
                >
                  <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                </Button>
              </div>
            )}
          </TabsContent>

          <TabsContent value="env" className="py-4">
            <EnvEditor serviceId={service.id} />
          </TabsContent>

          <TabsContent value="builds" className="py-4">
            <BuildsTab serviceId={service.id} />
          </TabsContent>

          <TabsContent value="previews" className="py-4">
            <PreviewsTab serviceId={service.id} />
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  );
}

