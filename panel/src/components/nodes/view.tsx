"use client";

import {
  Add01Icon,
  ComputerTerminal01Icon,
  Copy01Icon,
  Delete02Icon,
  ServerStack01Icon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { ConfirmDialog } from "@/components/shared/confirm";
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
import { Skeleton } from "@/components/ui/skeleton";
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
  useCreateNode,
  useDeleteNode,
  useJoinCommand,
  useNodes,
  useTestNode,
} from "@/lib/api/platform";

export function NodesView({ mode = "list" }: { mode?: "list" | "new" }) {
  const router = useRouter();
  const { href } = useOrgContext();
  const { data: nodes = [], isLoading } = useNodes();
  const { data: join } = useJoinCommand();
  const create = useCreateNode();
  const test = useTestNode();
  const del = useDeleteNode();

  const [name, setName] = useState("");
  const [hostname, setHostname] = useState("");
  const [token, setToken] = useState("");
  const [toDelete, setToDelete] = useState<{ id: string; name: string } | null>(null);

  if (mode === "new") {
    const onAttach = async () => {
      if (!name.trim() || !hostname.trim() || !token.trim()) return;
      try {
        await create.mutateAsync({
          name: name.trim(),
          hostname: hostname.trim(),
          token: token.trim(),
        });
        toast.success("Node attached.");
        router.push(href("/nodes"));
      } catch (err) {
        toast.error(errorMessage(err));
      }
    };

    return (
      <FadeIn className="flex w-full flex-col gap-5">
        <div className="flex flex-col gap-1">
          <Link
            href={href("/nodes")}
            className="w-fit font-mono text-[11px] text-muted-foreground transition-colors hover:text-foreground"
          >
            Nodes
          </Link>
          <h1 className="text-xl font-semibold tracking-tight text-foreground">Attach node</h1>
        </div>

        {join?.command && (
          <Card className="gap-0 py-0">
            <CardHeader className="border-b py-3.5">
              <CardTitle>Worker install command</CardTitle>
            </CardHeader>
            <CardContent className="flex items-center justify-between gap-2 py-3.5">
              <code className="truncate font-mono text-[11px] text-muted-foreground">
                {join.command}
              </code>
              <Button
                variant="ghost"
                size="icon-xs"
                aria-label="Copy join command"
                onClick={() => {
                  void navigator.clipboard.writeText(join.command);
                  toast.success("Copied.");
                }}
              >
                <HugeiconsIcon icon={Copy01Icon} className="size-3.5" strokeWidth={1.75} />
              </Button>
            </CardContent>
          </Card>
        )}

        <Card className="gap-0 py-0">
          <CardHeader className="border-b py-3.5">
            <CardTitle>Worker credentials</CardTitle>
            <CardDescription>Multi-node orchestration requires an active Enterprise license.</CardDescription>
          </CardHeader>
          <CardContent className="grid grid-cols-1 gap-3 py-4 md:grid-cols-3">
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="node-name" className="text-xs">Node name</Label>
              <Input
                id="node-name"
                placeholder="worker-eu-1"
                value={name}
                onChange={(e) => setName(e.target.value)}
                className="h-8 text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="node-host" className="text-xs">Hostname</Label>
              <Input
                id="node-host"
                placeholder="eu-1.example.com"
                value={hostname}
                onChange={(e) => setHostname(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
            <div className="flex flex-col gap-1.5">
              <Label htmlFor="node-tok" className="text-xs">Worker API key</Label>
              <Input
                id="node-tok"
                type="password"
                value={token}
                onChange={(e) => setToken(e.target.value)}
                className="h-8 font-mono text-xs"
              />
            </div>
          </CardContent>
          <CardFooter className="justify-between border-t py-3.5">
            <Button variant="ghost" size="sm" asChild>
              <Link href={href("/nodes")}>Cancel</Link>
            </Button>
            <Button
              size="sm"
              disabled={!name.trim() || !hostname.trim() || !token.trim()}
              loading={create.isPending}
              onClick={() => void onAttach()}
            >
              Attach node
            </Button>
          </CardFooter>
        </Card>
      </FadeIn>
    );
  }

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight">Nodes</h1>
        <Button size="sm" asChild>
          <Link href={href("/nodes/new")}>
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" strokeWidth={1.75} />
            Attach node
          </Link>
        </Button>
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-9 w-full" />
          </div>
        ) : nodes.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
            <HugeiconsIcon icon={ServerStack01Icon} className="size-4" strokeWidth={1.5} />
            No nodes
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-9 text-xs">Name</TableHead>
                <TableHead className="h-9 text-xs">Hostname</TableHead>
                <TableHead className="h-9 text-xs">Version</TableHead>
                <TableHead className="h-9 text-xs">Services</TableHead>
                <TableHead className="h-9 text-xs">Status</TableHead>
                <TableHead className="h-9 w-28 text-right text-xs" />
              </TableRow>
            </TableHeader>
            <TableBody>
              {nodes.map((n) => (
                <TableRow key={n.id}>
                  <TableCell className="py-2.5 text-sm font-medium">
                    {n.name}
                    {n.local && (
                      <span className="ml-2 font-mono text-[10px] text-muted-foreground">local</span>
                    )}
                  </TableCell>
                  <TableCell className="py-2.5 font-mono text-xs text-muted-foreground">{n.hostname}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs">{n.version || "—"}</TableCell>
                  <TableCell className="py-2.5 font-mono text-xs tabular-nums">{n.service_count}</TableCell>
                  <TableCell className="py-2.5"><StateBadge state={n.status} /></TableCell>
                  <TableCell className="py-2.5 text-right">
                    <div className="inline-flex items-center gap-1">
                      {n.local && (
                        <Button
                          size="sm"
                          variant="outline"
                          className="h-7 text-[11px]"
                          asChild
                        >
                          <Link href={href(`/nodes/${n.id}/terminal`)}>
                            <HugeiconsIcon
                              icon={ComputerTerminal01Icon}
                              data-icon="inline-start"
                              className="size-3.5"
                              strokeWidth={1.75}
                            />
                            Terminal
                          </Link>
                        </Button>
                      )}
                      <Button
                        size="sm"
                        variant="outline"
                        className="h-7 text-[11px]"
                        disabled={test.isPending}
                        onClick={() => {
                          void test
                            .mutateAsync(n.id)
                            .then(() => toast.success("Node reachable."))
                            .catch((err) => toast.error(errorMessage(err)));
                        }}
                      >
                        Test
                      </Button>
                      {!n.local && (
                        <Button
                          variant="ghost"
                          size="icon-sm"
                          aria-label="Delete node"
                          onClick={() => setToDelete({ id: n.id, name: n.name })}
                        >
                          <HugeiconsIcon icon={Delete02Icon} className="size-3.5 text-destructive" strokeWidth={1.75} />
                        </Button>
                      )}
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
        title="Remove node"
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
              toast.success("Node removed.");
            })
            .catch((err) => toast.error(errorMessage(err)));
        }}
      />
    </FadeIn>
  );
}
