"use client";

import {
  CheckmarkCircle02Icon,
  PlugSocketIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import { AuthFrame } from "@/components/auth/frame";
import { StatusDot, getStatusLabel } from "@/components/shell/dot";
import { Button } from "@/components/ui/button";
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from "@/components/ui/card";
import { Separator } from "@/components/ui/separator";
import { useEngineStatus, usePairCheck, type PairCheckResult } from "@/lib/api/endpoints";
import { errorMessage } from "@/lib/api/errors";
import type { EngineStatus } from "@/lib/status";
import { cn } from "@/lib/utils";

interface PairViewProps {
  panelVersion: string;
  initialStatus: EngineStatus;
  initialized: boolean | null;
  authenticated: boolean;
}

function formatReason(reason?: string | null, engineHost?: string | null) {
  if (!reason) {
    return (
      <>
        Authenticated to{" "}
        <code className="rounded-[4px] bg-muted px-1 py-0.5 font-mono text-[11px] font-medium text-foreground">
          {engineHost ?? "engine"}
        </code>
        <span>.</span>
      </>
    );
  }
  const compact =
    reason === "Set API_URL and API_KEY in the panel server environment."
      ? "Set API_URL and API_KEY in server env."
      : reason;
  const parts = compact.split(/(PANEL_URL|API_URL|API_KEY)/g);
  return parts.map((part, idx) =>
    part === "PANEL_URL" || part === "API_URL" || part === "API_KEY" ? (
      <code
        key={`${part}-${idx}`}
        className="rounded-[4px] bg-muted px-1 py-0.5 font-mono text-[11px] font-medium text-foreground"
      >
        {part}
      </code>
    ) : (
      <span key={`t-${idx}`}>{part}</span>
    ),
  );
}

function EnvStatusRow({ name, set }: { name: string; set: boolean }) {
  return (
    <div className="flex items-center justify-between gap-4 py-0.5">
      <span className="font-mono text-xs font-medium text-foreground">{name}</span>
      <span
        className={cn(
          "inline-flex items-center gap-1.5 font-mono text-[11px]",
          set ? "text-muted-foreground" : "text-status-unconfigured",
        )}
      >
        <span
          className={cn(
            "size-1.5 rounded-full",
            set ? "bg-status-connected" : "bg-status-unconfigured",
          )}
          aria-hidden="true"
        />
        {set ? "set" : "missing"}
      </span>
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

  const runCheck = async () => {
    try {
      const data = await pairCheck.mutateAsync({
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
      description="PANEL_URL · API_URL · API_KEY"
    >
      <Card>
        <CardHeader className="flex flex-col gap-1.5">
          <div className="flex w-full items-center justify-between gap-4">
            <CardTitle className="flex items-center gap-2 text-sm font-semibold text-foreground">
              <HugeiconsIcon
                icon={PlugSocketIcon}
                className="size-4 text-muted-foreground"
                strokeWidth={1.75}
              />
              Server configuration
            </CardTitle>
            <span className="inline-flex shrink-0 items-center gap-1.5 font-mono text-[11px] text-muted-foreground">
              <StatusDot state={status.state} />
              {getStatusLabel(status.state).toLowerCase()}
            </span>
          </div>
          <CardDescription className="w-full truncate">
            {formatReason(status.reason, status.engineHost)}
          </CardDescription>
        </CardHeader>

        <Separator />

        <CardContent className="flex flex-col gap-3 pt-4">
          <EnvStatusRow name="PANEL_URL" set={status.panelUrlSet} />
          <EnvStatusRow name="API_URL" set={status.apiUrlSet} />
          <EnvStatusRow name="API_KEY" set={status.apiKeySet} />

          {status.engineVersion && (
            <div className="flex items-center justify-between gap-4 pt-1">
              <span className="text-xs text-muted-foreground">Engine version</span>
              <span className="font-mono text-xs text-foreground">v{status.engineVersion}</span>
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

          {result && (
            <div className="flex flex-col gap-2 rounded-md border bg-muted/40 p-3 text-xs">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium text-foreground">Handshake</span>
                <span
                  className={cn(
                    "inline-flex items-center gap-1.5 font-mono text-[11px]",
                    result.authenticated
                      ? "text-status-connected"
                      : result.reachable
                        ? "text-status-unconfigured"
                        : "text-status-unreachable",
                  )}
                >
                  {result.authenticated && (
                    <HugeiconsIcon
                      icon={CheckmarkCircle02Icon}
                      className="size-3.5 text-status-connected"
                      strokeWidth={1.75}
                    />
                  )}
                  {result.authenticated
                    ? "verified"
                    : result.reachable
                      ? "reachable"
                      : "failed"}
                </span>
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

        <CardFooter className="flex items-center justify-between gap-3 border-t">
          {nextHref ? (
            <>
              <Button
                type="button"
                variant="secondary"
                size="sm"
                loading={pairCheck.isPending}
                onClick={() => void runCheck()}
              >
                <HugeiconsIcon
                  icon={CheckmarkCircle02Icon}
                  data-icon="inline-start"
                  strokeWidth={1.75}
                />
                Verify
              </Button>
              <Button size="sm" asChild>
                <Link href={nextHref}>{nextLabel}</Link>
              </Button>
            </>
          ) : (
            <>
              <span className="font-mono text-[11px] text-muted-foreground">
                server-only · .env / .env.local
              </span>
              <Button
                type="button"
                size="sm"
                loading={pairCheck.isPending}
                onClick={() => void runCheck()}
              >
                <HugeiconsIcon
                  icon={CheckmarkCircle02Icon}
                  data-icon="inline-start"
                  strokeWidth={1.75}
                />
                Verify connection
              </Button>
            </>
          )}
        </CardFooter>
      </Card>
    </AuthFrame>
  );
}
