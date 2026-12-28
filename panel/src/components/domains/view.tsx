"use client";

import {
  Add01Icon,
  ArrowDown01Icon,
  ArrowRight01Icon,
  Delete02Icon,
  Globe02Icon,
  LockPasswordIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { Fragment, useState } from "react";
import { toast } from "sonner";

import {
  DnsInlineCheck,
  isDomainFullyReady,
  isValidDomainInput,
} from "@/components/domains/check";
import { DatabaseDomainPanel } from "@/components/domains/database";
import { PreviewPanel } from "@/components/domains/preview";
import { RulesPanel } from "@/components/domains/rules";
import { TlsDialog } from "@/components/domains/tls";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { EmptyState } from "@/components/shared/empty";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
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
  useCreateDomain,
  useDeleteDomain,
  useDomainsWithTarget,
  useServices,
} from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];

export function DomainsView({ initialTab = "domains" }: { initialTab?: "domains" | "database" | "rules" | "preview" } = {}) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: services = [] } = useServices();
  const [filterSvc, setFilterSvc] = useState("all");
  const { data: domainMeta, isLoading, error: domainsError } = useDomainsWithTarget(
    filterSvc === "all" ? undefined : filterSvc,
  );
  const domains = domainMeta?.domains ?? [];
  const serverIpv4 = domainMeta?.serverIpv4;
  const serverIpv6 = domainMeta?.serverIpv6;
  const serverHostname = domainMeta?.serverHostname;

  const create = useCreateDomain();
  const del = useDeleteDomain();

  const [addOpen, setAddOpen] = useState(false);
  const [probeOpen, setProbeOpen] = useState(false);
  const [probeHost, setProbeHost] = useState("");
  const [expandedRows, setExpandedRows] = useState<Record<string, boolean>>({});
  const [newSvc, setNewSvc] = useState("");
  const [newHost, setNewHost] = useState("");
  const [newPort, setNewPort] = useState("");
  const [tlsTarget, setTlsTarget] = useState<Domain | null>(null);
  const [delTarget, setDelTarget] = useState<Domain | null>(null);

  const toggleRow = (d: Domain) => {
    const currentlyOpen =
      d.id in expandedRows
        ? Boolean(expandedRows[d.id])
        : !isDomainFullyReady(d.dns_status, d.ssl_status);
    setExpandedRows((prev) => ({ ...prev, [d.id]: !currentlyOpen }));
  };

  const onCreate = async () => {
    const svcId = newSvc || services[0]?.id || "";
    if (!svcId || !newHost.trim()) return;
    try {
      const created = await create.mutateAsync({
        service_id: svcId,
        hostname: newHost.trim(),
        port: newPort ? Number.parseInt(newPort, 10) || undefined : undefined,
        https: true,
      });
      setExpandedRows((prev) => ({ ...prev, [created.id]: true }));
      setNewHost("");
      setNewPort("");
      setAddOpen(false);
      toast.success("Domain added. Running DNS check.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onDelete = async () => {
    if (!delTarget) return;
    try {
      await del.mutateAsync(delTarget.id);
      setDelTarget(null);
      toast.success("Domain deleted.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Domains</h1>
        <div className="flex items-center gap-2">
          <Button
            variant="ghost"
            size="sm"
            className="text-muted-foreground hover:text-foreground"
            title="Ad-hoc lookup for any external domain"
            onClick={() => setProbeOpen(true)}
          >
            <HugeiconsIcon icon={Search01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Lookup
          </Button>
          {initialTab === "domains" && (
            <Button size="sm" onClick={() => setAddOpen(true)} disabled={services.length === 0}>
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-4" strokeWidth={1.75} />
              Add domain
            </Button>
          )}
        </div>
      </div>

      <Tabs
        value={initialTab}
        onValueChange={(next) => {
          router.replace(href(next === "domains" ? "/domains" : `/domains/${next}`), { scroll: false });
        }}
      >
        <TabsList>
          <TabsTrigger value="domains">Domains</TabsTrigger>
          <TabsTrigger value="database">Database</TabsTrigger>
          <TabsTrigger value="rules">Rules</TabsTrigger>
          <TabsTrigger value="preview">Preview</TabsTrigger>
        </TabsList>

        <TabsContent value="domains" className="flex flex-col gap-4 pt-4">
          <Select value={filterSvc} onValueChange={setFilterSvc}>
            <SelectTrigger className="h-8 w-full text-xs sm:w-[220px]">
              <SelectValue placeholder="All services" />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="all">All services</SelectItem>
                {services.map((s) => (
                  <SelectItem key={s.id} value={s.id}>
                    {s.name}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>

          {isLoading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </div>
          ) : domainsError ? (
            <div className="rounded-lg border border-dashed py-10 text-center font-mono text-xs text-muted-foreground">
              {domainsError.status === 403 ? "Select service" : errorMessage(domainsError)}
            </div>
          ) : domains.length === 0 ? (
            <EmptyState
              icon={Globe02Icon}
              title="No domains"
              action={
                services.length > 0 ? (
                  <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}>
                    Add domain
                  </Button>
                ) : undefined
              }
            />
          ) : (
            <div className="rounded-lg border bg-card shadow-card">
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-9 text-xs">Hostname</TableHead>
                    <TableHead className="h-9 text-xs">Port</TableHead>
                    <TableHead className="h-9 text-xs">DNS</TableHead>
                    <TableHead className="h-9 text-xs">TLS</TableHead>
                    <TableHead className="h-9 text-xs">Expiry</TableHead>
                    <TableHead className="h-9 text-xs">Mode</TableHead>
                    <TableHead className="h-9 w-28 text-right text-xs">Actions</TableHead>
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {domains.map((d) => {
                    const needsAttention = !isDomainFullyReady(d.dns_status, d.ssl_status);
                    const isExpanded =
                      d.id in expandedRows ? Boolean(expandedRows[d.id]) : needsAttention;
                    return (
                      <Fragment key={d.id}>
                        <TableRow className={isExpanded ? "border-b-0" : undefined}>
                          <TableCell className="py-2.5">
                            <button
                              type="button"
                              onClick={() => toggleRow(d)}
                              className="flex min-w-0 items-center gap-2 text-left font-mono text-xs text-foreground hover:opacity-80"
                              aria-expanded={isExpanded}
                            >
                              <HugeiconsIcon
                                icon={isExpanded ? ArrowDown01Icon : ArrowRight01Icon}
                                className="size-3.5 shrink-0 text-muted-foreground"
                                strokeWidth={1.75}
                              />
                              <span className="truncate">{d.hostname}</span>
                            </button>
                          </TableCell>
                          <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                            {d.port || "auto"}
                          </TableCell>
                          <TableCell className="py-2.5">
                            <StateBadge
                              state={d.dns_status || "pending"}
                              label={(d.dns_status || "pending").replace(/_/g, " ")}
                            />
                          </TableCell>
                          <TableCell className="py-2.5">
                            <StateBadge state={d.ssl_status || "pending"} />
                          </TableCell>
                          <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                            {d.ssl_expiry ? d.ssl_expiry.slice(0, 10) : "—"}
                          </TableCell>
                          <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                            {d.tls_mode || "auto"}
                          </TableCell>
                          <TableCell className="py-2.5 text-right">
                            <div className="inline-flex items-center gap-1">
                              <Button
                                variant="ghost"
                                size="icon"
                                className="size-7"
                                aria-label="TLS settings"
                                onClick={() => setTlsTarget(d)}
                              >
                                <HugeiconsIcon icon={LockPasswordIcon} className="size-3.5" strokeWidth={1.75} />
                              </Button>
                              <Button
                                variant="ghost"
                                size="icon"
                                className="size-7 text-destructive hover:text-destructive"
                                aria-label="Delete domain"
                                onClick={() => setDelTarget(d)}
                              >
                                <HugeiconsIcon icon={Delete02Icon} className="size-3.5" strokeWidth={1.75} />
                              </Button>
                            </div>
                          </TableCell>
                        </TableRow>
                        {isExpanded && (
                          <TableRow className="hover:bg-transparent">
                            <TableCell colSpan={7} className="px-4 pt-0 pb-3.5">
                              <DnsInlineCheck
                                hostname={d.hostname}
                                domainId={d.id}
                                wildcard={d.hostname.startsWith("*.")}
                                initialDnsStatus={d.dns_status}
                                initialSslStatus={d.ssl_status}
                                serverIpv4={serverIpv4}
                                serverIpv6={serverIpv6}
                                serverHostname={serverHostname}
                                autoCheck={needsAttention}
                                compact
                                showRecords
                              />
                            </TableCell>
                          </TableRow>
                        )}
                      </Fragment>
                    );
                  })}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="database" className="pt-4">
          <DatabaseDomainPanel
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
          />
        </TabsContent>

        <TabsContent value="rules" className="pt-4">
          <RulesPanel
            domains={domains}
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
          />
        </TabsContent>

        <TabsContent value="preview" className="pt-4">
          <PreviewPanel
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
          />
        </TabsContent>
      </Tabs>

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">Add domain</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Service</Label>
              <Select value={newSvc || services[0]?.id || ""} onValueChange={setNewSvc}>
                <SelectTrigger className="w-full text-xs">
                  <SelectValue placeholder="Select service" />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {services.map((s) => (
                      <SelectItem key={s.id} value={s.id}>
                        {s.name}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_104px]">
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Hostname</Label>
                <Input
                  type="text"
                  inputMode="url"
                  autoCapitalize="none"
                  autoCorrect="off"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="app.example.com"
                  value={newHost}
                  onChange={(e) => setNewHost(e.target.value)}
                  className="font-mono text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Port</Label>
                <Input
                  placeholder="auto"
                  value={newPort}
                  onChange={(e) => setNewPort(e.target.value)}
                  className="font-mono text-xs"
                />
              </div>
            </div>
            {isValidDomainInput(newHost, newHost.trim().startsWith("*.")) && (
              <DnsInlineCheck
                hostname={newHost}
                wildcard={newHost.trim().startsWith("*.")}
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
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setAddOpen(false)}>
              Cancel
            </Button>
            <Button size="sm" disabled={!newHost.trim()} loading={create.isPending} onClick={() => void onCreate()}>
              Add domain
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <Dialog
        open={probeOpen}
        onOpenChange={(next) => {
          setProbeOpen(next);
          if (!next) {
            setProbeHost("");
          }
        }}
      >
        <DialogContent className="sm:max-w-lg">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">Ad-hoc DNS lookup</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Input
              type="text"
              inputMode="url"
              autoCapitalize="none"
              autoCorrect="off"
              autoComplete="off"
              spellCheck={false}
              placeholder="app.example.com or *.preview.example.com"
              value={probeHost}
              onChange={(e) => setProbeHost(e.target.value)}
              className="font-mono text-xs"
            />
            {isValidDomainInput(probeHost, probeHost.trim().startsWith("*.")) && (
              <DnsInlineCheck
                hostname={probeHost}
                wildcard={probeHost.trim().startsWith("*.")}
                serverIpv4={serverIpv4}
                serverIpv6={serverIpv6}
                serverHostname={serverHostname}
                autoCheck
                debounceMs={500}
                pollIntervalMs={0}
                compact
                showRecords
              />
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setProbeOpen(false)}>
              Close
            </Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <TlsDialog domain={tlsTarget} onClose={() => setTlsTarget(null)} />
      <ConfirmDialog
        open={Boolean(delTarget)}
        onOpenChange={(o) => !o && setDelTarget(null)}
        title="Delete domain"
        description={delTarget ? delTarget.hostname : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => void onDelete()}
      />
    </FadeIn>
  );
}
