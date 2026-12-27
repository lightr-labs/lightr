"use client";

import {
  Copy01Icon,
  Globe02Icon,
  Link01Icon,
  Loading03Icon,
  PinIcon,
  PlayIcon,
  RefreshIcon,
  Rocket01Icon,
  StopIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { EnvEditor } from "@/components/shared/envs";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import {
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
} from "@/components/ui/sheet";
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
  useDeployService,
  useDetectService,
  usePinBuild,
  useRotateHook,
  useServiceAction,
} from "@/lib/api/workloads";

type Service = components["schemas"]["ServiceDTO"];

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
        <p className="text-xs text-muted-foreground">Loading...</p>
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
                      {b.active && <Badge className="h-4 px-1 text-[10px]">active</Badge>}
                      {b.pinned && <Badge variant="secondary" className="h-4 px-1 text-[10px]">pinned</Badge>}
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
                              .then(() => toast.success("Build queued."))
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

export function WorkloadDetail({
  service,
  onClose,
}: {
  service: Service | null;
  onClose: () => void;
}) {
  const action = useServiceAction();
  const deploy = useDeployService();
  const detect = useDetectService();
  const rotateHook = useRotateHook();
  const magic = useAssignMagicDomain();
  const createPreview = useCreatePreview();

  const [hookToken, setHookToken] = useState<string | null>(null);
  const [branch, setBranch] = useState("");
  const [prNum, setPrNum] = useState("");

  if (!service) return null;

  const endpoint = service.port > 0 ? `${service.code}:${service.port}` : service.code;

  const copy = (val: string) => {
    void navigator.clipboard.writeText(val);
    toast.success("Copied.");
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

        <Tabs defaultValue="config" className="px-4 pt-4">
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
                disabled={deploy.isPending}
                onClick={() => {
                  void deploy
                    .mutateAsync({ id: service.id })
                    .then(() => toast.success("Deploy queued."))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                {deploy.isPending ? (
                  <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
                ) : (
                  <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                )}
                Deploy
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={deploy.isPending}
                onClick={() => {
                  void deploy
                    .mutateAsync({ id: service.id, noCache: true })
                    .then(() => toast.success("Rebuild queued."))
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
                <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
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
                <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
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
                <HugeiconsIcon icon={StopIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Stop
              </Button>
            </div>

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
                <div className="flex items-center justify-between gap-4">
                  <span className="text-muted-foreground">Image</span>
                  <span className="truncate font-mono">{service.image}</span>
                </div>
              )}
              <div className="flex items-center justify-between">
                <span className="text-muted-foreground">ID</span>
                <span className="font-mono">{service.id}</span>
              </div>
            </div>

            <Separator />

            <div className="flex flex-wrap gap-2">
              <Button
                size="sm"
                variant="outline"
                disabled={detect.isPending}
                onClick={() => {
                  void detect
                    .mutateAsync(service.id)
                    .then(() => toast.success("Detected runtime."))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                Detect
              </Button>
              <Button
                size="sm"
                variant="outline"
                disabled={magic.isPending}
                onClick={() => {
                  void magic
                    .mutateAsync(service.id)
                    .then((d) => toast.success(d.hostname))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                <HugeiconsIcon icon={Globe02Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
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
                <HugeiconsIcon icon={Link01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Rotate hook
              </Button>
            </div>

            {hookToken && (
              <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 font-mono text-[11px]">
                <span className="truncate">/v1/hooks/{hookToken}</span>
                <Button size="icon" variant="ghost" className="size-6" onClick={() => copy(`/v1/hooks/${hookToken}`)}>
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

          <TabsContent value="previews" className="flex flex-col gap-3 py-4">
            <div className="flex flex-col gap-2 rounded-lg border p-3">
              <div className="grid grid-cols-2 gap-2">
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
                disabled={createPreview.isPending}
                onClick={() => {
                  void createPreview
                    .mutateAsync({
                      serviceId: service.id,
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
          </TabsContent>
        </Tabs>
      </SheetContent>
    </Sheet>
  );
}
