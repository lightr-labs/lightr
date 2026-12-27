"use client";

import { zodResolver } from "@hookform/resolvers/zod";
import {
  CheckmarkCircle02Icon,
  Loading03Icon,
  PlugSocketIcon,
  RefreshIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { useForm } from "react-hook-form";
import { toast } from "sonner";
import { z } from "zod";

import { AuthFrame } from "@/components/auth/frame";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import {
  Form,
  FormControl,
  FormDescription,
  FormField,
  FormItem,
  FormLabel,
  FormMessage,
} from "@/components/ui/form";
import { Input } from "@/components/ui/input";
import { Separator } from "@/components/ui/separator";
import { useEngineStatus, usePairCheck, type PairCheckResult } from "@/lib/api/endpoints";
import { errorMessage } from "@/lib/api/errors";
import type { EngineStatus } from "@/lib/status";

const probeSchema = z.object({
  apiUrl: z
    .string()
    .trim()
    .refine(
      (val) => {
        if (!val) return true;
        try {
          new URL(val);
          return true;
        } catch {
          return false;
        }
      },
      { message: "Enter a valid URL (e.g. https://api.example.com)." },
    ),
});

type ProbeValues = z.infer<typeof probeSchema>;

interface PairViewProps {
  panelVersion: string;
  initialStatus: EngineStatus;
  initialized: boolean | null;
  authenticated: boolean;
}

function EnvStatusRow({ name, set }: { name: string; set: boolean }) {
  return (
    <div className="flex items-center justify-between gap-4">
      <span className="font-mono text-xs text-muted-foreground">{name}</span>
      <Badge variant={set ? "secondary" : "outline"} className="font-normal">
        {set ? "Configured" : "Missing"}
      </Badge>
    </div>
  );
}

export function PairView({
  panelVersion,
  initialStatus,
  initialized,
  authenticated,
}: PairViewProps) {
  const { data: status = initialStatus, refetch } = useEngineStatus(initialStatus);
  const pairCheck = usePairCheck();
  const [result, setResult] = useState<PairCheckResult | null>(null);

  const form = useForm<ProbeValues>({
    resolver: zodResolver(probeSchema),
    defaultValues: { apiUrl: "" },
  });

  const runCheck = async (apiUrl?: string) => {
    try {
      const data = await pairCheck.mutateAsync({
        apiUrl: apiUrl?.trim() || undefined,
        frontendVersion: panelVersion,
      });
      setResult(data);
      if (data.authenticated) {
        toast.success("Engine connected and handshake verified.");
      } else if (data.reachable) {
        toast.info(data.error ?? "Engine endpoint reachable.");
      } else {
        toast.error(data.error ?? "Engine unreachable.");
      }
      await refetch();
    } catch (err) {
      toast.error(errorMessage(err, "Connection check failed."));
    }
  };

  const nextHref = authenticated
    ? "/overview"
    : initialized === false
      ? "/setup"
      : initialized === true
        ? "/login"
        : null;

  const nextLabel = authenticated
    ? "Open overview"
    : initialized === false
      ? "Continue to setup"
      : "Continue to sign in";

  return (
    <AuthFrame
      panelVersion={panelVersion}
      title="Engine connection"
      description="Inspect server environment variables and verify connectivity with your lightr engine."
      footer={
        <>
          <span>Credentials stay strictly server-side.</span>
          {nextHref && (
            <Link href={nextHref} className="font-medium text-foreground hover:underline">
              {nextLabel}
            </Link>
          )}
        </>
      }
    >
      <Card>
        <CardHeader className="flex flex-row items-start justify-between gap-4">
          <div className="flex flex-col gap-1">
            <CardTitle className="flex items-center gap-2 text-sm font-medium">
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Server configuration
            </CardTitle>
            <CardDescription>
              {status.reason ?? `Authenticated to ${status.engineHost}.`}
            </CardDescription>
          </div>
          <Badge variant="outline" className="gap-2 font-normal">
            <StatusDot state={status.state} />
            {getStatusLabel(status.state)}
          </Badge>
        </CardHeader>

        <Separator />

        <CardContent className="flex flex-col gap-3 pt-4">
          <EnvStatusRow name="PANEL_URL" set={status.panelUrlSet} />
          <EnvStatusRow name="API_URL" set={status.apiUrlSet} />
          <EnvStatusRow name="API_KEY" set={status.apiKeySet} />

          {status.engineVersion && (
            <div className="flex items-center justify-between gap-4 pt-1">
              <span className="text-xs text-muted-foreground">Engine version</span>
              <span className="font-mono text-xs">v{status.engineVersion}</span>
            </div>
          )}

          {status.issues.length > 0 && (
            <div className="flex flex-col gap-1 rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
              {status.issues.map((issue) => (
                <span key={issue} className="font-mono">
                  {issue}
                </span>
              ))}
            </div>
          )}

          <Separator className="my-1" />

          <Form {...form}>
            <form
              onSubmit={form.handleSubmit((vals) => runCheck(vals.apiUrl))}
              className="flex flex-col gap-3"
            >
              <FormField
                control={form.control}
                name="apiUrl"
                render={({ field }) => (
                  <FormItem>
                    <FormLabel className="text-xs">Probe endpoint (optional)</FormLabel>
                    <FormControl>
                      <Input
                        placeholder="https://api.example.com"
                        className="font-mono text-xs"
                        {...field}
                      />
                    </FormControl>
                    <FormDescription className="text-xs">
                      Leave empty to test the configured server API_URL with API_KEY.
                    </FormDescription>
                    <FormMessage />
                  </FormItem>
                )}
              />

              <div className="flex items-center gap-2">
                <Button
                  type="submit"
                  className="flex-1 active:scale-[0.98] motion-reduce:transform-none"
                  disabled={pairCheck.isPending}
                >
                  {pairCheck.isPending ? (
                    <HugeiconsIcon
                      icon={Loading03Icon}
                      data-icon="inline-start"
                      className="size-4 animate-spin"
                      strokeWidth={1.75}
                    />
                  ) : (
                    <HugeiconsIcon
                      icon={RefreshIcon}
                      data-icon="inline-start"
                      className="size-4"
                      strokeWidth={1.75}
                    />
                  )}
                  Verify connection
                </Button>
                {nextHref && status.state === "connected" && (
                  <Button variant="outline" asChild>
                    <Link href={nextHref}>{nextLabel}</Link>
                  </Button>
                )}
              </div>
            </form>
          </Form>

          {result && (
            <div className="flex flex-col gap-2 rounded-md border bg-muted/40 p-3 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-foreground">Probe result</span>
                <Badge
                  variant={result.authenticated ? "secondary" : "outline"}
                  className="gap-1 font-normal"
                >
                  {result.authenticated && (
                    <HugeiconsIcon
                      icon={CheckmarkCircle02Icon}
                      className="size-3"
                      strokeWidth={1.75}
                    />
                  )}
                  {result.authenticated
                    ? "Verified"
                    : result.reachable
                      ? "Reachable"
                      : "Failed"}
                </Badge>
              </div>
              {result.hostname && (
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted-foreground">Engine host</span>
                  <span className="font-mono">{result.hostname}</span>
                </div>
              )}
              {result.engineVersion && (
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted-foreground">Engine version</span>
                  <span className="font-mono">v{result.engineVersion}</span>
                </div>
              )}
              {result.handshake && (
                <div className="flex items-center justify-between gap-2">
                  <span className="text-muted-foreground">Release handshake</span>
                  <span className="font-mono">
                    {result.handshake.allowed ? "Compatible" : result.handshake.lock_state ?? "Blocked"}
                  </span>
                </div>
              )}
              {result.error && (
                <p className="text-muted-foreground">{result.error}</p>
              )}
            </div>
          )}
        </CardContent>

        <CardFooter className="border-t pt-3 text-xs text-muted-foreground">
          Update <code className="mx-1 font-mono">.env</code> or{" "}
          <code className="mx-1 font-mono">.env.local</code> on the panel host to change credentials.
        </CardFooter>
      </Card>
    </AuthFrame>
  );
}
