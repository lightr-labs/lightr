"use client";

import {
  Add01Icon,
  Copy01Icon,
  Delete02Icon,
  Globe02Icon,
  RefreshIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import {
  DnsInlineCheck,
  isDomainFullyReady,
  isValidDomainInput,
} from "@/components/domains/check";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { Switch } from "@/components/ui/switch";
import { errorMessage } from "@/lib/api/errors";
import {
  useRetryDomainTLS,
  useUpdateServiceAccess,
  type ServiceConnectionDTO,
} from "@/lib/api/platform";
import type { components } from "@/lib/api/schema";
import { useCreateDomain, useDeleteDomain } from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];

export function AttachDomains({
  serviceId,
  defaultPort,
  domains,
  serverIpv4,
  serverIpv6,
  serverHostname,
  isDatabase = false,
  connection,
}: {
  serviceId: string;
  defaultPort?: number;
  domains: Domain[];
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
  isDatabase?: boolean;
  connection?: ServiceConnectionDTO | null;
}) {
  const createDomain = useCreateDomain();
  const deleteDomain = useDeleteDomain();
  const updateAccess = useUpdateServiceAccess();
  const retryTLS = useRetryDomainTLS();

  const [hostname, setHostname] = useState("");
  const [port, setPort] = useState(defaultPort && defaultPort > 0 ? String(defaultPort) : "");
  const [https, setHttps] = useState(true);
  const [delTarget, setDelTarget] = useState<Domain | null>(null);
  const [tlsStatusMap, setTlsStatusMap] = useState<Record<string, { state: string; error?: string }>>({});

  const [exposeDraft, setExposeDraft] = useState<boolean | null>(null);
  const [restartNeeded, setRestartNeeded] = useState(false);

  const exposeExternal = exposeDraft ?? Boolean(connection?.expose_external);
  const engineName = (connection?.engine || "").toLowerCase();
  const dbDefaultPort =
    engineName === "mysql" || engineName === "mariadb"
      ? 3306
      : engineName === "redis" || engineName === "valkey"
        ? 6379
        : engineName === "mongo"
          ? 27017
          : engineName === "clickhouse"
            ? 9440
            : defaultPort || 5432;
  const routingLabel =
    engineName === "mysql" || engineName === "mariadb"
      ? "Direct :3306 (1 per host)"
      : engineName === "postgres" || engineName === "pgvector"
        ? "TLS SNI + StartupMessage"
        : "TLS SNI";

  const onAddDomain = async () => {
    const host = hostname.trim();
    if (!host) return;
    try {
      await createDomain.mutateAsync({
        service_id: serviceId,
        hostname: host,
        port: port ? Number.parseInt(port, 10) || undefined : undefined,
        https,
      });
      setHostname("");
      toast.success("Domain attached. Checking DNS.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onSaveAccess = async () => {
    try {
      const res = await updateAccess.mutateAsync({
        id: serviceId,
        expose_external: exposeExternal,
        external_port: exposeExternal ? dbDefaultPort : 0,
        tls_enabled: exposeExternal && engineName !== "mysql" && engineName !== "mariadb",
      });
      setExposeDraft(null);
      setRestartNeeded(Boolean(res.restart_required));
      toast.success(
        res.expose_external
          ? `External access active on port ${res.external_port}.`
          : "External access disabled.",
      );
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onRetryTLS = async (domainId: string) => {
    try {
      const res = await retryTLS.mutateAsync(domainId);
      setTlsStatusMap((prev) => ({
        ...prev,
        [domainId]: { state: res.tls_state, error: res.last_error },
      }));
      if (res.tls_state === "active") {
        toast.success("TLS certificate is active.");
      } else if (res.last_error) {
        toast.error(res.last_error);
      } else {
        toast.info(`TLS state: ${res.tls_state}`);
      }
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  if (isDatabase) {
    const internalEndpoint = connection
      ? `${connection.host}:${connection.port}`
      : `${serviceId.slice(0, 8)}:${defaultPort || 5432}`;
    const extDomain = connection?.external_domain || "";
    const activeExtPort = connection?.external_port || dbDefaultPort;
    const extEndpoint = extDomain ? `${extDomain}:${activeExtPort}` : "";
    const extURI = connection?.external_domain_url || (extDomain ? connection?.external_uri || connection?.external_url || "" : "");

    return (
      <div className="flex flex-col gap-4">
        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3.5">
            <CardTitle className="text-sm font-semibold">Isolated internal network</CardTitle>
            <CardDescription className="text-xs">
              Databases stay private inside their organization bridge network with zero direct Docker host port bindings.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-2.5 py-4 text-xs">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-muted-foreground">Internal endpoint</span>
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard.writeText(internalEndpoint);
                  toast.success("Copied internal endpoint.");
                }}
                className="inline-flex items-center gap-1.5 font-mono text-foreground hover:underline"
              >
                <span>{internalEndpoint}</span>
                <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
              </button>
            </div>
            {connection?.network && (
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-muted-foreground">Organization network</span>
                <span className="font-mono text-foreground">{connection.network}</span>
              </div>
            )}
          </CardContent>
        </Card>

        <Card className="gap-0 py-0">
          <CardHeader className="flex flex-row items-center justify-between gap-3 border-b py-3.5">
            <div>
              <CardTitle className="text-sm font-semibold">External access (default port :{dbDefaultPort})</CardTitle>
              <CardDescription className="text-xs">
                Routed by domain hostname through the built-in L4 protocol/SNI router using your custom domain or auto-assigned wildcard subdomain.
              </CardDescription>
            </div>
            <Switch
              checked={exposeExternal}
              onCheckedChange={setExposeDraft}
              aria-label="Enable external access"
            />
          </CardHeader>
          {exposeExternal && (
            <CardContent className="flex flex-col gap-3 py-4">
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex items-center justify-between rounded-md border bg-muted/30 px-3 py-2 text-xs">
                  <span className="text-muted-foreground">External port</span>
                  <span className="font-mono text-[11px] text-foreground">:{activeExtPort}</span>
                </div>
                <div className="flex items-center justify-between rounded-md border bg-muted/30 px-3 py-2 text-xs">
                  <span className="text-muted-foreground">Routing</span>
                  <span className="font-mono text-[11px] text-foreground">{routingLabel}</span>
                </div>
              </div>

              {extEndpoint ? (
                <div className="flex flex-col gap-1.5 rounded-md border bg-muted/40 p-3 text-xs">
                  <div className="flex flex-wrap items-center justify-between gap-2">
                    <span className="text-muted-foreground">External domain endpoint</span>
                    <button
                      type="button"
                      onClick={() => {
                        void navigator.clipboard.writeText(extEndpoint);
                        toast.success("Copied external endpoint.");
                      }}
                      className="inline-flex items-center gap-1.5 font-mono text-foreground hover:underline"
                    >
                      <span>{extEndpoint}</span>
                      <HugeiconsIcon icon={Copy01Icon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                    </button>
                  </div>
                  {extURI && (
                    <div className="flex flex-col gap-1 border-t pt-2">
                      <div className="flex items-center justify-between">
                        <span className="text-muted-foreground">External URI</span>
                        <button
                          type="button"
                          onClick={() => {
                            void navigator.clipboard.writeText(extURI);
                            toast.success("Copied external URI.");
                          }}
                          className="inline-flex items-center gap-1 text-[11px] text-muted-foreground hover:text-foreground"
                        >
                          <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                          Copy
                        </button>
                      </div>
                      <code className="block truncate font-mono text-[11px] text-foreground">
                        {extURI.replace(/:([^:@/]+)@/, ":••••••@")}
                      </code>
                    </div>
                  )}
                </div>
              ) : (
                <div className="rounded-md border border-dashed px-3 py-2 text-xs text-muted-foreground">
                  Save to auto-assign a wildcard preview domain, or attach a custom domain below.
                </div>
              )}

              {restartNeeded && (
                <div className="rounded-md border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-700 dark:text-amber-300">
                  Restart or redeploy this database to apply updated routing settings.
                </div>
              )}
            </CardContent>
          )}
          <CardFooter className="justify-between border-t py-3">
            <span className="font-mono text-[11px] text-muted-foreground">
              {exposeExternal
                ? extDomain
                  ? `${extDomain}:${activeExtPort}`
                  : `Port :${activeExtPort} · domain assigned on save`
                : "Internal network only"}
            </span>
            <Button size="sm" loading={updateAccess.isPending} onClick={() => void onSaveAccess()}>
              Save access
            </Button>
          </CardFooter>
        </Card>

        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3.5">
            <CardTitle className="text-sm font-semibold">Custom domain (optional)</CardTitle>
            <CardDescription className="text-xs">
              Attach a custom hostname for TLS SNI routing and certificates instead of an auto-assigned wildcard subdomain.
            </CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-3 py-4">
            <div className="flex flex-col gap-2 sm:flex-row">
              <Input
                id="db-custom-host"
                placeholder="db.example.com"
                value={hostname}
                onChange={(e) => setHostname(e.target.value)}
                className="h-8 flex-1 font-mono text-xs"
              />
              <Button
                size="sm"
                disabled={!hostname.trim()}
                loading={createDomain.isPending}
                onClick={() => void onAddDomain()}
              >
                <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
                Attach domain
              </Button>
            </div>
            {domains.length > 0 && (
              <div className="flex flex-col gap-2">
                {domains.map((d) => (
                  <div
                    key={d.id}
                    className="flex flex-wrap items-center justify-between gap-2 rounded-md border bg-muted/30 px-3 py-2 text-xs"
                  >
                    <div className="flex min-w-0 items-center gap-2">
                      <HugeiconsIcon icon={Globe02Icon} className="size-3.5 shrink-0 text-muted-foreground" strokeWidth={1.75} />
                      <span className="truncate font-mono text-foreground">{d.hostname}</span>
                      <span className="rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-foreground">
                        {d.kind === "preview" ? "wildcard" : "custom"}
                      </span>
                    </div>
                    <div className="flex items-center gap-2">
                      <StateBadge state={d.dns_status || "pending"} />
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="Delete domain"
                        onClick={() => setDelTarget(d)}
                      >
                        <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                      </Button>
                    </div>
                  </div>
                ))}
              </div>
            )}
          </CardContent>
        </Card>

        <ConfirmDialog
          open={Boolean(delTarget)}
          onOpenChange={(o) => !o && setDelTarget(null)}
          title="Remove domain"
          description={delTarget ? delTarget.hostname : ""}
          confirmLabel="Remove"
          destructive
          pending={deleteDomain.isPending}
          onConfirm={() => {
            if (!delTarget) return;
            void deleteDomain
              .mutateAsync(delTarget.id)
              .then(() => {
                setDelTarget(null);
                toast.success("Domain removed.");
              })
              .catch((err) => toast.error(errorMessage(err)));
          }}
        />
      </div>
    );
  }

  return (
    <div className="flex flex-col gap-4">
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm font-semibold">Add domain</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 py-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_120px]">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="attach-host" className="text-xs">Hostname</Label>
              <Input
                id="attach-host"
                placeholder="app.example.com"
                value={hostname}
                onChange={(e) => setHostname(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="attach-port" className="text-xs">Target port</Label>
              <Input
                id="attach-port"
                placeholder="auto"
                value={port}
                onChange={(e) => setPort(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          </div>
          <div className="flex items-center justify-between rounded-md border px-3 py-2 text-xs">
            <span>Automatic HTTPS (TLS)</span>
            <Switch checked={https} onCheckedChange={setHttps} />
          </div>
          {isValidDomainInput(hostname, hostname.trim().startsWith("*.")) && (
            <DnsInlineCheck
              hostname={hostname}
              wildcard={hostname.trim().startsWith("*.")}
              serverIpv4={serverIpv4}
              serverIpv6={serverIpv6}
              serverHostname={serverHostname}
              autoCheck
              debounceMs={550}
              pollIntervalMs={0}
              compact
              showRecords
            />
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button
            size="sm"
            disabled={!hostname.trim()}
            loading={createDomain.isPending}
            onClick={() => void onAddDomain()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Add domain
          </Button>
        </CardFooter>
      </Card>

      {domains.length === 0 ? (
        <div className="flex flex-col items-center gap-2 rounded-lg border border-dashed py-10 text-xs text-muted-foreground">
          <HugeiconsIcon icon={Globe02Icon} className="size-4" strokeWidth={1.5} />
          <span>No domains attached yet</span>
        </div>
      ) : (
        <div className="flex flex-col gap-3">
          {domains.map((d) => {
            const override = tlsStatusMap[d.id];
            const sslState = override?.state || d.ssl_status || "pending";
            return (
              <div key={d.id} className="flex flex-col gap-2.5 rounded-lg border bg-card p-3.5 shadow-card">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="flex min-w-0 items-center gap-2.5">
                    <span className="truncate font-mono text-xs font-medium text-foreground">
                      {d.hostname}
                    </span>
                    <span className="font-mono text-[11px] text-muted-foreground">
                      :{d.port || defaultPort || "auto"}
                    </span>
                  </div>
                  <div className="flex flex-wrap items-center gap-2">
                    <StateBadge
                      state={d.dns_status || "pending"}
                      label={(d.dns_status || "pending").replace(/_/g, " ")}
                    />
                    <StateBadge state={sslState} />
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-7 px-2 text-[11px]"
                      loading={retryTLS.isPending}
                      onClick={() => void onRetryTLS(d.id)}
                    >
                      <HugeiconsIcon icon={RefreshIcon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                      Retry TLS
                    </Button>
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Delete domain"
                      onClick={() => setDelTarget(d)}
                    >
                      <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                    </Button>
                  </div>
                </div>
                {override?.error && (
                  <div className="rounded-md border border-destructive/30 bg-destructive/5 px-2.5 py-1.5 font-mono text-[11px] text-destructive break-words [overflow-wrap:anywhere]">
                    {override.error}
                  </div>
                )}
                <DnsInlineCheck
                  hostname={d.hostname}
                  domainId={d.id}
                  wildcard={d.hostname.startsWith("*.")}
                  initialDnsStatus={d.dns_status}
                  initialSslStatus={d.ssl_status}
                  serverIpv4={serverIpv4}
                  serverIpv6={serverIpv6}
                  serverHostname={serverHostname}
                  autoCheck={!isDomainFullyReady(d.dns_status, d.ssl_status)}
                  compact
                  showRecords
                />
              </div>
            );
          })}
        </div>
      )}

      <ConfirmDialog
        open={Boolean(delTarget)}
        onOpenChange={(o) => !o && setDelTarget(null)}
        title="Remove domain"
        description={delTarget ? delTarget.hostname : ""}
        confirmLabel="Remove"
        destructive
        pending={deleteDomain.isPending}
        onConfirm={() => {
          if (!delTarget) return;
          void deleteDomain
            .mutateAsync(delTarget.id)
            .then(() => {
              setDelTarget(null);
              toast.success("Domain removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}
