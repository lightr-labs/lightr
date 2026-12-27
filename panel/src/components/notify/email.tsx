"use client";

import {
  Mail01Icon,
  RefreshIcon,
  SentIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useMemo, useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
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
import { errorMessage } from "@/lib/api/errors";
import {
  useEmailConfig,
  useEmailLogs,
  useEmailPreferences,
  useRetryEmailLog,
  useSendTestEmail,
  useUpdateEmailConfig,
  useUpdateEmailPreferences,
  type EmailEventPrefDTO,
} from "@/lib/api/platform";

const CATEGORY_ORDER = ["Team", "Auth", "Workloads", "Backups", "Domains", "Host"];

export function EmailPanel() {
  const { activeOrg } = useOrgContext();
  const orgId = activeOrg?.id;

  const { data: cfg, isLoading: cfgLoading } = useEmailConfig(orgId);
  const { data: prefsData, isLoading: prefsLoading } = useEmailPreferences(orgId);
  const saveCfg = useUpdateEmailConfig(orgId);
  const testEmail = useSendTestEmail(orgId);
  const savePrefs = useUpdateEmailPreferences(orgId);
  const retryLog = useRetryEmailLog(orgId);

  const [enabledDraft, setEnabledDraft] = useState<boolean | null>(null);
  const [apiKeyDraft, setApiKeyDraft] = useState("");
  const [fromNameDraft, setFromNameDraft] = useState<string | null>(null);
  const [fromEmailDraft, setFromEmailDraft] = useState<string | null>(null);
  const [replyToDraft, setReplyToDraft] = useState<string | null>(null);

  const [testRecipient, setTestRecipient] = useState("");
  const [testFeedback, setTestFeedback] = useState<{
    ok: boolean;
    message: string;
  } | null>(null);

  const [statusFilter, setStatusFilter] = useState("all");
  const [page, setPage] = useState(1);
  const { data: logsPage, isLoading: logsLoading, refetch: refetchLogs } = useEmailLogs(orgId, {
    status: statusFilter,
    page,
    limit: 20,
  });

  const enabled = enabledDraft ?? cfg?.enabled ?? false;
  const fromName = fromNameDraft ?? cfg?.from_name ?? "lightr";
  const fromEmail = fromEmailDraft ?? cfg?.from_email ?? "";
  const replyTo = replyToDraft ?? cfg?.reply_to ?? "";

  const groupedEvents = useMemo(() => {
    const events = prefsData?.events ?? [];
    const map = new Map<string, EmailEventPrefDTO[]>();
    for (const ev of events) {
      const list = map.get(ev.category) ?? [];
      list.push(ev);
      map.set(ev.category, list);
    }
    return CATEGORY_ORDER.filter((cat) => map.has(cat)).map((cat) => ({
      category: cat,
      items: map.get(cat) ?? [],
    }));
  }, [prefsData?.events]);

  const onSaveConfig = async () => {
    try {
      await saveCfg.mutateAsync({
        enabled,
        api_key: apiKeyDraft.trim() || undefined,
        from_name: fromName.trim() || "lightr",
        from_email: fromEmail.trim(),
        reply_to: replyTo.trim() || undefined,
      });
      setApiKeyDraft("");
      setEnabledDraft(null);
      setFromNameDraft(null);
      setFromEmailDraft(null);
      setReplyToDraft(null);
      toast.success("Email settings saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const onSendTest = async () => {
    if (!testRecipient.trim()) return;
    setTestFeedback(null);
    try {
      const res = await testEmail.mutateAsync(testRecipient.trim());
      if (res.status === "sent") {
        setTestFeedback({
          ok: true,
          message: res.message_id ? `Delivered (${res.message_id})` : "Delivered",
        });
        toast.success("Test email sent.");
      } else {
        setTestFeedback({
          ok: false,
          message: res.error || `Status: ${res.status}`,
        });
      }
    } catch (err) {
      setTestFeedback({ ok: false, message: errorMessage(err) });
    }
  };

  const onTogglePref = async (eventType: string, nextVal: boolean) => {
    try {
      await savePrefs.mutateAsync({ [eventType]: nextVal });
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  const logs = logsPage?.logs ?? [];
  const total = logsPage?.total ?? 0;
  const totalPages = Math.max(1, Math.ceil(total / 20));

  return (
    <div className="flex flex-col gap-5">
      {/* Resend setup card */}
      <Card className="gap-0 py-0">
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3 border-b py-4">
          <div>
            <CardTitle className="flex items-center gap-2 text-sm font-semibold">
              <HugeiconsIcon icon={Mail01Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
              Resend configuration
            </CardTitle>
            <CardDescription className="mt-0.5 text-xs">
              Transactional delivery using encrypted API key storage.
            </CardDescription>
          </div>
          <div className="flex items-center gap-3">
            <StateBadge
              state={cfg?.configured && cfg?.enabled ? "active" : cfg?.configured ? "pending" : "idle"}
              label={cfg?.configured && cfg?.enabled ? "active" : cfg?.configured ? "disabled" : "unconfigured"}
            />
            <div className="flex items-center gap-2">
              <Label htmlFor="resend-enabled" className="text-xs font-medium">
                Enabled
              </Label>
              <Switch
                id="resend-enabled"
                checked={enabled}
                onCheckedChange={setEnabledDraft}
                disabled={cfgLoading}
              />
            </div>
          </div>
        </CardHeader>

        <CardContent className="flex flex-col gap-4 py-4">
          {cfgLoading ? (
            <div className="flex flex-col gap-3">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : (
            <>
              <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <div className="flex flex-col gap-1.5 sm:col-span-2">
                  <div className="flex items-center justify-between gap-2">
                    <Label htmlFor="resend-key" className="text-xs">
                      Resend API key
                    </Label>
                    {cfg?.has_api_key && (
                      <span className="font-mono text-[11px] text-muted-foreground">
                        Saved: {cfg.api_key_masked}
                      </span>
                    )}
                  </div>
                  <Input
                    id="resend-key"
                    type="password"
                    autoComplete="new-password"
                    placeholder={cfg?.has_api_key ? "Leave blank to keep saved key" : "re_..."}
                    value={apiKeyDraft}
                    onChange={(e) => setApiKeyDraft(e.target.value)}
                    className="h-9 font-mono text-xs"
                  />
                </div>

                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="resend-from-name" className="text-xs">
                    From name
                  </Label>
                  <Input
                    id="resend-from-name"
                    placeholder="lightr"
                    value={fromName}
                    onChange={(e) => setFromNameDraft(e.target.value)}
                    className="h-9 text-xs"
                  />
                </div>

                <div className="flex flex-col gap-1.5">
                  <Label htmlFor="resend-from-email" className="text-xs">
                    From email
                  </Label>
                  <Input
                    id="resend-from-email"
                    type="email"
                    placeholder="alerts@example.com"
                    value={fromEmail}
                    onChange={(e) => setFromEmailDraft(e.target.value)}
                    className="h-9 font-mono text-xs"
                  />
                </div>

                <div className="flex flex-col gap-1.5 sm:col-span-2">
                  <Label htmlFor="resend-reply-to" className="text-xs">
                    Reply-to email (optional)
                  </Label>
                  <Input
                    id="resend-reply-to"
                    type="email"
                    placeholder="support@example.com"
                    value={replyTo}
                    onChange={(e) => setReplyToDraft(e.target.value)}
                    className="h-9 font-mono text-xs"
                  />
                </div>
              </div>

              <div className="rounded-lg border bg-muted/25 p-3">
                <div className="flex flex-col gap-2 sm:flex-row sm:items-end">
                  <div className="flex flex-1 flex-col gap-1.5">
                    <Label htmlFor="resend-test-to" className="text-xs">
                      Send test email
                    </Label>
                    <Input
                      id="resend-test-to"
                      type="email"
                      placeholder="you@example.com"
                      value={testRecipient}
                      onChange={(e) => {
                        setTestRecipient(e.target.value);
                        setTestFeedback(null);
                      }}
                      className="h-8 bg-background font-mono text-xs"
                    />
                  </div>
                  <Button
                    type="button"
                    variant="outline"
                    size="sm"
                    disabled={!testRecipient.trim() || !cfg?.configured}
                    loading={testEmail.isPending}
                    onClick={() => void onSendTest()}
                  >
                    <HugeiconsIcon
                      icon={SentIcon}
                      data-icon="inline-start"
                      className="size-3.5"
                      strokeWidth={1.75}
                    />
                    Send test
                  </Button>
                </div>
                {testFeedback && (
                  <p
                    className={
                      testFeedback.ok
                        ? "mt-2 font-mono text-[11px] text-status-connected"
                        : "mt-2 font-mono text-[11px] text-status-unreachable"
                    }
                  >
                    {testFeedback.message}
                  </p>
                )}
              </div>
            </>
          )}
        </CardContent>

        <CardFooter className="justify-end border-t py-3">
          <Button size="sm" loading={saveCfg.isPending} onClick={() => void onSaveConfig()}>
            Save configuration
          </Button>
        </CardFooter>
      </Card>

      {/* Workflow rules card */}
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-4">
          <CardTitle className="text-sm font-semibold">Workflow rules</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Choose which events dispatch emails automatically.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-5 py-4">
          {prefsLoading ? (
            <div className="flex flex-col gap-2">
              <Skeleton className="h-10 w-full" />
              <Skeleton className="h-10 w-full" />
            </div>
          ) : (
            groupedEvents.map((group) => (
              <div key={group.category} className="flex flex-col gap-2">
                <div className="text-[11px] font-semibold uppercase tracking-wider text-muted-foreground">
                  {group.category}
                </div>
                <div className="divide-y rounded-md border">
                  {group.items.map((ev) => (
                    <div
                      key={ev.event_type}
                      className="flex items-center justify-between gap-4 px-3.5 py-2.5"
                    >
                      <div className="min-w-0">
                        <div className="text-xs font-medium text-foreground">{ev.label}</div>
                        <div className="truncate text-[11px] text-muted-foreground">
                          {ev.description}
                        </div>
                      </div>
                      <Switch
                        checked={ev.enabled}
                        disabled={savePrefs.isPending}
                        aria-label={ev.label}
                        onCheckedChange={(checked) => void onTogglePref(ev.event_type, checked)}
                      />
                    </div>
                  ))}
                </div>
              </div>
            ))
          )}
        </CardContent>
      </Card>

      {/* Delivery log table */}
      <Card className="gap-0 py-0">
        <CardHeader className="flex flex-row flex-wrap items-center justify-between gap-3 border-b py-3.5">
          <div>
            <CardTitle className="text-sm font-semibold">Delivery log</CardTitle>
            <CardDescription className="mt-0.5 font-mono text-[11px]">
              {total} {total === 1 ? "delivery" : "deliveries"}
            </CardDescription>
          </div>
          <div className="flex items-center gap-2">
            <Select
              value={statusFilter}
              onValueChange={(next) => {
                setStatusFilter(next);
                setPage(1);
              }}
            >
              <SelectTrigger size="sm" className="w-[130px] text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="all" className="text-xs">All statuses</SelectItem>
                  <SelectItem value="sent" className="text-xs">Sent</SelectItem>
                  <SelectItem value="queued" className="text-xs">Queued</SelectItem>
                  <SelectItem value="failed" className="text-xs">Failed</SelectItem>
                  <SelectItem value="skipped" className="text-xs">Skipped</SelectItem>
                </SelectGroup>
              </SelectContent>
            </Select>
            <Button
              variant="outline"
              size="icon-sm"
              aria-label="Refresh delivery logs"
              onClick={() => void refetchLogs()}
            >
              <HugeiconsIcon icon={RefreshIcon} className="size-3.5" strokeWidth={1.75} />
            </Button>
          </div>
        </CardHeader>

        <CardContent className="p-0">
          {logsLoading ? (
            <div className="flex flex-col gap-2 p-4">
              <Skeleton className="h-9 w-full" />
              <Skeleton className="h-9 w-full" />
            </div>
          ) : logs.length === 0 ? (
            <div className="py-10 text-center text-xs text-muted-foreground">
              No email deliveries yet
            </div>
          ) : (
            <Table>
              <TableHeader>
                <TableRow>
                  <TableHead className="h-9 text-xs">Recipient</TableHead>
                  <TableHead className="h-9 text-xs">Event</TableHead>
                  <TableHead className="h-9 text-xs">Status</TableHead>
                  <TableHead className="h-9 text-xs">Message ID</TableHead>
                  <TableHead className="h-9 text-xs">Time</TableHead>
                  <TableHead className="h-9 w-24 text-right text-xs">Action</TableHead>
                </TableRow>
              </TableHeader>
              <TableBody>
                {logs.map((row) => (
                  <TableRow key={row.id}>
                    <TableCell className="py-2.5">
                      <div className="truncate font-mono text-xs text-foreground">
                        {row.recipient}
                      </div>
                      {row.last_error && (
                        <div
                          className="mt-0.5 truncate text-[10.5px] text-status-unreachable"
                          title={row.last_error}
                        >
                          {row.last_error}
                        </div>
                      )}
                    </TableCell>
                    <TableCell className="py-2.5 font-mono text-[11px] text-muted-foreground">
                      {row.event_type}
                    </TableCell>
                    <TableCell className="py-2.5">
                      <StateBadge
                        state={
                          row.status === "sent"
                            ? "verified"
                            : row.status === "failed"
                              ? "error"
                              : row.status === "queued"
                                ? "pending"
                                : "idle"
                        }
                        label={row.status}
                      />
                    </TableCell>
                    <TableCell className="py-2.5 font-mono text-[11px] text-muted-foreground">
                      {row.provider_message_id || "—"}
                    </TableCell>
                    <TableCell className="py-2.5 font-mono text-[11px] text-muted-foreground tabular-nums">
                      {(row.sent_at || row.created_at).slice(0, 16).replace("T", " ")}
                    </TableCell>
                    <TableCell className="py-2.5 text-right">
                      {row.status === "failed" || row.status === "skipped" ? (
                        <Button
                          variant="outline"
                          size="sm"
                          className="h-7 text-[11px]"
                          disabled={retryLog.isPending || !cfg?.configured}
                          onClick={() => {
                            void retryLog
                              .mutateAsync(row.id)
                              .then((updated) => {
                                if (updated.status === "sent") {
                                  toast.success("Email resent.");
                                } else {
                                  toast.error(updated.last_error || `Status: ${updated.status}`);
                                }
                              })
                              .catch((err) => toast.error(errorMessage(err)));
                          }}
                        >
                          Retry
                        </Button>
                      ) : (
                        <span className="font-mono text-[10.5px] text-muted-foreground">
                          {row.attempts}x
                        </span>
                      )}
                    </TableCell>
                  </TableRow>
                ))}
              </TableBody>
            </Table>
          )}
        </CardContent>

        {totalPages > 1 && (
          <CardFooter className="justify-between border-t py-2.5 text-xs text-muted-foreground">
            <span className="font-mono tabular-nums">
              Page {page} / {totalPages}
            </span>
            <div className="flex items-center gap-1.5">
              <Button
                variant="outline"
                size="sm"
                className="h-7 text-[11px]"
                disabled={page <= 1}
                onClick={() => setPage((p) => Math.max(1, p - 1))}
              >
                Previous
              </Button>
              <Button
                variant="outline"
                size="sm"
                className="h-7 text-[11px]"
                disabled={page >= totalPages}
                onClick={() => setPage((p) => Math.min(totalPages, p + 1))}
              >
                Next
              </Button>
            </div>
          </CardFooter>
        )}
      </Card>
    </div>
  );
}
