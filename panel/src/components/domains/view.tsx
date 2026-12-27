"use client";

import {
  Add01Icon,
  Delete02Icon,
  Globe02Icon,
  LockPasswordIcon,
  RefreshIcon,
  Search01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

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
  useDNSCheck,
  useDomains,
  useServices,
  useVerifyDomain,
} from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];

export function DomainsView({ initialTab = "domains" }: { initialTab?: "domains" | "rules" | "preview" } = {}) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: services = [] } = useServices();
  const [filterSvc, setFilterSvc] = useState("all");
  const { data: domains = [], isLoading, error: domainsError } = useDomains(
    filterSvc === "all" ? undefined : filterSvc,
  );

  const create = useCreateDomain();
  const del = useDeleteDomain();
  const verify = useVerifyDomain();
  const dnsCheck = useDNSCheck();

  const [addOpen, setAddOpen] = useState(false);
  const [probeOpen, setProbeOpen] = useState(false);
  const [probeHost, setProbeHost] = useState("");
  const [probeStatus, setProbeStatus] = useState<string | null>(null);
  const [newSvc, setNewSvc] = useState("");
  const [newHost, setNewHost] = useState("");
  const [newPort, setNewPort] = useState("");
  const [tlsTarget, setTlsTarget] = useState<Domain | null>(null);
  const [delTarget, setDelTarget] = useState<Domain | null>(null);

  const onCreate = async () => {
    const svcId = newSvc || services[0]?.id || "";
    if (!svcId || !newHost.trim()) return;
    try {
      await create.mutateAsync({
        service_id: svcId,
        hostname: newHost.trim(),
        port: newPort ? Number.parseInt(newPort, 10) || undefined : undefined,
        https: true,
      });
      setNewHost("");
      setNewPort("");
      setAddOpen(false);
      toast.success("Domain added.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onProbe = async () => {
    if (!probeHost.trim()) return;
    try {
      const res = await dnsCheck.mutateAsync(probeHost.trim());
      setProbeStatus(`${res.status} · ssl:${res.ssl_status}`);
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
        <h1 className="text-lg font-semibold tracking-tight">Domains &amp; TLS</h1>
        <div className="flex items-center gap-2">
          <Button variant="outline" size="sm" onClick={() => setProbeOpen(true)}>
            <HugeiconsIcon icon={Search01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            DNS check
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)} disabled={services.length === 0}>
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-4" strokeWidth={1.75} />
            Add
          </Button>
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
          <TabsTrigger value="rules">Rules</TabsTrigger>
          <TabsTrigger value="preview">Preview</TabsTrigger>
        </TabsList>

        <TabsContent value="domains" className="flex flex-col gap-4 pt-4">
          <Select value={filterSvc} onValueChange={setFilterSvc}>
            <SelectTrigger className="h-8 w-[220px] text-xs">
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
                  {domains.map((d) => (
                    <TableRow key={d.id}>
                      <TableCell className="py-2.5 font-mono text-xs">{d.hostname}</TableCell>
                      <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                        {d.port || "auto"}
                      </TableCell>
                      <TableCell className="py-2.5">
                        <StateBadge state={d.dns_status || "pending"} />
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
                            aria-label="Verify DNS"
                            disabled={verify.isPending}
                            onClick={() => {
                              void verify
                                .mutateAsync(d.id)
                                .then((res) => toast.success(`${res.hostname}: ${res.status}`))
                                .catch((err) => toast.error(errorMessage(err)));
                            }}
                          >
                            <HugeiconsIcon icon={RefreshIcon} className="size-3.5" strokeWidth={1.75} />
                          </Button>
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
                  ))}
                </TableBody>
              </Table>
            </div>
          )}
        </TabsContent>

        <TabsContent value="rules" className="pt-4">
          <RulesPanel domains={domains} />
        </TabsContent>

        <TabsContent value="preview" className="pt-4">
          <PreviewPanel />
        </TabsContent>
      </Tabs>

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent className="sm:max-w-sm">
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
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Hostname</Label>
              <Input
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
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setAddOpen(false)}>
              Cancel
            </Button>
            <Button size="sm" disabled={!newHost.trim()} loading={create.isPending} onClick={() => void onCreate()}>
              Add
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
            setProbeStatus(null);
          }
        }}
      >
        <DialogContent className="sm:max-w-sm">
          <DialogHeader>
            <DialogTitle className="text-sm font-semibold">DNS / CAA check</DialogTitle>
          </DialogHeader>
          <div className="flex flex-col gap-3">
            <Input
              placeholder="app.example.com"
              value={probeHost}
              onChange={(e) => {
                setProbeHost(e.target.value);
                setProbeStatus(null);
              }}
              className="font-mono text-xs"
            />
            {probeStatus && (
              <div className="rounded-md border bg-muted/40 px-3 py-2 font-mono text-xs">
                {probeStatus}
              </div>
            )}
          </div>
          <DialogFooter>
            <Button variant="outline" size="sm" onClick={() => setProbeOpen(false)}>
              Close
            </Button>
            <Button size="sm" disabled={!probeHost.trim()} loading={dnsCheck.isPending} onClick={() => void onProbe()}>
              Check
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
