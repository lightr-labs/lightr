"use client";

import {
  Add01Icon,
  Copy01Icon,
  Delete02Icon,
  FloppyDiskIcon,
  ShieldKeyIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { ProviderMark } from "@/components/shared/marks";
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
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { errorMessage } from "@/lib/api/errors";
import {
  type AuthProviderDTO,
  useApiKeys,
  useAuthProviders,
  useCreateApiKey,
  useDeleteApiKey,
  useDeleteAuthProvider,
  useDeletePasskey,
  useDeleteSession,
  usePasskeys,
  useSecurityScans,
  useSecurityWarnings,
  useSessions,
  useTestAuthProvider,
  useTriggerScan,
  useUpsertAuthProvider,
} from "@/lib/api/platform";

export type SecurityTab =
  | "providers"
  | "passkeys"
  | "keys"
  | "sessions"
  | "scans";

const AUTH_KINDS = ["google", "github", "oidc"] as const;

function ProviderEditor({
  kind,
  existing,
}: {
  kind: (typeof AUTH_KINDS)[number];
  existing: AuthProviderDTO | undefined;
}) {
  const upsert = useUpsertAuthProvider();
  const test = useTestAuthProvider();
  const del = useDeleteAuthProvider();

  const [name, setName] = useState(existing?.name ?? kind.toUpperCase());
  const [clientId, setClientId] = useState(existing?.client_id ?? "");
  const [clientSecret, setClientSecret] = useState("");
  const [issuerUrl, setIssuerUrl] = useState(existing?.issuer_url ?? "");
  const [authUrl, setAuthUrl] = useState(existing?.auth_url ?? "");
  const [tokenUrl, setTokenUrl] = useState(existing?.token_url ?? "");
  const [userinfoUrl, setUserinfoUrl] = useState(existing?.userinfo_url ?? "");
  const [enabled, setEnabled] = useState(existing?.enabled ?? false);
  const [confirmDel, setConfirmDel] = useState(false);

  const onSave = async () => {
    try {
      await upsert.mutateAsync({
        kind,
        name: name.trim() || kind.toUpperCase(),
        client_id: clientId.trim(),
        client_secret: clientSecret || undefined,
        issuer_url: issuerUrl.trim() || undefined,
        auth_url: authUrl.trim() || undefined,
        token_url: tokenUrl.trim() || undefined,
        userinfo_url: userinfoUrl.trim() || undefined,
        enabled,
      });
      setClientSecret("");
      toast.success(`${kind} saved.`);
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card className="gap-0 py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-2 border-b py-3.5">
        <div className="flex items-center gap-2.5">
          <ProviderMark provider={kind} size="md" />
          <div>
            <CardTitle className="text-sm capitalize">{kind}</CardTitle>
            {existing?.callback_url && (
              <CardDescription className="mt-0.5 font-mono text-[11px]">
                {existing.callback_url}
              </CardDescription>
            )}
          </div>
        </div>
        <div className="flex items-center gap-2">
          <Switch checked={enabled} onCheckedChange={setEnabled} aria-label={`Enable ${kind}`} />
          <StateBadge state={enabled ? "active" : "idle"} label={enabled ? "on" : "off"} />
        </div>
      </CardHeader>
      <CardContent className="flex flex-col gap-3 py-4">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Display name</Label>
            <Input value={name} onChange={(e) => setName(e.target.value)} className="h-8 text-xs" />
          </div>
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">Client ID</Label>
            <Input value={clientId} onChange={(e) => setClientId(e.target.value)} className="h-8 font-mono text-xs" />
          </div>
        </div>
        <div className="flex flex-col gap-1.5">
          <Label className="text-xs">Client secret</Label>
          <Input
            type="password"
            placeholder={existing?.client_secret ? "Configured (leave blank to keep)" : "Required"}
            value={clientSecret}
            onChange={(e) => setClientSecret(e.target.value)}
            className="h-8 font-mono text-xs"
          />
        </div>
        {kind === "oidc" && (
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label className="text-xs">Issuer URL</Label>
              <Input
                placeholder="https://idp.example.com"
                value={issuerUrl}
                onChange={(e) => setIssuerUrl(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Auth URL (optional)</Label>
              <Input value={authUrl} onChange={(e) => setAuthUrl(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Token URL (optional)</Label>
              <Input value={tokenUrl} onChange={(e) => setTokenUrl(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label className="text-xs">Userinfo URL (optional)</Label>
              <Input value={userinfoUrl} onChange={(e) => setUserinfoUrl(e.target.value)} className="h-8 font-mono text-xs" />
            </div>
          </div>
        )}
        {existing?.authorized_origin && (
          <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2 text-[11px]">
            <span className="text-muted-foreground">Authorized origin</span>
            <button
              type="button"
              className="inline-flex items-center gap-1 font-mono text-foreground hover:underline"
              onClick={() => {
                void navigator.clipboard.writeText(existing.authorized_origin ?? "");
                toast.success("Origin copied.");
              }}
            >
              {existing.authorized_origin}
              <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
            </button>
          </div>
        )}
      </CardContent>
      <CardFooter className="justify-between border-t py-3">
        <div className="flex items-center gap-1.5">
          {existing && (
            <>
              <Button
                variant="outline"
                size="sm"
                className="h-7 text-[11px]"
                disabled={test.isPending}
                onClick={() => {
                  void test
                    .mutateAsync(kind)
                    .then(() => toast.success(`${kind} verified.`))
                    .catch((err) => toast.error(errorMessage(err)));
                }}
              >
                Test
              </Button>
              <Button
                variant="ghost"
                size="sm"
                className="h-7 text-[11px] text-destructive"
                onClick={() => setConfirmDel(true)}
              >
                Remove
              </Button>
            </>
          )}
        </div>
        <Button size="sm" disabled={!clientId.trim()} loading={upsert.isPending} onClick={() => void onSave()}>
          <HugeiconsIcon icon={FloppyDiskIcon} data-icon="inline-start" strokeWidth={1.75} />
          Save
        </Button>
      </CardFooter>

      <ConfirmDialog
        open={confirmDel}
        onOpenChange={setConfirmDel}
        title={`Remove ${kind}`}
        description="Existing passwordless users may lose access."
        confirmLabel="Remove"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          void del
            .mutateAsync(kind)
            .then(() => {
              setConfirmDel(false);
              toast.success(`${kind} removed.`);
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </Card>
  );
}

function PasskeysTab() {
  const { data: passkeys = [], isLoading } = usePasskeys();
  const del = useDeletePasskey();
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  return (
    <div className="rounded-lg border bg-card shadow-card">
      {isLoading ? (
        <div className="p-3">
          <Skeleton className="h-9 w-full" />
        </div>
      ) : passkeys.length === 0 ? (
        <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
          <HugeiconsIcon icon={ShieldKeyIcon} className="size-4" strokeWidth={1.5} />
          No passkeys registered
        </div>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="h-9 text-xs">Name</TableHead>
              <TableHead className="h-9 text-xs">Alg</TableHead>
              <TableHead className="h-9 text-xs">Created</TableHead>
              <TableHead className="h-9 w-14 text-right text-xs" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {passkeys.map((pk) => (
              <TableRow key={pk.id}>
                <TableCell className="py-2.5 text-sm font-medium">{pk.name}</TableCell>
                <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{pk.alg || "—"}</TableCell>
                <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                  {pk.created_at ? pk.created_at.slice(0, 10) : "—"}
                </TableCell>
                <TableCell className="py-2.5 text-right">
                  <Button
                    variant="ghost"
                    size="icon-sm"
                    aria-label="Delete passkey"
                    onClick={() => setToDelete({ id: pk.id, name: pk.name })}
                  >
                    <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                  </Button>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Delete passkey"
        description={toDelete ? toDelete.name : ""}
        confirmLabel="Delete"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toDelete) return;
          void del
            .mutateAsync(toDelete.id)
            .then(() => {
              setToDelete(null);
              toast.success("Passkey deleted.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}

function ApiKeysTab() {
  const { data: keys = [], isLoading } = useApiKeys();
  const create = useCreateApiKey();
  const del = useDeleteApiKey();

  const [name, setName] = useState("");
  const [role, setRole] = useState("developer");
  const [secret, setSecret] = useState<string | null>(null);
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      const res = await create.mutateAsync({ name: name.trim(), role });
      setName("");
      setSecret(res.token ?? res.secret ?? null);
      toast.success("API key created.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">New API key</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 py-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="flex flex-col gap-1.5 sm:col-span-2">
              <Label htmlFor="key-name" className="text-xs">Name</Label>
              <Input
                id="key-name"
                placeholder="CI deploy"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Role</Label>
              <Select value={role} onValueChange={setRole}>
                <SelectTrigger size="sm" className="w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="owner" className="font-mono text-xs">owner</SelectItem>
                    <SelectItem value="admin" className="font-mono text-xs">admin</SelectItem>
                    <SelectItem value="developer" className="font-mono text-xs">developer</SelectItem>
                    <SelectItem value="viewer" className="font-mono text-xs">viewer</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          </div>
          {secret && (
            <div className="flex items-center justify-between gap-2 rounded-md border bg-muted/40 px-3 py-2">
              <span className="truncate font-mono text-xs text-foreground">{secret}</span>
              <Button
                variant="outline"
                size="sm"
                className="h-7 shrink-0 text-[11px]"
                onClick={() => {
                  void navigator.clipboard.writeText(secret);
                  toast.success("Key copied.");
                }}
              >
                <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" strokeWidth={1.75} />
                Copy
              </Button>
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button size="sm" disabled={!name.trim()} loading={create.isPending} onClick={() => void onCreate()}>
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Create key
          </Button>
        </CardFooter>
      </Card>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="p-3">
            <Skeleton className="h-9 w-full" />
          </div>
        ) : keys.length === 0 ? (
          <div className="py-10 text-center text-xs text-muted-foreground">No API keys</div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Prefix</TableHead>
                <TableHead className="h-9 text-xs">Role</TableHead>
                <TableHead className="h-9 w-14 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {keys.map((k) => (
                <TableRow key={k.id}>
                  <TableCell className="py-2.5 text-sm font-medium">{k.name}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{k.prefix || k.id.slice(0, 8)}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{k.role}</TableCell>
                  <TableCell className="py-2.5 text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Revoke key"
                      onClick={() => setToDelete({ id: k.id, name: k.name })}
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

      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Revoke API key"
        description={toDelete ? toDelete.name : ""}
        confirmLabel="Revoke"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toDelete) return;
          void del
            .mutateAsync(toDelete.id)
            .then(() => {
              setToDelete(null);
              toast.success("Key revoked.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}

function SessionsTab() {
  const { data: sessions = [], isLoading } = useSessions();
  const del = useDeleteSession();
  const [toRevoke, setToRevoke] = useState<string | null>(null);

  return (
    <div className="rounded-lg border bg-card shadow-card">
      {isLoading ? (
        <div className="p-3">
          <Skeleton className="h-9 w-full" />
        </div>
      ) : sessions.length === 0 ? (
        <div className="py-10 text-center text-xs text-muted-foreground">No active sessions</div>
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead className="h-9 text-xs">Session</TableHead>
              <TableHead className="h-9 text-xs">IP / Agent</TableHead>
              <TableHead className="h-9 text-xs">Expires</TableHead>
              <TableHead className="h-9 w-14 text-right text-xs" />
            </TableRow>
          </TableHeader>
          <TableBody>
            {sessions.map((s, idx) => {
              const id = String(s.id ?? idx);
              return (
                <TableRow key={id}>
                  <TableCell className="py-2 font-mono text-xs">{id.slice(0, 10)}</TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {String(s.ip ?? s.user_agent ?? "—")}
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {typeof s.expires_at === "string" ? s.expires_at.slice(0, 16).replace("T", " ") : "—"}
                  </TableCell>
                  <TableCell className="py-2 text-right">
                    <Button
                      variant="ghost"
                      size="icon-sm"
                      aria-label="Revoke session"
                      onClick={() => setToRevoke(String(s.id ?? ""))}
                    >
                      <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                    </Button>
                  </TableCell>
                </TableRow>
              );
            })}
          </TableBody>
        </Table>
      )}
      <ConfirmDialog
        open={Boolean(toRevoke)}
        onOpenChange={(next) => !next && setToRevoke(null)}
        title="Revoke session"
        description={toRevoke ? toRevoke.slice(0, 12) : ""}
        confirmLabel="Revoke"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toRevoke) return;
          void del
            .mutateAsync(toRevoke)
            .then(() => {
              setToRevoke(null);
              toast.success("Session revoked.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </div>
  );
}

function ScansTab() {
  const { data: scans = [], isLoading: scansLoading } = useSecurityScans();
  const { data: warnings = [], isLoading: warningsLoading } = useSecurityWarnings();
  const trigger = useTriggerScan();

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-end">
        <Button
          size="sm"
          loading={trigger.isPending}
          onClick={() => {
            void trigger
              .mutateAsync()
              .then(() => toast.success("Security scan started."))
              .catch((err) => toast.error(errorMessage(err)));
          }}
        >
          Run scan
        </Button>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        <div className="border-b px-4 py-3 text-sm font-semibold">Warnings</div>
        {warningsLoading ? (
          <div className="p-3">
            <Skeleton className="h-9 w-full" />
          </div>
        ) : warnings.length === 0 ? (
          <div className="py-10 text-center text-xs text-muted-foreground">No warnings</div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Title</TableHead>
                <TableHead className="h-9 text-xs">Severity</TableHead>
                <TableHead className="h-9 text-xs">Status</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {warnings.map((w, idx) => (
                <TableRow key={String(w.id ?? idx)}>
                  <TableCell className="py-2 text-xs font-medium">{String(w.title ?? w.category ?? "—")}</TableCell>
                  <TableCell className="py-2">
                    <StateBadge state={String(w.severity ?? "low")} />
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {String(w.status ?? "active")}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        <div className="border-b px-4 py-3 text-sm font-semibold">Scan history</div>
        {scansLoading ? (
          <div className="p-3">
            <Skeleton className="h-9 w-full" />
          </div>
        ) : scans.length === 0 ? (
          <div className="py-8 text-center text-xs text-muted-foreground">No scans yet</div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Mode</TableHead>
                <TableHead className="h-9 text-xs">Status</TableHead>
                <TableHead className="h-9 text-xs">Findings</TableHead>
                <TableHead className="h-9 text-xs">Summary</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {scans.map((sc, idx) => (
                <TableRow key={String(sc.id ?? idx)}>
                  <TableCell className="py-2 font-mono text-xs">{String(sc.mode ?? "local")}</TableCell>
                  <TableCell className="py-2">
                    <StateBadge state={String(sc.status ?? "unknown")} />
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs">{String(sc.finding_count ?? 0)}</TableCell>
                  <TableCell className="py-2 text-xs text-muted-foreground">{String(sc.summary ?? "—")}</TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </div>
  );
}

export function SecurityView({ initialTab = "providers" }: { initialTab?: SecurityTab }) {
  const [tab, setTab] = useState<string>(initialTab);
  const { data: providers = [], isLoading: providersLoading } = useAuthProviders();

  return (
    <FadeIn className="flex flex-col gap-5">
      <h1 className="text-lg font-semibold tracking-tight">Security</h1>

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="providers">OAuth / OIDC</TabsTrigger>
          <TabsTrigger value="passkeys">Passkeys</TabsTrigger>
          <TabsTrigger value="keys">API Keys</TabsTrigger>
          <TabsTrigger value="sessions">Sessions</TabsTrigger>
          <TabsTrigger value="scans">Scans</TabsTrigger>
        </TabsList>

        <TabsContent value="providers" className="flex flex-col gap-4 pt-4">
          {providersLoading ? (
            <Skeleton className="h-44 w-full" />
          ) : (
            AUTH_KINDS.map((kind) => {
              const existing = providers.find((p) => p.kind === kind);
              return (
                <ProviderEditor
                  key={`${kind}-${existing?.client_id ?? "new"}-${String(existing?.enabled ?? false)}`}
                  kind={kind}
                  existing={existing}
                />
              );
            })
          )}
        </TabsContent>

        <TabsContent value="passkeys" className="pt-4">
          <PasskeysTab />
        </TabsContent>
        <TabsContent value="keys" className="pt-4">
          <ApiKeysTab />
        </TabsContent>
        <TabsContent value="sessions" className="pt-4">
          <SessionsTab />
        </TabsContent>
        <TabsContent value="scans" className="pt-4">
          <ScansTab />
        </TabsContent>
      </Tabs>
    </FadeIn>
  );
}
