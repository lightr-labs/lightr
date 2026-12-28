"use client";

import { Globe02Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { toast } from "sonner";

import { BrandMark } from "@/components/shell/brand";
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

export function HostnameSetup({
  initialHostname = "",
  initialized = false,
  authenticated = false,
}: {
  initialHostname?: string;
  initialized?: boolean | null;
  authenticated?: boolean;
}) {
  const router = useRouter();
  const [hostname, setHostname] = useState(initialHostname);
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);

  const onSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    const clean = hostname.trim().toLowerCase().replace(/^https?:\/\//, "").replace(/\/.*$/, "");
    if (!clean) {
      setError("Enter your panel hostname (for example: panel.example.com).");
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const res = await fetch("/api/engine/v1/system/hostname", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ hostname: clean }),
      });
      const data = (await res.json().catch(() => ({}))) as {
        error?: string;
        hostname?: string;
        dns_verified?: boolean;
        caddy_synced?: boolean;
      };
      if (!res.ok) {
        setError(data.error || "Could not configure hostname.");
        return;
      }
      toast.success(
        data.dns_verified
          ? `Hostname ${data.hostname} verified and HTTPS configured.`
          : `Hostname ${data.hostname} saved. Point DNS to this server for automatic HTTPS.`,
      );
      if (initialized === false) {
        router.replace("/setup");
      } else if (authenticated) {
        router.replace("/overview");
      } else {
        router.replace("/login");
      }
    } catch {
      setError("Failed to contact local engine service.");
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <div className="flex min-h-screen w-full items-center justify-center bg-background px-4 py-12">
      <div className="flex w-full max-w-md flex-col gap-5">
        <div className="flex items-center gap-2.5">
          <BrandMark />
          <span className="text-base font-semibold tracking-tight">lightr</span>
        </div>

        <Card className="gap-0 py-0 shadow-card">
          <form onSubmit={(e) => void onSubmit(e)}>
            <CardHeader className="border-b py-4">
              <CardTitle className="flex items-center gap-2 text-sm font-semibold">
                <HugeiconsIcon icon={Globe02Icon} className="size-4 text-muted-foreground" strokeWidth={1.75} />
                Set panel hostname
              </CardTitle>
              <CardDescription className="text-xs">
                Point a DNS A/AAAA record to this server. Caddy configures HTTPS for both the panel and /v1 API on this single hostname.
              </CardDescription>
            </CardHeader>
            <CardContent className="flex flex-col gap-3 py-4">
              <div className="flex flex-col gap-1.5">
                <Label htmlFor="panel-hostname" className="text-xs">Panel hostname</Label>
                <Input
                  id="panel-hostname"
                  type="text"
                  inputMode="url"
                  autoCapitalize="none"
                  autoCorrect="off"
                  autoComplete="off"
                  spellCheck={false}
                  placeholder="panel.example.com"
                  autoFocus
                  value={hostname}
                  onChange={(e) => setHostname(e.target.value)}
                  className="h-9 font-mono text-xs"
                />
              </div>
              {error && (
                <div className="rounded-md border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
                  {error}
                </div>
              )}
            </CardContent>
            <CardFooter className="justify-end border-t py-3">
              <Button type="submit" size="sm" loading={submitting} disabled={!hostname.trim()}>
                Verify and continue
              </Button>
            </CardFooter>
          </form>
        </Card>
      </div>
    </div>
  );
}
