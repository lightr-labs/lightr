"use client";

import {
  Add01Icon,
  Delete02Icon,
  EyeIcon,
  LockPasswordIcon,
  ViewOffIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { DnsInlineCheck, isDomainFullyReady } from "@/components/domains/check";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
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
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import {
  useCreateRule,
  useDeleteRule,
  useRevealRule,
  useRules,
  useUpdateRule,
} from "@/lib/api/workloads";
import { RULE_KINDS } from "@/lib/learning";

type Domain = components["schemas"]["DomainDTO"];

export function RulesPanel({
  domains = [],
  serverIpv4,
  serverIpv6,
  serverHostname,
}: {
  domains?: Domain[];
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
}) {
  const [selectedDomain, setSelectedDomain] = useState("global");
  const domainId = selectedDomain === "global" ? undefined : selectedDomain;
  const boundDomain = domainId ? domains.find((d) => d.id === domainId) : undefined;
  const { data: rules = [], isLoading, error } = useRules(domainId);
  const create = useCreateRule();
  const update = useUpdateRule();
  const reveal = useRevealRule();
  const del = useDeleteRule();

  const [name, setName] = useState("");
  const [kind, setKind] = useState<string>(RULE_KINDS[0]);
  const [priority, setPriority] = useState("100");
  const [config, setConfig] = useState("{}");
  const [encrypted, setEncrypted] = useState(true);
  const [revealed, setRevealed] = useState<Record<string, string>>({});
  const [deleteTarget, setDeleteTarget] = useState<{ id: string; name: string } | null>(null);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      await create.mutateAsync({
        domain_id: domainId,
        name: name.trim(),
        kind,
        config,
        encrypted,
        priority: Number.parseInt(priority, 10) || 100,
        enabled: true,
      });
      setName("");
      setConfig("{}");
      toast.success("Rule created.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const toggleReveal = async (id: string) => {
    if (id in revealed) {
      setRevealed((prev) => {
        const next = { ...prev };
        delete next[id];
        return next;
      });
      return;
    }
    try {
      const res = await reveal.mutateAsync(id);
      setRevealed((prev) => ({ ...prev, [id]: res.config }));
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      {domains.length > 0 && (
        <Select value={selectedDomain} onValueChange={setSelectedDomain}>
          <SelectTrigger className="h-8 w-full font-mono text-xs sm:w-[240px]">
            <SelectValue placeholder="Global" />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              <SelectItem value="global" className="font-mono text-xs">global</SelectItem>
              {domains.map((d) => (
                <SelectItem key={d.id} value={d.id} className="font-mono text-xs">
                  <span className="flex min-w-0 flex-1 items-center justify-between gap-2">
                    <span className="truncate">{d.hostname}</span>
                    <StateBadge
                      state={d.dns_status || "pending"}
                      label={(d.dns_status || "pending").replace(/_/g, " ")}
                    />
                  </span>
                </SelectItem>
              ))}
            </SelectGroup>
          </SelectContent>
        </Select>
      )}

      {boundDomain && (
        <DnsInlineCheck
          key={boundDomain.id}
          hostname={boundDomain.hostname}
          domainId={boundDomain.id}
          wildcard={boundDomain.hostname.startsWith("*.")}
          initialDnsStatus={boundDomain.dns_status}
          initialSslStatus={boundDomain.ssl_status}
          serverIpv4={serverIpv4}
          serverIpv6={serverIpv6}
          serverHostname={serverHostname}
          autoCheck={!isDomainFullyReady(boundDomain.dns_status, boundDomain.ssl_status)}
          compact
          showRecords
        />
      )}

      <div className="flex flex-col gap-2.5 rounded-lg border bg-card p-3 shadow-card">
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-3">
          <Input
            placeholder="name"
            value={name}
            onChange={(e) => setName(e.target.value)}
            className="h-8 text-xs"
          />
          <Select value={kind} onValueChange={setKind}>
            <SelectTrigger className="h-8 w-full font-mono text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                {RULE_KINDS.map((rk) => (
                  <SelectItem key={rk} value={rk} className="font-mono text-xs">
                    {rk}
                  </SelectItem>
                ))}
              </SelectGroup>
            </SelectContent>
          </Select>
          <Input
            placeholder="100"
            value={priority}
            onChange={(e) => setPriority(e.target.value)}
            className="h-8 font-mono text-xs"
          />
        </div>
        <Textarea
          value={config}
          onChange={(e) => setConfig(e.target.value)}
          className="min-h-16 font-mono text-xs"
          placeholder="{}"
        />
        <div className="flex items-center justify-between gap-2">
          <div className="flex items-center gap-2 text-xs">
            <Switch id="rule-encrypted" checked={encrypted} onCheckedChange={setEncrypted} />
            <Label htmlFor="rule-encrypted" className="text-xs font-normal">
              Encrypted
            </Label>
          </div>
          <Button
            size="sm"
            className="h-7 text-xs"
            disabled={!name.trim()}
            loading={create.isPending}
            onClick={() => void onCreate()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Add rule
          </Button>
        </div>
      </div>

      {isLoading ? (
        <div className="flex flex-col gap-2">
          <Skeleton className="h-8 w-full" />
          <Skeleton className="h-8 w-full" />
        </div>
      ) : error ? (
        <div className="rounded-lg border border-dashed py-8 text-center font-mono text-xs text-muted-foreground">
          {error.status === 403 ? "Select domain" : errorMessage(error)}
        </div>
      ) : rules.length === 0 ? (
        <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          No rules
        </div>
      ) : (
        <div className="rounded-lg border bg-card shadow-card">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Name</TableHead>
                <TableHead className="h-8 text-xs">Kind</TableHead>
                <TableHead className="h-8 text-xs">Config</TableHead>
                <TableHead className="h-8 text-xs">Priority</TableHead>
                <TableHead className="h-8 text-xs">Enabled</TableHead>
                <TableHead className="h-8 w-20 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {rules.map((r) => {
                const isOpen = r.id in revealed;
                return (
                  <TableRow key={r.id}>
                    <TableCell className="py-2 text-xs font-medium">
                      <div className="flex items-center gap-1.5">
                        {r.encrypted && (
                          <HugeiconsIcon icon={LockPasswordIcon} className="size-3 text-muted-foreground" strokeWidth={1.75} />
                        )}
                        <span>{r.name}</span>
                      </div>
                    </TableCell>
                    <TableCell className="py-2 font-mono text-xs text-muted-foreground">{r.kind}</TableCell>
                    <TableCell className="truncate py-2 font-mono text-xs text-muted-foreground">
                      {isOpen ? revealed[r.id] : r.config}
                    </TableCell>
                    <TableCell className="py-2 font-mono text-xs">{r.priority}</TableCell>
                    <TableCell className="py-2">
                      <Switch
                        checked={r.enabled}
                        aria-label={`Toggle ${r.name}`}
                        onCheckedChange={(enabled) => {
                          void update
                            .mutateAsync({ id: r.id, enabled })
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      />
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      <div className="inline-flex items-center gap-1">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label={isOpen ? "Hide config" : "Reveal config"}
                          onClick={() => void toggleReveal(r.id)}
                        >
                          <HugeiconsIcon
                            icon={isOpen ? ViewOffIcon : EyeIcon}
                            className="size-3.5"
                            strokeWidth={1.75}
                          />
                        </Button>
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          className="text-destructive hover:text-destructive"
                          aria-label="Delete rule"
                          disabled={del.isPending}
                          onClick={() => setDeleteTarget({ id: r.id, name: r.name })}
                        >
                          <HugeiconsIcon icon={Delete02Icon} className="size-3.5" strokeWidth={1.75} />
                        </Button>
                      </div>
                    </TableCell>
                  </TableRow>
                );
              })}
            </TableBody>
          </Table>
        </div>
      )}

      <ConfirmDialog
        open={Boolean(deleteTarget)}
        onOpenChange={(next) => !next && setDeleteTarget(null)}
        title="Delete rule"
        description={deleteTarget ? deleteTarget.name : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!deleteTarget) return;
          void del
            .mutateAsync(deleteTarget.id)
            .then(() => {
              setDeleteTarget(null);
              toast.success("Deleted rule.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}
