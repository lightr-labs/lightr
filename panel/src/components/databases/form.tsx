"use client";

import { Database01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { DatabaseMark, formatDbVersion } from "@/components/shared/marks";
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
import { errorMessage } from "@/lib/api/errors";
import { useDatabaseVersions } from "@/lib/api/platform";
import { useCreateService, useDeployService, useProjects } from "@/lib/api/workloads";
import { cn } from "@/lib/utils";

const DB_PRESETS = [
  { id: "postgres", label: "PostgreSQL", defaultVersion: "19", versions: ["19", "18", "17", "16", "15"], port: 5432 },
  { id: "pgvector", label: "pgvector", defaultVersion: "pg19", versions: ["pg19", "pg18", "pg17", "pg16", "pg15"], port: 5432 },
  { id: "mysql", label: "MySQL", defaultVersion: "9.7", versions: ["9.7", "8.4"], port: 3306 },
  { id: "mariadb", label: "MariaDB", defaultVersion: "12.3", versions: ["12.3", "11.8", "11.4", "10.11"], port: 3306 },
  { id: "redis", label: "Redis", defaultVersion: "8", versions: ["8.12", "8", "7.4"], port: 6379 },
  { id: "valkey", label: "Valkey", defaultVersion: "9.2", versions: ["9.2", "9.1", "9.0", "8.1"], port: 6379 },
  { id: "mongo", label: "MongoDB", defaultVersion: "9.0", versions: ["9.0", "8.3", "8.0", "7.0"], port: 27017 },
  { id: "clickhouse", label: "ClickHouse", defaultVersion: "26", versions: ["26", "25"], port: 8123 },
] as const;

const AUTO_PLACEHOLDER = "Leave blank for auto";

function autoDbName(engine: string): string {
  const shortId =
    typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
      ? crypto.randomUUID().replace(/-/g, "").slice(0, 6)
      : Date.now().toString(36).slice(-6);
  return `${engine}-${shortId}`;
}

export function DatabaseForm() {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: projects = [] } = useProjects();
  const { data: remoteEngines = [] } = useDatabaseVersions();
  const create = useCreateService();
  const deploy = useDeployService();

  const [projectId, setProjectId] = useState("");
  const [name, setName] = useState("");
  const [environment, setEnvironment] = useState("prod");
  const [engine, setEngine] = useState<string>(DB_PRESETS[0].id);
  const [version, setVersion] = useState<string>("");
  const [customTag, setCustomTag] = useState("");
  const [username, setUsername] = useState("");
  const [dbName, setDbName] = useState("");
  const [password, setPassword] = useState("");

  const effectiveProject = projectId || projects[0]?.id || "";
  const activePreset = DB_PRESETS.find((p) => p.id === engine) ?? DB_PRESETS[0];
  const remoteDef = remoteEngines.find((e) => e.name === engine);
  const versionOptions: readonly string[] =
    remoteDef?.supported_versions?.length ? remoteDef.supported_versions : activePreset.versions;
  const defaultVer = remoteDef?.default_version || activePreset.defaultVersion;
  const isCustomVersion = version === "__custom__";
  const effectiveVersion = isCustomVersion
    ? customTag.trim() || defaultVer
    : version && versionOptions.includes(version)
      ? version
      : defaultVer;
  const selectedVersionLabel = isCustomVersion
    ? "Custom tag"
    : formatDbVersion(engine, effectiveVersion, defaultVer).title;

  const onSubmit = async () => {
    if (!effectiveProject) return;
    const spec = JSON.stringify({
      version: effectiveVersion,
      username: username.trim() || undefined,
      db_name: dbName.trim() || undefined,
      password_plain: password || undefined,
      encrypted: false,
    });
    const resolvedName = name.trim() || autoDbName(engine);
    try {
      const res = await create.mutateAsync({
        project_id: effectiveProject,
        kind: "database",
        engine,
        name: resolvedName,
        environment,
        port: remoteDef?.default_port || activePreset.port,
        auto_port: false,
        image: `${engine}:${effectiveVersion}`,
        spec_json: spec,
      });
      const created = "service" in res ? res.service : res;
      if (created.state === "stopped") {
        void deploy.mutateAsync({ id: created.id, noCache: false }).catch(() => {});
      }
      toast.success("Database created. Starting container...");
      router.push(href(`/databases/${created.id}`));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex w-full flex-col gap-5 pb-10">
      <div className="flex flex-col gap-1">
        <Link
          href={href("/databases")}
          className="w-fit text-xs text-muted-foreground transition-colors hover:text-foreground"
        >
          Databases
        </Link>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">
          New database
        </h1>
      </div>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Engine</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-4 py-4">
          <div className="grid grid-cols-1 gap-2.5 sm:grid-cols-2 lg:grid-cols-4">
            {DB_PRESETS.map((preset) => {
              const selected = engine === preset.id;
              return (
                <button
                  key={preset.id}
                  type="button"
                  onClick={() => {
                    setEngine(preset.id);
                    setVersion("");
                    setCustomTag("");
                  }}
                  className={cn(
                    "flex items-center gap-2.5 rounded-lg border px-3 py-2.5 text-left transition-colors",
                    selected
                      ? "border-foreground bg-accent/80 text-foreground"
                      : "border-border bg-card text-muted-foreground hover:bg-accent/50 hover:text-foreground",
                  )}
                >
                  <DatabaseMark engine={preset.id} size="md" />
                  <span className="min-w-0">
                    <span className="block truncate text-xs font-semibold text-foreground">
                      {preset.label}
                    </span>
                    <span className="block truncate text-[11px] tabular-nums text-muted-foreground">
                      Port {preset.port}
                    </span>
                  </span>
                </button>
              );
            })}
          </div>

          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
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
              <Label htmlFor="db-name" className="text-xs">Name</Label>
              <Input
                id="db-name"
                placeholder={AUTO_PLACEHOLDER}
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Version</Label>
              <Select value={isCustomVersion ? "__custom__" : effectiveVersion} onValueChange={setVersion}>
                <SelectTrigger size="sm" className="w-full text-xs">
                  <span className="min-w-0 flex-1 truncate text-left font-medium text-foreground">
                    {selectedVersionLabel}
                  </span>
                </SelectTrigger>
                <SelectContent className="sm:min-w-[240px]">
                  <SelectGroup>
                    {versionOptions.map((v) => {
                      const info = formatDbVersion(engine, v, defaultVer);
                      return (
                        <SelectItem key={v} value={v} className="text-xs">
                          <span className="flex w-full min-w-0 items-center justify-between gap-4">
                            <span className="truncate font-medium text-foreground">
                              {info.title}
                              {info.isDefault && (
                                <span className="ml-1.5 font-normal text-muted-foreground">Latest</span>
                              )}
                            </span>
                            <span className="shrink-0 font-mono text-[10.5px] text-muted-foreground">
                              {info.meta}
                            </span>
                          </span>
                        </SelectItem>
                      );
                    })}
                    <SelectItem value="__custom__" className="text-xs">
                      <span className="font-medium text-foreground">Custom image tag</span>
                    </SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
              {isCustomVersion && (
                <Input
                  placeholder={defaultVer}
                  value={customTag}
                  onChange={(e) => setCustomTag(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              )}
            </div>
          </div>
        </CardContent>
      </Card>

      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Credentials</CardTitle>
        </CardHeader>
        <CardContent className="grid grid-cols-1 gap-3 py-4 sm:grid-cols-2 lg:grid-cols-4">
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
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="db-dbname" className="text-xs">Database name</Label>
            <Input
              id="db-dbname"
              placeholder={AUTO_PLACEHOLDER}
              value={dbName}
              onChange={(e) => setDbName(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="db-user" className="text-xs">Username</Label>
            <Input
              id="db-user"
              placeholder={AUTO_PLACEHOLDER}
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="db-pw" className="text-xs">Password</Label>
            <Input
              id="db-pw"
              type="password"
              placeholder={AUTO_PLACEHOLDER}
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
        </CardContent>
        <CardFooter className="justify-between border-t py-3.5">
          <Button variant="ghost" size="sm" asChild>
            <Link href={href("/databases")}>Cancel</Link>
          </Button>
          <Button
            size="sm"
            disabled={!effectiveProject}
            loading={create.isPending}
            onClick={() => void onSubmit()}
          >
            <HugeiconsIcon icon={Database01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Create database
          </Button>
        </CardFooter>
      </Card>
    </FadeIn>
  );
}
