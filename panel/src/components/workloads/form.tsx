"use client";

import {
  ArrowDown01Icon,
  LockPasswordIcon,
  RefreshIcon,
  Rocket01Icon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useMemo, useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { ProviderMark, RuntimeMark } from "@/components/shared/marks";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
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
import { Switch } from "@/components/ui/switch";
import { errorMessage } from "@/lib/api/errors";
import {
  useProviderBranches,
  useProviderRepos,
  useProviders,
} from "@/lib/api/platform";
import { useCreateService, useProjects } from "@/lib/api/workloads";
import { BUILD_ENGINES } from "@/lib/learning";
import { cn } from "@/lib/utils";

const BUILDER_LABELS: Record<string, string> = {
  auto: "Auto-detect",
  dockerfile: "Dockerfile",
  railpack: "Railpack",
  nixpacks: "Nixpacks",
  buildpacks: "Buildpacks",
  static: "Static site",
  image: "Container image",
};

export function WorkloadForm() {
  const router = useRouter();
  const { activeOrg, href } = useOrgContext();
  const { data: projects = [] } = useProjects();
  const { data: gitProviders = [] } = useProviders("git", activeOrg?.id);
  const { data: registryProviders = [] } = useProviders("registry", activeOrg?.id);
  const create = useCreateService();

  const [projectId, setProjectId] = useState("");
  const [name, setName] = useState("");
  const [environment, setEnvironment] = useState("prod");
  const [engine, setEngine] = useState<string>("auto");

  // Image source
  const [image, setImage] = useState("");
  const [registryId, setRegistryId] = useState("none");

  // Git source
  const [providerId, setProviderId] = useState("none");
  const [repoSearch, setRepoSearch] = useState("");
  const [selectedRepoSlug, setSelectedRepoSlug] = useState("");
  const [manualRepoUrl, setManualRepoUrl] = useState("");
  const [branch, setBranch] = useState("");
  const [magicDomain, setMagicDomain] = useState(true);

  // Builder-specific fields
  const [dockerfile, setDockerfile] = useState("");
  const [publishDir, setPublishDir] = useState("");

  // Optional overrides inside collapsed Advanced section
  const [advancedOpen, setAdvancedOpen] = useState(false);
  const [autoPort, setAutoPort] = useState(true);
  const [port, setPort] = useState("3000");
  const [context, setContext] = useState(".");
  const [buildCmd, setBuildCmd] = useState("");
  const [startCmd, setStartCmd] = useState("");

  const effectiveProject = projectId || projects[0]?.id || "";
  const activeProviderId = providerId === "none" ? "" : providerId;

  const {
    data: repos = [],
    isLoading: reposLoading,
    isFetching: reposFetching,
    error: reposError,
    refetch: refetchRepos,
  } = useProviderRepos(activeProviderId);

  const selectedRepo = useMemo(
    () => repos.find((r) => r.full_name === selectedRepoSlug) ?? null,
    [repos, selectedRepoSlug],
  );

  const {
    data: branches = [],
    isLoading: branchesLoading,
    error: branchesError,
  } = useProviderBranches(activeProviderId, selectedRepo?.full_name ?? "");

  const filteredRepos = useMemo(() => {
    const q = repoSearch.trim().toLowerCase();
    if (!q) return repos;
    return repos.filter((r) => r.full_name.toLowerCase().includes(q));
  }, [repos, repoSearch]);

  const effectiveBranch =
    branch ||
    selectedRepo?.default_branch ||
    branches[0] ||
    (activeProviderId ? "" : "main");

  const resolvedRepoUrl = activeProviderId
    ? selectedRepo?.clone_url ?? ""
    : manualRepoUrl.trim();

  const onSubmit = async () => {
    if (!effectiveProject || name.trim().length < 2) return;
    if (engine === "image" && !image.trim()) {
      toast.error("Enter a container image reference.");
      return;
    }
    if (engine !== "image" && !resolvedRepoUrl) {
      toast.error(
        activeProviderId ? "Select a repository." : "Enter a repository URL.",
      );
      return;
    }

    const spec: Record<string, string> = {};
    if (engine !== "image") {
      if (activeProviderId) spec.provider_id = activeProviderId;
      if (resolvedRepoUrl) spec.repo_url = resolvedRepoUrl;
      if (effectiveBranch) spec.branch = effectiveBranch;
      if (context.trim() && context.trim() !== ".") spec.context = context.trim();
      if (engine === "dockerfile" && dockerfile.trim()) {
        spec.dockerfile = dockerfile.trim();
      }
      if (engine === "static" && publishDir.trim()) {
        spec.publish_dir = publishDir.trim();
      }
      if (buildCmd.trim()) spec.build_cmd = buildCmd.trim();
      if (startCmd.trim()) spec.start_cmd = startCmd.trim();
    }

    try {
      const res = await create.mutateAsync({
        project_id: effectiveProject,
        kind: "app",
        engine,
        name: name.trim(),
        environment,
        image: engine === "image" ? image.trim() : undefined,
        provider_id: engine !== "image" && activeProviderId ? activeProviderId : undefined,
        registry_id:
          engine === "image" && registryId !== "none" ? registryId : undefined,
        port: autoPort ? 0 : Number.parseInt(port, 10) || 3000,
        auto_port: autoPort,
        magic_domain: magicDomain,
        spec_json: Object.keys(spec).length > 0 ? JSON.stringify(spec) : undefined,
      });
      const createdId = "service" in res ? res.service.id : res.id;
      toast.success("Workload created.");
      router.push(href(`/workloads/${createdId}`));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      <div className="flex flex-col gap-1">
        <Link
          href={href("/workloads")}
          className="w-fit text-xs text-muted-foreground transition-colors hover:text-foreground"
        >
          Workloads
        </Link>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">
          New workload
        </h1>
      </div>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Basics</CardTitle>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-4 py-4 sm:grid-cols-3">
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Project</Label>
            <Select value={effectiveProject} onValueChange={setProjectId}>
              <SelectTrigger size="sm" className="w-full text-xs">
                <SelectValue placeholder="Select project" />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {projects.map((p) => (
                    <SelectItem key={p.id} value={p.id} className="text-xs">
                      {p.name}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="wl-name" className="text-xs">Name</Label>
            <Input
              id="wl-name"
              placeholder="web-app"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Environment</Label>
            <Select value={environment} onValueChange={setEnvironment}>
              <SelectTrigger size="sm" className="w-full text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="prod" className="text-xs">Production</SelectItem>
                  <SelectItem value="staging" className="text-xs">Staging</SelectItem>
                  <SelectItem value="dev" className="text-xs">Development</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>
        </CardContent>
      </Card>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Source</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-4 py-4">
          <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Builder</Label>
              <Select value={engine} onValueChange={setEngine}>
                <SelectTrigger size="sm" className="w-full text-xs">
                  <span className="flex min-w-0 flex-1 items-center gap-2">
                    <RuntimeMark runtime={engine} size="xs" />
                    <span className="truncate font-medium text-foreground">
                      {BUILDER_LABELS[engine] ?? engine}
                    </span>
                  </span>
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {BUILD_ENGINES.map((eng) => (
                      <SelectItem key={eng} value={eng} className="text-xs">
                        <span className="flex items-center gap-2">
                          <RuntimeMark runtime={eng} size="xs" />
                          <span className="font-medium text-foreground">
                            {BUILDER_LABELS[eng] ?? eng}
                          </span>
                        </span>
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>

            {engine === "image" ? (
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Registry auth (optional)</Label>
                <Select value={registryId} onValueChange={setRegistryId}>
                  <SelectTrigger size="sm" className="w-full text-xs">
                    <SelectValue placeholder="Public registry" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="none" className="text-xs">
                        Public registry
                      </SelectItem>
                      {registryProviders.map((rp) => (
                        <SelectItem key={rp.id} value={rp.id} className="text-xs">
                          {rp.name}
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>
            ) : (
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <Label className="text-xs">Git provider</Label>
                  {gitProviders.length === 0 && (
                    <Link
                      href={href("/git/new")}
                      className="text-[11px] font-medium text-muted-foreground hover:text-foreground hover:underline"
                    >
                      Connect Git
                    </Link>
                  )}
                </div>
                <Select
                  value={providerId}
                  onValueChange={(next) => {
                    setProviderId(next);
                    setSelectedRepoSlug("");
                    setRepoSearch("");
                    setBranch("");
                  }}
                >
                  <SelectTrigger size="sm" className="w-full text-xs">
                    <SelectValue placeholder="Public or manual URL" />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="none" className="text-xs">
                        Public or manual URL
                      </SelectItem>
                      {gitProviders.map((gp) => (
                        <SelectItem key={gp.id} value={gp.id} className="text-xs">
                          <span className="flex items-center gap-2">
                            <ProviderMark provider={gp.driver} size="xs" />
                            <span>{gp.name}</span>
                          </span>
                        </SelectItem>
                      ))}
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>
            )}
          </div>

          {engine === "image" ? (
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="wl-image" className="text-xs">Image reference</Label>
              <Input
                id="wl-image"
                placeholder="ghcr.io/namespace/app:latest"
                value={image}
                onChange={(e) => setImage(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          ) : activeProviderId ? (
            <div className="flex flex-col gap-3">
              <div className="flex flex-col gap-1.5">
                <div className="flex items-center justify-between gap-2">
                  <Label className="text-xs">Repository</Label>
                  <Button
                    type="button"
                    variant="ghost"
                    size="xs"
                    loading={reposFetching}
                    onClick={() => void refetchRepos()}
                  >
                    <HugeiconsIcon
                      icon={RefreshIcon}
                      data-icon="inline-start"
                      className="size-3"
                      strokeWidth={1.75}
                    />
                    Refresh
                  </Button>
                </div>

                {reposError ? (
                  <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
                    {errorMessage(reposError)}
                  </div>
                ) : (
                  <div className="flex flex-col gap-2">
                    <div className="relative">
                      <HugeiconsIcon
                        icon={Search01Icon}
                        className="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-muted-foreground"
                        strokeWidth={1.75}
                      />
                      <Input
                        placeholder={
                          reposLoading
                            ? "Loading repositories..."
                            : `Filter ${repos.length} repositories`
                        }
                        value={repoSearch}
                        onChange={(e) => setRepoSearch(e.target.value)}
                        className="h-8 pl-8 text-xs"
                      />
                    </div>
                    <Select
                      value={selectedRepoSlug}
                      onValueChange={(next) => {
                        setSelectedRepoSlug(next);
                        const match = repos.find((r) => r.full_name === next);
                        setBranch(match?.default_branch || "");
                      }}
                    >
                      <SelectTrigger size="sm" className="w-full text-xs">
                        <SelectValue
                          placeholder={
                            reposLoading
                              ? "Loading repositories..."
                              : repos.length === 0
                                ? "No repositories found"
                                : "Select repository"
                          }
                        />
                      </SelectTrigger>
                      <SelectContent className="max-h-72 sm:min-w-[300px]">
                        <SelectGroup>
                          {filteredRepos.map((r) => (
                            <SelectItem key={r.full_name} value={r.full_name} className="text-xs">
                              <span className="flex w-full min-w-0 items-center justify-between gap-3">
                                <span className="inline-flex min-w-0 items-center gap-1.5">
                                  {r.private && (
                                    <HugeiconsIcon
                                      icon={LockPasswordIcon}
                                      className="size-3 shrink-0 text-muted-foreground"
                                      strokeWidth={1.75}
                                    />
                                  )}
                                  <span className="truncate font-mono font-medium">
                                    {r.full_name}
                                  </span>
                                </span>
                                <span className="shrink-0 text-[10.5px] text-muted-foreground">
                                  {r.default_branch || "main"}
                                  {r.updated_at ? ` · ${r.updated_at.slice(0, 10)}` : ""}
                                </span>
                              </span>
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  </div>
                )}
              </div>

              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex flex-col gap-1.5">
                  <Label className="text-xs">Branch</Label>
                  {branchesError ? (
                    <Input
                      placeholder={selectedRepo?.default_branch || "main"}
                      value={effectiveBranch}
                      onChange={(e) => setBranch(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  ) : (
                    <Select
                      value={effectiveBranch}
                      onValueChange={setBranch}
                      disabled={!selectedRepo || branchesLoading}
                    >
                      <SelectTrigger size="sm" className="w-full font-mono text-xs">
                        <SelectValue
                          placeholder={
                            !selectedRepo
                              ? "Select repository first"
                              : branchesLoading
                                ? "Loading branches..."
                                : "Select branch"
                          }
                        />
                      </SelectTrigger>
                      <SelectContent>
                        <SelectGroup>
                          {(branches.length > 0
                            ? branches
                            : selectedRepo?.default_branch
                              ? [selectedRepo.default_branch]
                              : []
                          ).map((b) => (
                            <SelectItem key={b} value={b} className="font-mono text-xs">
                              {b}
                            </SelectItem>
                          ))}
                        </SelectGroup>
                      </SelectContent>
                    </Select>
                  )}
                </div>

                {engine === "dockerfile" && (
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="wl-df" className="text-xs">Dockerfile path</Label>
                    <Input
                      id="wl-df"
                      placeholder="Dockerfile"
                      value={dockerfile}
                      onChange={(e) => setDockerfile(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                )}

                {engine === "static" && (
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="wl-pub" className="text-xs">Publish directory</Label>
                    <Input
                      id="wl-pub"
                      placeholder="dist"
                      value={publishDir}
                      onChange={(e) => setPublishDir(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                )}
              </div>
            </div>
          ) : (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5 sm:col-span-2">
                <Label htmlFor="wl-repo" className="text-xs">Repository URL</Label>
                <Input
                  id="wl-repo"
                  placeholder="https://github.com/namespace/repo.git"
                  value={manualRepoUrl}
                  onChange={(e) => setManualRepoUrl(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="wl-branch" className="text-xs">Branch</Label>
                <Input
                  id="wl-branch"
                  placeholder="main"
                  value={effectiveBranch}
                  onChange={(e) => setBranch(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>

              {engine === "dockerfile" && (
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="wl-df" className="text-xs">Dockerfile path</Label>
                  <Input
                    id="wl-df"
                    placeholder="Dockerfile"
                    value={dockerfile}
                    onChange={(e) => setDockerfile(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              )}

              {engine === "static" && (
                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="wl-pub" className="text-xs">Publish directory</Label>
                  <Input
                    id="wl-pub"
                    placeholder="dist"
                    value={publishDir}
                    onChange={(e) => setPublishDir(e.target.value)}
                    className="h-8 font-mono text-xs"
                  />
                </div>
              )}
            </div>
          )}

          <div className="flex items-center justify-between rounded-md border px-3 py-2 text-xs">
            <span>Assign automatic preview domain</span>
            <Switch checked={magicDomain} onCheckedChange={setMagicDomain} />
          </div>

          {/* Collapsible Advanced Section */}
          <div className="rounded-md border">
            <button
              type="button"
              onClick={() => setAdvancedOpen((v) => !v)}
              className="flex w-full items-center justify-between px-3 py-2.5 text-xs font-medium text-foreground transition-colors hover:bg-accent/50"
            >
              <span>Advanced</span>
              <HugeiconsIcon
                icon={ArrowDown01Icon}
                className={cn(
                  "size-3.5 text-muted-foreground transition-transform duration-150",
                  advancedOpen && "rotate-180",
                )}
                strokeWidth={1.75}
              />
            </button>
            {advancedOpen && (
              <div className="flex flex-col gap-3 border-t p-3">
                <div className="flex items-center justify-between rounded-md border px-3 py-2 text-xs">
                  <span>Auto-detect exposed port</span>
                  <Switch checked={autoPort} onCheckedChange={setAutoPort} />
                </div>
                {!autoPort && (
                  <div className="flex flex-col gap-1.5">
                    <Label htmlFor="wl-port" className="text-xs">Container port</Label>
                    <Input
                      id="wl-port"
                      placeholder="3000"
                      value={port}
                      onChange={(e) => setPort(e.target.value)}
                      className="h-8 font-mono text-xs"
                    />
                  </div>
                )}
                {engine !== "image" && (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="wl-context" className="text-xs">Build context</Label>
                      <Input
                        id="wl-context"
                        placeholder="."
                        value={context}
                        onChange={(e) => setContext(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="wl-bcmd" className="text-xs">Build command</Label>
                      <Input
                        id="wl-bcmd"
                        placeholder="npm run build"
                        value={buildCmd}
                        onChange={(e) => setBuildCmd(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                    <div className="flex flex-col gap-1.5">
                      <Label htmlFor="wl-scmd" className="text-xs">Start command</Label>
                      <Input
                        id="wl-scmd"
                        placeholder="npm start"
                        value={startCmd}
                        onChange={(e) => setStartCmd(e.target.value)}
                        className="h-8 font-mono text-xs"
                      />
                    </div>
                  </div>
                )}
              </div>
            )}
          </div>
        </CardContent>
        <CardFooter className="justify-between border-t py-3.5">
          <Button variant="ghost" size="sm" asChild>
            <Link href={href("/workloads")}>Cancel</Link>
          </Button>
          <Button
            size="sm"
            disabled={!effectiveProject || name.trim().length < 2}
            loading={create.isPending}
            onClick={() => void onSubmit()}
          >
            <HugeiconsIcon icon={Rocket01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Create workload
          </Button>
        </CardFooter>
      </Card>
    </FadeIn>
  );
}
