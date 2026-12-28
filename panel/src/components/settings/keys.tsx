"use client";

import { Add01Icon, Copy01Icon, Delete02Icon, Key01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { ConfirmDialog } from "@/components/shared/confirm";
import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { errorMessage } from "@/lib/api/errors";
import { useApiKeys, useCreateApiKey, useDeleteApiKey, type ApiKeyDTO } from "@/lib/api/platform";

export function ApiKeysManager() {
  const { activeOrg } = useOrgContext();
  const { data: keys = [], isLoading } = useApiKeys(activeOrg?.id);
  const createKey = useCreateApiKey();
  const deleteKey = useDeleteApiKey();

  const [name, setName] = useState("");
  const [scope, setScope] = useState("admin");
  const [expiryDays, setExpiryDays] = useState("90");
  const [rawToken, setRawToken] = useState<string | null>(null);
  const [revokeTarget, setRevokeTarget] = useState<ApiKeyDTO | null>(null);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      const payload: { name: string; scope: string; org_id?: string; expires_in_days?: number } = {
        name: name.trim(),
        scope,
        org_id: activeOrg?.id,
      };
      const days = Number.parseInt(expiryDays, 10);
      if (days > 0) payload.expires_in_days = days;
      const res = await createKey.mutateAsync(payload);
      setRawToken(res.token ?? res.secret ?? null);
      setName("");
      toast.success("API key created. Copy it now — it will not be shown again.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="border-b py-3.5">
        <CardTitle className="flex items-center gap-2 text-sm font-semibold">
          <HugeiconsIcon icon={Key01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
          API keys
        </CardTitle>
        <CardDescription className="text-xs">
          Scoped bearer tokens for public /v1/* automation. Stored SHA-256 hashed in SQLite.
        </CardDescription>
      </CardHeader>

      <CardContent className="flex flex-col gap-4 py-4">
        <div className="grid grid-cols-1 gap-2 sm:grid-cols-[minmax(0,1fr)_130px_130px_auto]">
          <div className="flex flex-col gap-1">
            <Label htmlFor="api-key-name" className="sr-only">Key name</Label>
            <Input
              id="api-key-name"
              placeholder="Key name (e.g. CI deploy)"
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="h-8 text-xs"
            />
          </div>
          <Select value={scope} onValueChange={setScope}>
            <SelectTrigger size="sm" className="w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="viewer" className="text-xs">viewer</SelectItem>
                <SelectItem value="developer" className="text-xs">developer</SelectItem>
                <SelectItem value="admin" className="text-xs">admin</SelectItem>
                <SelectItem value="owner" className="text-xs">owner</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <Select value={expiryDays} onValueChange={setExpiryDays}>
            <SelectTrigger size="sm" className="w-full text-xs">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectGroup>
                <SelectItem value="30" className="text-xs">30 days</SelectItem>
                <SelectItem value="90" className="text-xs">90 days</SelectItem>
                <SelectItem value="365" className="text-xs">1 year</SelectItem>
                <SelectItem value="0" className="text-xs">Never</SelectItem>
              </SelectGroup>
            </SelectContent>
          </Select>
          <Button
            size="sm"
            disabled={!name.trim()}
            loading={createKey.isPending}
            onClick={() => void onCreate()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Create key
          </Button>
        </div>

        {rawToken && (
          <div className="flex flex-col gap-2 rounded-lg border border-emerald-500/30 bg-emerald-500/10 p-3 text-xs">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium text-foreground">
                New API key (shown once — save it securely)
              </span>
              <Button
                size="sm"
                variant="outline"
                className="h-7 text-[11px]"
                onClick={() => {
                  void navigator.clipboard.writeText(rawToken);
                  toast.success("API key copied.");
                }}
              >
                <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                Copy
              </Button>
            </div>
            <code className="block break-all rounded border bg-background px-2.5 py-1.5 font-mono text-[11px] text-foreground">
              {rawToken}
            </code>
          </div>
        )}

        <div className="overflow-x-auto rounded-md border">
          {isLoading ? (
            <div className="py-8 text-center text-xs text-muted-foreground">Loading keys...</div>
          ) : keys.length === 0 ? (
            <div className="py-8 text-center text-xs text-muted-foreground">
              No API keys created yet.
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-8 text-xs">Name</TableHead>
                  <TableHead className="h-8 text-xs">Prefix</TableHead>
                  <TableHead className="h-8 text-xs">Scope</TableHead>
                  <TableHead className="h-8 text-xs">Last used</TableHead>
                  <TableHead className="h-8 text-xs">Expires</TableHead>
                  <TableHead className="h-8 w-16 text-right text-xs" />
                </TableRow>
              </TableHeader>
              <TableBody>
                {keys.map((k) => (
                  <TableRow key={k.id}>
                    <TableCell className="py-2 text-xs font-medium">{k.name}</TableCell>
                    <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                      {k.prefix ? `${k.prefix}…` : `${k.id.slice(0, 8)}…`}
                    </TableCell>
                    <TableCell className="py-2">
                      <StateBadge state="idle" label={k.scope || k.role || "viewer"} />
                    </TableCell>
                    <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                      {(k.used_at || k.last_used_at) ? (k.used_at || k.last_used_at)!.slice(0, 10) : "Never"}
                    </TableCell>
                    <TableCell className="py-2 font-mono text-[11px] text-muted-foreground">
                      {k.expires_at ? k.expires_at.slice(0, 10) : "Never"}
                    </TableCell>
                    <TableCell className="py-2 text-right">
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label={`Revoke ${k.name}`}
                        onClick={() => setRevokeTarget(k)}
                      >
                        <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                      </Button>
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </div>
      </CardContent>

      <ConfirmDialog
        open={Boolean(revokeTarget)}
        onOpenChange={(o) => !o && setRevokeTarget(null)}
        title="Revoke API key"
        description={revokeTarget ? `Revoke "${revokeTarget.name}" immediately? Any client using it will receive 401.` : ""}
        confirmLabel="Revoke"
        destructive
        pending={deleteKey.isPending}
        onConfirm={() => {
          if (!revokeTarget) return;
          void deleteKey
            .mutateAsync(revokeTarget.id)
            .then(() => {
              setRevokeTarget(null);
              toast.success("API key revoked.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </Card>
  );
}
