"use client";

import { Add01Icon, Delete02Icon, Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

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
import {
  useCreateRule,
  useDeleteRule,
  useRules,
  useUpdateRule,
} from "@/lib/api/workloads";
import { RULE_KINDS } from "@/lib/learning";

export function RulesPanel({ domainId }: { domainId?: string }) {
  const { data: rules = [], isLoading } = useRules(domainId);
  const create = useCreateRule();
  const update = useUpdateRule();
  const del = useDeleteRule();

  const [name, setName] = useState("");
  const [kind, setKind] = useState<string>(RULE_KINDS[0]);
  const [priority, setPriority] = useState("100");
  const [config, setConfig] = useState("{}");
  const [encrypted, setEncrypted] = useState(true);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      await create.mutateAsync({
        domain_id: domainId || undefined,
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

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-col gap-2.5 rounded-lg border p-3">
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
          <label className="flex items-center gap-2 text-xs">
            <Switch checked={encrypted} onCheckedChange={setEncrypted} />
            <Label className="text-xs font-normal">Encrypted</Label>
          </label>
          <Button
            size="sm"
            className="h-7 text-xs"
            disabled={!name.trim() || create.isPending}
            onClick={() => void onCreate()}
          >
            {create.isPending ? (
              <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
            ) : (
              <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            )}
            Add rule
          </Button>
        </div>
      </div>

      {isLoading ? (
        <p className="text-xs text-muted-foreground">Loading...</p>
      ) : rules.length === 0 ? (
        <div className="rounded-lg border border-dashed py-8 text-center text-xs text-muted-foreground">
          No rules
        </div>
      ) : (
        <div className="rounded-lg border">
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Name</TableHead>
                <TableHead className="h-8 text-xs">Kind</TableHead>
                <TableHead className="h-8 text-xs">Priority</TableHead>
                <TableHead className="h-8 text-xs">Enabled</TableHead>
                <TableHead className="h-8 w-12 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {rules.map((r) => (
                <TableRow key={r.id}>
                  <TableCell className="py-2 text-xs font-medium">{r.name}</TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">{r.kind}</TableCell>
                  <TableCell className="py-2 font-mono text-xs">{r.priority}</TableCell>
                  <TableCell className="py-2">
                    <Switch
                      checked={r.enabled}
                      onCheckedChange={(enabled) => {
                        void update
                          .mutateAsync({ id: r.id, enabled })
                          .catch((err) => toast.error(errorMessage(err)));
                      }}
                    />
                  </TableCell>
                  <TableCell className="py-2 text-right">
                    <Button
                      variant="ghost"
                      size="icon"
                      className="size-7 text-destructive hover:text-destructive"
                      aria-label="Delete rule"
                      onClick={() => {
                        void del
                          .mutateAsync(r.id)
                          .then(() => toast.success("Deleted rule."))
                          .catch((err) => toast.error(errorMessage(err)));
                      }}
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
    </div>
  );
}
