"use client";

import {
  Add01Icon,
  Delete02Icon,
  Globe02Icon,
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

  const [hostname, setHostname] = useState("");
  const [port, setPort] = useState(defaultPort && defaultPort > 0 ? String(defaultPort) : "");
  const [https, setHttps] = useState(true);
  const [delTarget, setDelTarget] = useState<Domain | null>(null);

  const [exposeDraft, setExposeDraft] = useState<boolean | null>(null);
  const [extPortDraft, setExtPortDraft] = useState<string | null>(null);
  const [tlsDraft, setTlsDraft] = useState<boolean | null>(null);

  const exposeExternal = exposeDraft ?? Boolean(connection?.expose_external);
  const externalPort =
    extPortDraft ??
    String(
      connection?.external_port && connection.external_port > 0
        ? connection.external_port
        : defaultPort && defaultPort >= 1024
          ? defaultPort
          : 15432,
    );
  const tlsEnabled = tlsDraft ?? (connection?.tls_enabled ?? true);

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
    const parsedPort = Number.parseInt(externalPort, 10) || 0;
    if (exposeExternal && (parsedPort < 1024 || parsedPort > 65535)) {
      toast.error("External port must be between 1024 and 65535.");
      return;
    }
    try {
      await updateAccess.mutateAsync({
        id: serviceId,
        expose_external: exposeExternal,
        external_port: exposeExternal ? parsedPort : 0,
        tls_enabled: exposeExternal ? tlsEnabled : false,
      });
      setExposeDraft(null);
      setExtPortDraft(null);
      setTlsDraft(null);
      toast.success("Public access updated.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      {isDatabase && (
        <Card className="gap-0 py-0">
          <CardHeader className="flex flex-row items-center justify-between gap-3 border-b py-3.5">
            <div>
              <CardTitle className="text-sm font-semibold">Public TCP access</CardTitle>
              <CardDescription className="text-xs">
                Disabled by default. Expose only when external clients need direct access.
              </CardDescription>
            </div>
            <Switch
              checked={exposeExternal}
              onCheckedChange={setExposeDraft}
              aria-label="Enable public TCP access"
            />
          </CardHeader>
          {exposeExternal && (
            <CardContent className="grid grid-cols-1 gap-3 py-4 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="db-ext-port" className="text-xs">External port (1024-65535)</Label>
                <Input
                  id="db-ext-port"
                  type="number"
                  min={1024}
                  max={65535}
                  value={externalPort}
                  onChange={(e) => setExtPortDraft(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="flex items-center justify-between rounded-md border px-3 py-2 text-xs sm:mt-5">
                <span>Require TLS</span>
                <Switch checked={tlsEnabled} onCheckedChange={setTlsDraft} />
              </div>
            </CardContent>
          )}
          <CardFooter className="justify-between border-t py-3">
            <span className="font-mono text-[11px] text-muted-foreground">
              {exposeExternal ? `TCP :${externalPort}${tlsEnabled ? " (TLS)" : ""}` : "Internal network only"}
            </span>
            <Button size="sm" loading={updateAccess.isPending} onClick={() => void onSaveAccess()}>
              Save access
            </Button>
          </CardFooter>
        </Card>
      )}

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
                placeholder={isDatabase ? "db.example.com" : "app.example.com"}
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
          {domains.map((d) => (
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
                <div className="flex items-center gap-2.5">
                  <StateBadge
                    state={d.dns_status || "pending"}
                    label={(d.dns_status || "pending").replace(/_/g, " ")}
                  />
                  <StateBadge state={d.ssl_status || "pending"} />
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
          ))}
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
