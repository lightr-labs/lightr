"use client";

import { Globe02Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import Link from "next/link";
import { useState } from "react";
import { toast } from "sonner";

import {
  DnsInlineCheck,
  DnsRecordsTable,
  buildFallbackRecords,
  isDnsVerified,
  isValidDomainInput,
  normalizeHostname,
} from "@/components/domains/check";
import { StateBadge } from "@/components/shared/badge";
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
import { errorMessage } from "@/lib/api/errors";
import { useDatabaseDomain, useProviders, useSetDatabaseDomain } from "@/lib/api/platform";
import type { components } from "@/lib/api/schema";

type DNSResult = components["schemas"]["DNSResult"];

export function DatabaseDomainPanel({
  serverIpv4: fallbackIpv4,
  serverIpv6: fallbackIpv6,
  serverHostname: fallbackHost,
}: {
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
} = {}) {
  const { activeOrg, href } = useOrgContext();
  const { data } = useDatabaseDomain(activeOrg?.id, { check: true });
  const { data: dnsProviders = [] } = useProviders("dns", activeOrg?.id);
  const save = useSetDatabaseDomain();

  const [domainDraft, setDomainDraft] = useState<string | null>(null);
  const [providerDraft, setProviderDraft] = useState<string | null>(null);
  const [liveResult, setLiveResult] = useState<DNSResult | null>(null);
  const [saveSeq, setSaveSeq] = useState(0);

  const savedDomain = normalizeHostname(data?.wildcard_domain ?? "", true);
  const effectiveDomain = normalizeHostname(domainDraft ?? savedDomain, true);
  const isEditing = domainDraft !== null && effectiveDomain !== savedDomain;
  const effectiveProvider =
    providerDraft ?? (data?.dns_provider_id ? data.dns_provider_id : "manual");
  const isManualDns = effectiveProvider === "manual" || !effectiveProvider;
  const tlsMode = isManualDns ? "on_demand_http01" : "dns01";
  const tlsModeLabel = isManualDns
    ? "On-Demand HTTP-01 (per database hostname)"
    : "Wildcard DNS-01";

  const serverIpv4 = data?.server_ipv4 || liveResult?.expected_ipv4 || fallbackIpv4;
  const serverIpv6 = data?.server_ipv6 || liveResult?.expected_ipv6 || fallbackIpv6;
  const serverHostname = data?.server_hostname || liveResult?.target_hostname || fallbackHost;

  const activeCheck =
    liveResult && normalizeHostname(liveResult.hostname, true) === effectiveDomain
      ? liveResult
      : !isEditing && data?.check
        ? data.check
        : null;

  const verifiedState = activeCheck
    ? isDnsVerified(activeCheck.status)
    : !isEditing && Boolean(data?.verified);

  const tlsReady = isManualDns
    ? verifiedState && activeCheck?.caa_allowed !== false
    : activeCheck?.ssl_status === "active";

  const validDomain = isValidDomainInput(effectiveDomain, true);
  const fallbackRecords =
    !isEditing && data?.required_records && data.required_records.length > 0
      ? data.required_records
      : buildFallbackRecords(effectiveDomain, serverIpv4, serverIpv6, serverHostname, true);

  const onSave = async () => {
    const clean = normalizeHostname(effectiveDomain, true);
    if (!clean) {
      toast.error("Enter a base domain.");
      return;
    }
    try {
      const updated = await save.mutateAsync({
        org_id: activeOrg?.id,
        wildcard_domain: clean,
        dns_provider_id: isManualDns ? "" : effectiveProvider,
      });
      setDomainDraft(null);
      setProviderDraft(null);
      if (updated.check) {
        setLiveResult(updated.check);
      }
      setSaveSeq((s) => s + 1);
      const caddyErr = (updated as { caddy_error?: string }).caddy_error;
      if (caddyErr) {
        toast.error(`Saved, but Caddy reload failed: ${caddyErr}`);
      } else {
        toast.success("Default database domain saved.");
      }
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card className="w-full gap-0 py-0">
      <CardHeader className="flex flex-row items-center justify-between gap-3 border-b py-4">
        <div>
          <CardTitle className="text-sm font-semibold">Default database wildcard domain</CardTitle>
          <CardDescription className="mt-0.5 text-xs">
            Assigns permanent 6-character hostnames (&lt;6randc&gt;.db.example.com) when external access is enabled on databases. Completely separate from preview domains.
          </CardDescription>
        </div>
        <StateBadge
          state={verifiedState ? "verified" : "pending"}
          label={verifiedState ? "verified" : "unverified"}
        />
      </CardHeader>

      <CardContent className="flex flex-col gap-4 py-4">
        <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
          <div className="flex flex-col gap-1.5">
            <Label htmlFor="db-wildcard-domain" className="text-xs">Base domain</Label>
            <div className="flex h-9 w-full items-stretch overflow-hidden rounded-md border border-input bg-card transition-[border-color,box-shadow] duration-150 focus-within:border-ring focus-within:ring-2 focus-within:ring-ring/25">
              <span className="flex shrink-0 items-center border-r border-input bg-muted/60 px-2.5 font-mono text-xs font-medium text-muted-foreground select-none">
                *.
              </span>
              <Input
                id="db-wildcard-domain"
                type="text"
                inputMode="url"
                autoCapitalize="none"
                autoCorrect="off"
                autoComplete="off"
                spellCheck={false}
                placeholder="db.example.com"
                value={domainDraft !== null ? domainDraft : savedDomain}
                onChange={(e) => setDomainDraft(e.target.value)}
                onBlur={() => {
                  if (domainDraft !== null) {
                    setDomainDraft(normalizeHostname(domainDraft, true));
                  }
                }}
                onPaste={(e) => {
                  const pasted = e.clipboardData.getData("text");
                  if (pasted) {
                    e.preventDefault();
                    setDomainDraft(normalizeHostname(pasted, true));
                  }
                }}
                className="h-full rounded-none border-0 bg-transparent font-mono text-xs shadow-none focus-visible:ring-0"
              />
            </div>
            {effectiveDomain && (
              <div className="flex items-center justify-between gap-2 rounded-md border border-border/70 bg-muted/35 px-3 py-2 text-[11px]">
                <span className="text-muted-foreground">Database hostname format</span>
                <span className="font-mono font-medium text-foreground">
                  &lt;6char&gt;.{effectiveDomain}
                </span>
              </div>
            )}
          </div>

          <div className="flex flex-col gap-1.5">
            <div className="flex items-center justify-between gap-2">
              <Label className="text-xs">DNS provider</Label>
              {dnsProviders.length === 0 && (
                <Link
                  href={href("/settings/system")}
                  className="font-mono text-[10.5px] text-muted-foreground hover:text-foreground hover:underline"
                >
                  Configure DNS provider
                </Link>
              )}
            </div>
            <Select value={effectiveProvider} onValueChange={setProviderDraft}>
              <SelectTrigger size="sm" className="w-full text-xs">
                <SelectValue placeholder="Manual DNS (none)" />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  <SelectItem value="manual" className="text-xs">
                    <HugeiconsIcon icon={Globe02Icon} className="size-3.5 text-muted-foreground" strokeWidth={1.75} />
                    <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
                      <span className="font-medium text-foreground">Manual DNS</span>
                      <span className="font-mono text-[10.5px] text-muted-foreground">none</span>
                    </span>
                  </SelectItem>
                  {dnsProviders.map((p) => (
                    <SelectItem key={p.id} value={p.id} className="text-xs">
                      <span className="flex min-w-0 flex-1 items-center gap-2">
                        <ProviderMark provider={p.driver} size="xs" />
                        <span className="truncate font-medium text-foreground">{p.name}</span>
                        <span className="ml-auto font-mono text-[10.5px] text-muted-foreground">{p.driver}</span>
                      </span>
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
            <div className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border/70 bg-muted/35 px-3 py-2 text-[11px]">
              <span className="text-muted-foreground">TLS mode</span>
              <span className="flex items-center gap-2">
                <span className="font-medium text-foreground">{tlsModeLabel}</span>
                <StateBadge
                  state={tlsReady ? "active" : "pending"}
                  label={tlsReady ? (isManualDns ? "ready" : "active") : "pending"}
                />
              </span>
            </div>
          </div>
        </div>

        {validDomain ? (
          <DnsInlineCheck
            key={`${effectiveDomain}:${tlsMode}:${effectiveProvider}:${saveSeq}`}
            hostname={effectiveDomain}
            wildcard
            dnsProviderId={isManualDns ? "" : effectiveProvider}
            orgId={activeOrg?.id}
            initialResult={activeCheck}
            initialDnsStatus={verifiedState ? "verified" : "pending"}
            initialSslStatus={tlsReady ? "active" : activeCheck?.ssl_status}
            serverIpv4={serverIpv4}
            serverIpv6={serverIpv6}
            serverHostname={serverHostname}
            autoCheck
            debounceMs={isEditing ? 550 : 0}
            pollIntervalMs={isEditing || tlsReady ? 0 : 15_000}
            showRecords
            onResult={(res) => setLiveResult(res)}
          />
        ) : (
          <div className="flex flex-col gap-1.5">
            <span className="text-[11px] font-medium text-muted-foreground">
              Required wildcard DNS records
            </span>
            <DnsRecordsTable records={fallbackRecords} />
          </div>
        )}
      </CardContent>

      <CardFooter className="justify-between border-t py-3">
        <span className="text-[11px] text-muted-foreground">
          Databases never fall back to the Preview wildcard domain.
        </span>
        <Button
          size="sm"
          disabled={!effectiveDomain}
          loading={save.isPending}
          onClick={() => void onSave()}
        >
          Save database domain
        </Button>
      </CardFooter>
    </Card>
  );
}
