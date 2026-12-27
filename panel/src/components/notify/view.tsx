"use client";

import {
  Add01Icon,
  Delete02Icon,
  Notification01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { EmailPanel } from "@/components/notify/email";
import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { useOrgContext } from "@/components/shell/context";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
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
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import {
  useCreateProvider,
  useDeleteProvider,
  useProviders,
  useTestProvider,
} from "@/lib/api/platform";

const DRIVERS = ["webhook", "slack", "discord", "telegram", "smtp"] as const;

const DRIVER_TEMPLATES: Record<string, string> = {
  webhook: '{"url":"https://hooks.example.com/lightr"}',
  slack: '{"webhook_url":"https://hooks.slack.com/services/..."}',
  discord: '{"webhook_url":"https://discord.com/api/webhooks/..."}',
  telegram: '{"bot_token":"","chat_id":""}',
  smtp: '{"host":"","port":587,"username":"","password":"","from":"","to":""}',
};

export function NotifyView() {
  const { activeOrg } = useOrgContext();
  const { data: providers = [], isLoading } = useProviders("notify", activeOrg?.id);
  const create = useCreateProvider();
  const test = useTestProvider();
  const del = useDeleteProvider();

  const [name, setName] = useState("");
  const [driver, setDriver] = useState<string>("webhook");
  const [config, setConfig] = useState<string>(DRIVER_TEMPLATES.webhook ?? "{}");
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  const onCreate = async () => {
    if (!name.trim()) return;
    try {
      await create.mutateAsync({
        org_id: activeOrg?.id,
        kind: "notify",
        driver,
        name: name.trim(),
        config,
        encrypted: true,
        enabled: true,
      });
      setName("");
      toast.success("Channel added.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Notifications</h1>
        <span className="font-mono text-[11px] text-muted-foreground">
          {providers.length} {providers.length === 1 ? "channel" : "channels"}
        </span>
      </div>

      <Tabs defaultValue="email">
        <TabsList>
          <TabsTrigger value="email">Email (Resend)</TabsTrigger>
          <TabsTrigger value="channels">Channels</TabsTrigger>
        </TabsList>

        <TabsContent value="email" className="pt-4">
          <EmailPanel />
        </TabsContent>

        <TabsContent value="channels" className="flex flex-col gap-5 pt-4">
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm">Add channel</CardTitle>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 py-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="notify-name" className="text-xs">Name</Label>
              <Input
                id="notify-name"
                placeholder="Ops alerts"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Driver</Label>
              <Select
                value={driver}
                onValueChange={(next) => {
                  setDriver(next);
                  setConfig(DRIVER_TEMPLATES[next] ?? "{}");
                }}
              >
                <SelectTrigger size="sm" className="w-full font-mono text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {DRIVERS.map((d) => (
                      <SelectItem key={d} value={d} className="font-mono text-xs">
                        {d}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
          </div>
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="notify-cfg" className="text-xs">Config JSON</Label>
            <Textarea
              id="notify-cfg"
              value={config}
              onChange={(e) => setConfig(e.target.value)}
              className="min-h-24 font-mono text-xs"
            />
          </div>
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button
            size="sm"
            disabled={!name.trim()}
            loading={create.isPending}
            onClick={() => void onCreate()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Add channel
          </Button>
        </CardFooter>
      </Card>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
          </div>
        ) : providers.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
            <HugeiconsIcon icon={Notification01Icon} className="size-4" strokeWidth={1.5} />
            No notification channels
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Driver</TableHead>
                <TableHead className="h-9 text-xs">Status</TableHead>
                <TableHead className="h-9 w-36 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {providers.map((p) => (
                <TableRow key={p.id}>
                  <TableCell className="py-2.5 text-sm font-medium">{p.name}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{p.driver}</TableCell>
                  <TableCell className="py-2.5">
                    <StateBadge
                      state={p.enabled ? "active" : "idle"}
                      label={p.enabled ? "enabled" : "disabled"}
                    />
                  </TableCell>
                  <TableCell className="py-2.5 text-right">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        variant="outline"
                        size="sm"
                        className="h-7 text-[11px]"
                        disabled={test.isPending}
                        onClick={() => {
                          void test
                            .mutateAsync(p.id)
                            .then(() => toast.success("Test sent."))
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      >
                        Test
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="Delete channel"
                        onClick={() => setToDelete({ id: p.id, name: p.name })}
                      >
                        <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                      </Button>
                    </div>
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
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Remove channel"
        description={toDelete ? toDelete.name : ""}
        confirmLabel="Remove"
        destructive
        pending={del.isPending}
        onConfirm={() => {
          if (!toDelete) return;
          void del
            .mutateAsync(toDelete.id)
            .then(() => {
              setToDelete(null);
              toast.success("Channel removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
