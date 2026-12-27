"use client";

import {
  Add01Icon,
  Alert02Icon,
  CheckmarkCircle02Icon,
  Delete02Icon,
  Shield01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Alert, AlertDescription, AlertTitle } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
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
import {
  useConfirmShield,
  useCreateShieldRule,
  useDeleteShieldRule,
  useShieldLockouts,
  useShieldRules,
  useShieldStatus,
  useUnlockShield,
} from "@/lib/api/defense";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";

type ShieldRule = components["schemas"]["ShieldRule"];

export function FirewallView({ initialTab = "rules" }: { initialTab?: "rules" | "lockouts" } = {}) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: status, isLoading: statusLoading } = useShieldStatus();
  const { data: rules = [], isLoading: rulesLoading } = useShieldRules();
  const { data: lockouts } = useShieldLockouts();
  const confirmShield = useConfirmShield();
  const createRule = useCreateShieldRule();
  const deleteRule = useDeleteShieldRule();
  const unlock = useUnlockShield();

  const [proto, setProto] = useState("tcp");
  const [portStart, setPortStart] = useState("");
  const [action, setAction] = useState("allow");
  const [sourceCidr, setSourceCidr] = useState("");
  const [description, setDescription] = useState("");
  const [ruleToDelete, setRuleToDelete] = useState<ShieldRule | null>(null);

  const onAddRule = async () => {
    const port = Number.parseInt(portStart, 10);
    if (!Number.isFinite(port) || port < 1 || port > 65535) {
      toast.error("Port must be 1-65535.");
      return;
    }
    try {
      await createRule.mutateAsync({
        proto,
        port_start: port,
        port_end: port,
        action,
        source_cidr: sourceCidr.trim() || undefined,
        enabled: true,
        description: description.trim() || undefined,
      });
      setPortStart("");
      setSourceCidr("");
      setDescription("");
      toast.success("Rule added.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onDeleteRule = async () => {
    if (!ruleToDelete) return;
    try {
      await deleteRule.mutateAsync(ruleToDelete.id);
      setRuleToDelete(null);
      toast.success("Rule removed.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const lockedAccounts = lockouts?.accounts ?? [];
  const bannedSources = lockouts?.sources ?? [];

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">Firewall</h1>
        <StateBadge
          state={status?.enabled ? "active" : "idle"}
          label={status?.enabled ? "enforced" : "disabled"}
        />
      </div>

      {status?.deadman_pending && (
        <Alert variant="warning">
          <HugeiconsIcon icon={Alert02Icon} strokeWidth={1.75} />
          <AlertTitle>Pending confirmation</AlertTitle>
          <AlertDescription className="flex flex-wrap items-center justify-between gap-3">
            <span className="font-mono text-xs">
              Auto-reverts at {status.deadman_deadline?.slice(11, 19) ?? "timeout"} UTC
            </span>
            <Button
              size="sm"
              loading={confirmShield.isPending}
              onClick={() => {
                void confirmShield
                  .mutateAsync()
                  .then(() => toast.success("Policy confirmed."))
                  .catch((err) => toast.error(errorMessage(err)));
              }}
            >
              <HugeiconsIcon icon={CheckmarkCircle02Icon} data-icon="inline-start" strokeWidth={1.75} />
              Confirm policy
            </Button>
          </AlertDescription>
        </Alert>
      )}

      {statusLoading ? (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Skeleton className="h-24 w-full rounded-lg" />
          <Skeleton className="h-24 w-full rounded-lg" />
          <Skeleton className="h-24 w-full rounded-lg" />
          <Skeleton className="h-24 w-full rounded-lg" />
        </div>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <Card className="gap-2 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Default policy</CardTitle>
            </CardHeader>
            <CardContent className="px-4 font-mono text-lg font-semibold text-foreground">
              {status?.default_policy ?? "—"}
            </CardContent>
          </Card>
          <Card className="gap-2 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Critical ports</CardTitle>
            </CardHeader>
            <CardContent className="px-4 font-mono text-sm font-semibold tabular-nums text-foreground">
              ssh:{status?.ssh_port ?? 22} · web:{(status?.web_ports ?? [80, 443]).join(",")}
            </CardContent>
          </Card>
          <Card className="gap-2 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Brute-force defense</CardTitle>
            </CardHeader>
            <CardContent className="px-4 font-mono text-sm font-semibold tabular-nums text-foreground">
              {status?.active_bans ?? 0} bans · {status?.locked_accounts ?? 0} locked
            </CardContent>
          </Card>
          <Card className="gap-2 py-4">
            <CardHeader className="px-4 pb-0">
              <CardTitle className="text-xs font-medium text-muted-foreground">Outbound SSRF guard</CardTitle>
            </CardHeader>
            <CardContent className="px-4">
              <StateBadge state="active" label="enforced (built-in)" />
            </CardContent>
          </Card>
        </div>
      )}

      <Tabs
        value={initialTab}
        onValueChange={(next) => {
          router.replace(href(next === "rules" ? "/firewall" : `/firewall/${next}`), { scroll: false });
        }}
      >
        <TabsList>
          <TabsTrigger value="rules">Rules</TabsTrigger>
          <TabsTrigger value="lockouts">Lockouts &amp; bans</TabsTrigger>
        </TabsList>

        <TabsContent value="rules" className="flex flex-col gap-4 pt-4">
          <div className="flex flex-col gap-2.5 rounded-lg border bg-card p-3 shadow-card">
            <div className="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5">
              <Select value={proto} onValueChange={setProto}>
                <SelectTrigger className="h-8 w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="tcp" className="font-mono text-xs">tcp</SelectItem>
                    <SelectItem value="udp" className="font-mono text-xs">udp</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
              <Input
                placeholder="Port (e.g. 8443)"
                value={portStart}
                onChange={(e) => setPortStart(e.target.value)}
                className="h-8 font-mono text-xs"
              />
              <Select value={action} onValueChange={setAction}>
                <SelectTrigger className="h-8 w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="allow" className="font-mono text-xs">allow</SelectItem>
                    <SelectItem value="deny" className="font-mono text-xs">deny</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
              <Input
                placeholder="CIDR (optional)"
                value={sourceCidr}
                onChange={(e) => setSourceCidr(e.target.value)}
                className="h-8 font-mono text-xs"
              />
              <Button
                size="sm"
                loading={createRule.isPending}
                onClick={() => void onAddRule()}
              >
                <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Add rule
              </Button>
            </div>
            <Input
              placeholder="Label (optional)"
              value={description}
              onChange={(e) => setDescription(e.target.value)}
              className="h-8 text-xs"
            />
          </div>

          <div className="rounded-lg border bg-card shadow-card">
            {rulesLoading ? (
              <div className="flex flex-col gap-2 p-3">
                <Skeleton className="h-8 w-full" />
                <Skeleton className="h-8 w-full" />
              </div>
            ) : rules.length === 0 ? (
              <div className="flex flex-col items-center gap-2 py-10 text-xs text-muted-foreground">
                <HugeiconsIcon icon={Shield01Icon} className="size-4" strokeWidth={1.5} />
                No custom rules
              </div>
            ) : (
              <Table>
                <TableHeader>
                  <TableRow>
                    <TableHead className="h-8 text-xs">Proto</TableHead>
                    <TableHead className="h-8 text-xs">Ports</TableHead>
                    <TableHead className="h-8 text-xs">Action</TableHead>
                    <TableHead className="h-8 text-xs">Source</TableHead>
                    <TableHead className="h-8 text-xs">Label</TableHead>
                    <TableHead className="h-8 w-12 text-right text-xs" />
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {rules.map((r) => (
                    <TableRow key={r.id}>
                      <TableCell className="py-2 font-mono text-xs">{r.proto}</TableCell>
                      <TableCell className="py-2 font-mono text-xs tabular-nums">
                        {r.port_start === r.port_end ? r.port_start : `${r.port_start}-${r.port_end}`}
                      </TableCell>
                      <TableCell className="py-2">
                        <StateBadge state={r.action === "allow" ? "active" : "error"} label={r.action} />
                      </TableCell>
                      <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                        {r.source_cidr || "any"}
                      </TableCell>
                      <TableCell className="py-2 text-xs text-muted-foreground">
                        {r.description || "—"}
                      </TableCell>
                      <TableCell className="py-2 text-right">
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label="Delete rule"
                          onClick={() => setRuleToDelete(r)}
                        >
                          <HugeiconsIcon icon={Delete02Icon} className="text-destructive" strokeWidth={1.75} />
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>
        </TabsContent>

        <TabsContent value="lockouts" className="grid grid-cols-1 gap-4 pt-4 lg:grid-cols-2">
          <div className="rounded-lg border bg-card shadow-card">
            <div className="flex items-center justify-between border-b px-3 py-2 text-xs font-semibold">
              <span>Locked accounts</span>
              <span className="font-mono text-muted-foreground">{lockedAccounts.length}</span>
            </div>
            {lockedAccounts.length === 0 ? (
              <div className="py-8 text-center text-xs text-muted-foreground">None</div>
            ) : (
              <Table>
                <TableBody>
                  {lockedAccounts.map((item) => (
                    <TableRow key={item.target}>
                      <TableCell className="py-2 font-mono text-xs">{item.target}</TableCell>
                      <TableCell className="py-2 text-right">
                        <Button
                          size="xs"
                          variant="secondary"
                          onClick={() => {
                            void unlock
                              .mutateAsync({ account: item.target })
                              .then(() => toast.success("Unlocked."))
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        >
                          Unlock
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>

          <div className="rounded-lg border bg-card shadow-card">
            <div className="flex items-center justify-between border-b px-3 py-2 text-xs font-semibold">
              <span>Banned sources</span>
              <span className="font-mono text-muted-foreground">{bannedSources.length}</span>
            </div>
            {bannedSources.length === 0 ? (
              <div className="py-8 text-center text-xs text-muted-foreground">None</div>
            ) : (
              <Table>
                <TableBody>
                  {bannedSources.map((item) => (
                    <TableRow key={item.target}>
                      <TableCell className="py-2 font-mono text-xs">{item.target}</TableCell>
                      <TableCell className="py-2 text-right">
                        <Button
                          size="xs"
                          variant="secondary"
                          onClick={() => {
                            void unlock
                              .mutateAsync({ ip: item.target })
                              .then(() => toast.success("Unbanned."))
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        >
                          Unban
                        </Button>
                      </TableCell>
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            )}
          </div>
        </TabsContent>
      </Tabs>

      <ConfirmDialog
        open={Boolean(ruleToDelete)}
        onOpenChange={(o) => !o && setRuleToDelete(null)}
        title="Delete firewall rule"
        description={
          ruleToDelete
            ? `${ruleToDelete.proto} ${ruleToDelete.port_start}-${ruleToDelete.port_end} (${ruleToDelete.action})`
            : ""
        }
        confirmLabel="Delete"
        destructive
        pending={deleteRule.isPending}
        onConfirm={() => void onDeleteRule()}
      />
    </FadeIn>
  );
}
