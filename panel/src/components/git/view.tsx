"use client";

import {
  Add01Icon,
  Copy01Icon,
  Delete02Icon,
  GitBranchIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
import { ProviderMark } from "@/components/shared/marks";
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
  useCreateProvider,
  useDeleteProvider,
  useProviders,
  useTestProvider,
} from "@/lib/api/platform";

export function GitView({ mode = "list" }: { mode?: "list" | "new" }) {
  const router = useRouter();
  const { activeOrg, href } = useOrgContext();
  const { data: providers = [], isLoading } = useProviders("git", activeOrg?.id);
  const create = useCreateProvider();
  const test = useTestProvider();
  const del = useDeleteProvider();

  const [name, setName] = useState("");
  const [driver, setDriver] = useState("github");
  const [config, setConfig] = useState('{"token":""}');
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  if (mode === "new") {
    const onCreate = async () => {
      if (!name.trim()) return;
      try {
        await create.mutateAsync({
          org_id: activeOrg?.id,
          kind: "git",
          driver,
          name: name.trim(),
          config,
          encrypted: true,
          enabled: true,
        });
        toast.success("Git provider connected.");
        router.push(href("/git"));
      } catch (err) {
        toast.error(errorMessage(err));
      }
    };

    return (
      <FadeIn className="flex w-full flex-col gap-5">
      <div className="flex flex-col gap-1">
        <Link
          href={href("/git")}
          className="w-fit font-mono text-[11px] text-muted-foreground transition-colors hover:text-foreground"
        >
          Git
        </Link>
        <h1 className="text-xl font-semibold tracking-tight text-foreground">Connect Git provider</h1>
      </div>

        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-4">
            <CardTitle>Provider configuration</CardTitle>
            <CardDescription>Supports GitHub, GitLab, Gitea, and custom SSH/HTTPS remotes.</CardDescription>
          </CardHeader>
          <CardContent className="flex flex-col gap-4 py-4">
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="git-name" className="text-xs">Name</Label>
                <Input
                  id="git-name"
                  placeholder="Production Git"
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  className="h-8 text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Driver</Label>
                <Select value={driver} onValueChange={setDriver}>
                  <SelectTrigger size="sm" className="w-full font-mono text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="github" className="font-mono text-xs">github</SelectItem>
                      <SelectItem value="gitlab" className="font-mono text-xs">gitlab</SelectItem>
                      <SelectItem value="gitea" className="font-mono text-xs">gitea</SelectItem>
                      <SelectItem value="generic" className="font-mono text-xs">generic</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="git-cfg" className="text-xs">Config JSON (token / base_url / secret)</Label>
              <Textarea
                id="git-cfg"
                value={config}
                onChange={(e) => setConfig(e.target.value)}
                className="min-h-32 font-mono text-xs"
              />
            </div>
          </CardContent>
          <CardFooter className="justify-between border-t py-3.5">
            <Button variant="ghost" size="sm" asChild>
              <Link href={href("/git")}>Cancel</Link>
            </Button>
            <Button
              size="sm"
              disabled={!name.trim()}
              loading={create.isPending}
              onClick={() => void onCreate()}
            >
              Connect provider
            </Button>
          </CardFooter>
        </Card>
      </FadeIn>
    );
  }

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Git</h1>
        <Button size="sm" asChild>
          <Link href={href("/git/new")}>
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Connect provider
          </Link>
        </Button>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-9 w-full" />
            <Skeleton className="h-9 w-full" />
          </div>
        ) : providers.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
            <HugeiconsIcon icon={GitBranchIcon} className="size-4" strokeWidth={1.5} />
            No Git providers connected
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Driver</TableHead>
                <TableHead className="h-9 text-xs">Webhook path</TableHead>
                <TableHead className="h-9 text-xs">Status</TableHead>
                <TableHead className="h-9 w-36 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {providers.map((p) => (
                <TableRow key={p.id}>
                  <TableCell className="py-2.5 text-sm font-medium">
                    <span className="inline-flex items-center gap-2.5">
                      <ProviderMark provider={p.driver} size="sm" />
                      <span>{p.name}</span>
                    </span>
                  </TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{p.driver}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">
                    <button
                      type="button"
                      className="inline-flex items-center gap-1.5 hover:underline"
                      onClick={() => {
                        void navigator.clipboard.writeText(`/v1/webhooks/git/${p.id}`);
                        toast.success("Copied webhook path.");
                      }}
                    >
                      /v1/webhooks/git/{p.id.slice(0, 8)}
                      <HugeiconsIcon icon={Copy01Icon} className="size-3" strokeWidth={1.75} />
                    </button>
                  </TableCell>
                  <TableCell className="py-2.5">
                    <StateBadge state={p.enabled ? "active" : "idle"} label={p.enabled ? "enabled" : "disabled"} />
                  </TableCell>
                  <TableCell className="py-2.5 text-right">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="outline"
                        className="h-7 text-[11px]"
                        disabled={test.isPending}
                        onClick={() => {
                          void test
                            .mutateAsync(p.id)
                            .then(() => toast.success("Connection verified."))
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      >
                        Test
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon-sm"
                        aria-label="Delete provider"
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

      <ConfirmDialog
        open={Boolean(toDelete)}
        onOpenChange={(next) => !next && setToDelete(null)}
        title="Remove Git provider"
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
              toast.success("Provider removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
