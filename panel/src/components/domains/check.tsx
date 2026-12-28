"use client";

import {
  CheckmarkCircle02Icon,
  Copy01Icon,
  RefreshIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useQueryClient } from "@tanstack/react-query";
import { useCallback, useEffect, useRef, useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useDNSCheck, useVerifyDomain } from "@/lib/api/workloads";
import { cn } from "@/lib/utils";

type DNSResult = components["schemas"]["DNSResult"];
type DNSRecordHint = components["schemas"]["DNSRecordHint"];
type DNSCheckItem = components["schemas"]["DNSCheckItem"];

const DEFAULT_POLL_MS = 15_000;

export function normalizeHostname(raw: string, wildcard = false): string {
  let clean = raw.trim().toLowerCase();
  clean = clean.replace(/^https?:\/\//, "");
  clean = clean.split("/")[0] ?? clean;
  clean = clean.split(":")[0] ?? clean;
  if (wildcard) {
    while (clean.startsWith("*.")) {
      clean = clean.slice(2);
    }
    clean = clean.replace(/^\.+/, "");
  }
  return clean.replace(/\.+$/, "");
}

export function isValidDomainInput(raw: string, wildcard = false): boolean {
  const host = normalizeHostname(raw, wildcard);
  if (!host || host.length > 253) return false;
  if (!host.includes(".")) return false;
  const parts = host.split(".");
  if (parts.some((p) => !p || p.length > 63)) return false;
  const tld = parts[parts.length - 1] ?? "";
  if (tld.length < 2 || !/^[a-z]+$/.test(tld)) return false;
  return parts.every((p, idx) =>
    idx === 0 && !wildcard && p === "*"
      ? true
      : /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(p),
  );
}

export function isDnsVerified(status?: string): boolean {
  const s = (status ?? "").toLowerCase();
  return s === "verified" || s === "cloudflare_proxied";
}

export function isTlsReady(sslStatus?: string): boolean {
  return (sslStatus ?? "").toLowerCase() === "active";
}

export function isDomainFullyReady(dnsStatus?: string, sslStatus?: string): boolean {
  return isDnsVerified(dnsStatus) && isTlsReady(sslStatus);
}

export function buildFallbackRecords(
  hostname: string,
  expectedIpv4?: string,
  expectedIpv6?: string,
  targetHostname?: string,
  wildcard = false,
): DNSRecordHint[] {
  const clean = normalizeHostname(hostname, wildcard);
  if (!clean) return [];
  const name = wildcard ? `*.${clean}` : clean;
  const rows: DNSRecordHint[] = [];
  if (expectedIpv4) {
    rows.push({ type: "A", name, value: expectedIpv4, purpose: "primary" });
  }
  if (expectedIpv6) {
    rows.push({ type: "AAAA", name, value: expectedIpv6, purpose: "ipv6" });
  }
  if (targetHostname) {
    const th = targetHostname.trim().toLowerCase().replace(/\.+$/, "");
    if (th && th !== name && th !== clean) {
      rows.push({ type: "CNAME", name, value: th, purpose: "alias" });
    }
  }
  return rows;
}

export function buildFallbackChecks(
  res: DNSResult,
  wildcard = false,
): DNSCheckItem[] {
  if (res.checks && res.checks.length > 0) return res.checks;
  const checks: DNSCheckItem[] = [];
  const actual = res.actual_ips ?? [];
  const expected = [res.expected_ipv4, res.expected_ipv6].filter(Boolean) as string[];

  let dnsStatus = "pending";
  let dnsDetail = "No DNS records returned.";
  if (res.status === "verified") {
    dnsStatus = "pass";
    dnsDetail = actual.length > 0 ? `Resolved to ${actual.join(", ")}` : "Resolved to server.";
  } else if (res.status === "cloudflare_proxied") {
    dnsStatus = "warn";
    dnsDetail = `Proxied via CDN (${actual.join(", ")}).`;
  } else if (res.status === "caa_blocked") {
    dnsStatus = "pass";
    dnsDetail = actual.length > 0 ? `Resolved to ${actual.join(", ")}` : "Record resolves.";
  } else if (res.status === "mismatch") {
    dnsStatus = "fail";
    dnsDetail =
      expected.length > 0
        ? `Found ${actual.join(", ") || "none"}; expected ${expected.join(" / ")}.`
        : `Resolved to non-public address: ${actual.join(", ") || "none"}.`;
  } else if (res.status === "nxdomain") {
    dnsStatus = "fail";
    dnsDetail = res.error || "No A, AAAA, or CNAME record found.";
  }
  if (res.cname) {
    dnsDetail = `${dnsDetail} CNAME: ${res.cname}.`;
  }
  checks.push({ id: "dns", label: "DNS resolution", status: dnsStatus, detail: dnsDetail });

  if (wildcard || res.is_wildcard) {
    const wcOk = res.status === "verified" || res.status === "caa_blocked";
    const wcWarn = res.status === "cloudflare_proxied";
    checks.push({
      id: "wildcard",
      label: "Wildcard record",
      status: wcOk ? "pass" : wcWarn ? "warn" : "fail",
      detail: wcOk
        ? `${res.wildcard_probe_host || res.hostname} matched server target.`
        : wcWarn
          ? `${res.wildcard_probe_host || res.hostname} resolved through CDN proxy.`
          : res.wildcard_probe_host
            ? `Probe ${res.wildcard_probe_host} failed: ${dnsDetail}`
            : "Wildcard probe did not resolve to this server.",
    });
  }

  const caaBlocked = res.caa_allowed === false || res.status === "caa_blocked";
  const caaList = res.caa_records ?? [];
  checks.push({
    id: "caa",
    label: "CAA issuance",
    status: caaBlocked ? "fail" : "pass",
    detail: caaBlocked
      ? `CAA blocks letsencrypt.org: ${caaList.join("; ") || "restricted"}`
      : caaList.length > 0
        ? `Permits letsencrypt.org (${caaList.join("; ")}).`
        : "No blocking CAA records.",
  });

  let tlsStatus = "pending";
  let tlsDetail = "Awaiting DNS verification.";
  if (res.ssl_status === "active") {
    tlsStatus = "pass";
    const parts = [
      res.ssl_issuer,
      res.ssl_expiry ? `expires ${res.ssl_expiry.slice(0, 10)}` : "",
    ].filter(Boolean);
    tlsDetail = parts.length > 0 ? `Active (${parts.join(", ")}).` : "Certificate active.";
  } else if (res.ssl_status === "error") {
    tlsStatus = "fail";
    const errText = (res as DNSResult & { tls_error?: string }).tls_error;
    tlsDetail = errText || "Certificate error or expired.";
  } else if (isDnsVerified(res.status)) {
    tlsDetail = "Awaiting certificate issuance.";
  } else if (caaBlocked) {
    tlsStatus = "fail";
    tlsDetail = "Blocked by CAA policy.";
  }
  checks.push({ id: "tls", label: "TLS certificate", status: tlsStatus, detail: tlsDetail });
  return checks;
}

function checkDotClass(status: string): string {
  switch (status) {
    case "pass":
      return "bg-status-connected";
    case "warn":
      return "bg-status-unconfigured";
    case "fail":
      return "bg-status-unreachable";
    default:
      return "bg-muted-foreground/45";
  }
}

export function DnsRecordsTable({
  records,
  className,
}: {
  records: DNSRecordHint[];
  className?: string;
}) {
  const [copiedKey, setCopiedKey] = useState<string | null>(null);

  const onCopy = (key: string, value: string) => {
    void navigator.clipboard.writeText(value);
    setCopiedKey(key);
    toast.success("Copied.");
    window.setTimeout(() => {
      setCopiedKey((prev) => (prev === key ? null : prev));
    }, 1500);
  };

  if (records.length === 0) {
    return (
      <div
        className={cn(
          "rounded-md border border-dashed px-3 py-2 text-[11px] text-muted-foreground",
          className,
        )}
      >
        Target IP not detected yet. Run a check to fetch server DNS records.
      </div>
    );
  }

  const hasAddr = records.some((r) => r.type === "A" || r.type === "AAAA");
  const hasCname = records.some((r) => r.type === "CNAME");

  return (
    <div className={cn("overflow-hidden rounded-md border bg-background", className)}>
      <div className="grid grid-cols-[64px_minmax(0,1fr)_minmax(0,1.2fr)_32px] items-center gap-2 border-b bg-muted/40 px-2.5 py-1.5 text-[10.5px] font-medium uppercase tracking-wider text-muted-foreground">
        <span>Type</span>
        <span>Host</span>
        <span>Target</span>
        <span className="sr-only">Copy</span>
      </div>
      <div className="divide-y">
        {records.map((rec, idx) => {
          const rowKey = `${rec.type}-${rec.name}-${rec.value}-${idx}`;
          const isCopied = copiedKey === rowKey;
          return (
            <div
              key={rowKey}
              className="grid grid-cols-[64px_minmax(0,1fr)_minmax(0,1.2fr)_32px] items-center gap-2 px-2.5 py-1.5 text-[11.5px]"
            >
              <span className="inline-flex w-fit items-center gap-1 rounded border bg-muted/50 px-1.5 py-0.5 font-mono text-[10px] font-semibold text-foreground">
                {rec.type}
              </span>
              <span className="min-w-0 truncate font-mono text-foreground" title={rec.name}>
                {rec.name}
              </span>
              <span className="min-w-0 truncate font-mono text-muted-foreground" title={rec.value}>
                {rec.value}
              </span>
              <Button
                type="button"
                variant="ghost"
                size="icon-xs"
                aria-label={`Copy ${rec.type} target`}
                onClick={() => onCopy(rowKey, rec.value)}
              >
                <HugeiconsIcon
                  icon={isCopied ? CheckmarkCircle02Icon : Copy01Icon}
                  className={cn("size-3.5", isCopied ? "text-status-connected" : "text-muted-foreground")}
                  strokeWidth={1.75}
                />
              </Button>
            </div>
          );
        })}
      </div>
      {hasAddr && hasCname && (
        <div className="border-t bg-muted/25 px-2.5 py-1.5 text-[10.5px] text-muted-foreground">
          Add <span className="font-mono text-foreground">A / AAAA</span> <strong>or</strong>{" "}
          <span className="font-mono text-foreground">CNAME</span> — never both on the same host.
        </div>
      )}
    </div>
  );
}

export interface DnsInlineCheckProps {
  hostname: string;
  domainId?: string;
  wildcard?: boolean;
  dnsProviderId?: string;
  orgId?: string;
  initialResult?: DNSResult | null;
  initialDnsStatus?: string;
  initialSslStatus?: string;
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
  autoCheck?: boolean;
  debounceMs?: number;
  pollIntervalMs?: number;
  compact?: boolean;
  showRecords?: boolean;
  onResult?: (res: DNSResult) => void;
  className?: string;
}

export function DnsInlineCheck({
  hostname,
  domainId,
  wildcard = false,
  dnsProviderId,
  orgId,
  initialResult = null,
  initialDnsStatus,
  initialSslStatus,
  serverIpv4,
  serverIpv6,
  serverHostname,
  autoCheck = true,
  debounceMs = 0,
  pollIntervalMs = DEFAULT_POLL_MS,
  compact = false,
  showRecords = true,
  onResult,
  className,
}: DnsInlineCheckProps) {
  const qc = useQueryClient();
  const verifyDomain = useVerifyDomain();
  const dnsCheck = useDNSCheck();
  const verifyRef = useRef(verifyDomain.mutateAsync);
  const checkRef = useRef(dnsCheck.mutateAsync);
  const onResultRef = useRef(onResult);

  useEffect(() => {
    verifyRef.current = verifyDomain.mutateAsync;
    checkRef.current = dnsCheck.mutateAsync;
    onResultRef.current = onResult;
  });

  const cleanHost = normalizeHostname(hostname, wildcard);
  const probeInput = wildcard && cleanHost ? `*.${cleanHost}` : cleanHost;
  const valid = isValidDomainInput(hostname, wildcard);

  const [state, setState] = useState<{
    host: string;
    result: DNSResult | null;
    error: string | null;
    checking: boolean;
  }>({
    host: probeInput,
    result: initialResult,
    error: null,
    checking: false,
  });

  const result = state.host === probeInput ? state.result : initialResult;
  const errorText = state.host === probeInput ? state.error : null;
  const checking = state.host === probeInput && state.checking;

  const dnsStatus = result?.status ?? initialDnsStatus ?? "pending";
  const sslStatus = result?.ssl_status ?? initialSslStatus ?? "pending";
  const fullyReady = isDomainFullyReady(dnsStatus, sslStatus);

  const runCheck = useCallback(async () => {
    if (!valid || !probeInput) return;
    setState((prev) => ({
      host: probeInput,
      result: prev.host === probeInput ? prev.result : null,
      error: null,
      checking: true,
    }));
    try {
      const res = domainId
        ? await verifyRef.current(domainId)
        : await checkRef.current({
            hostname: probeInput,
            dns_provider_id: dnsProviderId,
            org_id: orgId,
          });
      setState({ host: probeInput, result: res, error: null, checking: false });
      onResultRef.current?.(res);
    } catch (err) {
      const status = (err as { status?: number })?.status;
      if (domainId && status === 404) {
        // Preview domain may have rotated after a build; refresh all domain caches immediately.
        void qc.invalidateQueries({ queryKey: ["domains"] });
        void qc.invalidateQueries({ queryKey: ["domains-meta"] });
        void qc.invalidateQueries({ queryKey: ["service"] });
        setState({ host: probeInput, result: null, error: null, checking: false });
        return;
      }
      setState((prev) => ({
        host: probeInput,
        result: prev.host === probeInput ? prev.result : null,
        error: errorMessage(err, "DNS check failed."),
        checking: false,
      }));
    }
  }, [domainId, dnsProviderId, orgId, probeInput, qc, valid]);

  const initialAutoRef = useRef<string>("");

  // Trigger initial check when unverified/pending, or debounced live check when editing.
  useEffect(() => {
    if (!autoCheck || !valid || !probeInput) return;
    const key = `${domainId ?? "adhoc"}:${probeInput}`;
    const needsInitial = !isDomainFullyReady(initialDnsStatus, initialSslStatus) || debounceMs > 0;
    if (!needsInitial && !result) return;
    if (!needsInitial) return;
    if (debounceMs === 0 && initialAutoRef.current === key) return;

    const timer = window.setTimeout(() => {
      initialAutoRef.current = key;
      void runCheck();
    }, debounceMs);

    return () => window.clearTimeout(timer);
    // Intentionally scoped to identity changes + debounce setting.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [autoCheck, valid, probeInput, domainId, debounceMs]);

  // Poll cleanly while unverified or awaiting TLS (paused when tab is hidden).
  useEffect(() => {
    if (!autoCheck || !valid || !probeInput || pollIntervalMs <= 0 || fullyReady) return;
    let timer: number | undefined;

    const schedule = () => {
      if (timer) window.clearInterval(timer);
      if (document.visibilityState === "hidden") return;
      timer = window.setInterval(() => {
        if (document.visibilityState === "visible") {
          void runCheck();
        }
      }, pollIntervalMs);
    };

    const onVisibility = () => {
      if (document.visibilityState === "visible") {
        void runCheck();
        schedule();
      } else if (timer) {
        window.clearInterval(timer);
        timer = undefined;
      }
    };

    schedule();
    document.addEventListener("visibilitychange", onVisibility);
    return () => {
      if (timer) window.clearInterval(timer);
      document.removeEventListener("visibilitychange", onVisibility);
    };
  }, [autoCheck, valid, probeInput, pollIntervalMs, fullyReady, runCheck]);

  if (!probeInput || !valid) {
    return null;
  }

  const expectedIpv4 = result?.expected_ipv4 || serverIpv4;
  const expectedIpv6 = result?.expected_ipv6 || serverIpv6;
  const targetHostname = result?.target_hostname || serverHostname;
  const records =
    result?.required_records && result.required_records.length > 0
      ? result.required_records
      : buildFallbackRecords(cleanHost, expectedIpv4, expectedIpv6, targetHostname, wildcard);
  const checks = result ? buildFallbackChecks(result, wildcard) : [];
  const shouldShowRecords = showRecords && (!isDnsVerified(dnsStatus) || !compact);
  const checkedAtLabel = result?.checked_at
    ? new Date(result.checked_at).toLocaleTimeString([], {
        hour: "2-digit",
        minute: "2-digit",
        second: "2-digit",
      })
    : null;

  return (
    <div
      className={cn(
        "flex flex-col gap-2.5 rounded-lg border bg-muted/25 p-3",
        compact && "gap-2 p-2.5",
        className,
      )}
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
          <div className="flex items-center gap-1.5">
            <span className="text-[11px] text-muted-foreground">DNS</span>
            <StateBadge
              state={checking && !result ? "pending" : dnsStatus}
              label={checking && !result ? "checking" : dnsStatus.replace(/_/g, " ")}
            />
          </div>
          <div className="flex items-center gap-1.5">
            <span className="text-[11px] text-muted-foreground">TLS</span>
            <StateBadge state={sslStatus} />
          </div>
          {checkedAtLabel && (
            <span className="font-mono text-[10.5px] text-muted-foreground tabular-nums">
              {checkedAtLabel}
            </span>
          )}
          {!fullyReady && pollIntervalMs > 0 && autoCheck && (
            <span className="text-[10.5px] text-muted-foreground">
              Auto-recheck {Math.round(pollIntervalMs / 1000)}s
            </span>
          )}
        </div>

        <Button
          type="button"
          variant="outline"
          size="sm"
          className="h-7 px-2.5 text-[11px]"
          loading={checking}
          onClick={() => void runCheck()}
        >
          <HugeiconsIcon
            icon={RefreshIcon}
            data-icon="inline-start"
            className="size-3"
            strokeWidth={1.75}
          />
          Re-check now
        </Button>
      </div>

      {errorText && (
        <div className="rounded-md border border-status-unreachable/30 bg-status-unreachable/8 px-2.5 py-1.5 text-[11px] text-status-unreachable break-words [overflow-wrap:anywhere]">
          {errorText}
        </div>
      )}

      {checks.length > 0 && (
        <div className={cn("grid gap-1.5", compact ? "grid-cols-1 sm:grid-cols-2" : "grid-cols-1")}>
          {checks.map((chk) => (
            <div
              key={chk.id}
              className="flex items-start gap-2 rounded-md border border-border/70 bg-background/80 px-2.5 py-1.5 text-[11px]"
            >
              <span
                className={cn("mt-1 size-1.5 shrink-0 rounded-full", checkDotClass(chk.status))}
                aria-hidden="true"
              />
              <div className="min-w-0 flex-1">
                <span className="font-medium text-foreground">{chk.label}</span>
                <span className="ml-1.5 break-words [overflow-wrap:anywhere] text-muted-foreground">{chk.detail}</span>
              </div>
            </div>
          ))}
        </div>
      )}

      {shouldShowRecords && (
        <div className="flex flex-col gap-1">
          <span className="text-[10.5px] font-medium text-muted-foreground">
            Required DNS records
          </span>
          <DnsRecordsTable records={records} />
        </div>
      )}
    </div>
  );
}
