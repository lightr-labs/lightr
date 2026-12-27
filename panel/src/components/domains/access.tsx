"use client";

import { Add01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { RulesPanel } from "@/components/domains/rules";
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
import type { components } from "@/lib/api/schema";
import { useCreateRule } from "@/lib/api/workloads";

type Domain = components["schemas"]["DomainDTO"];

type PresetKind = "basic_auth" | "ip_filter" | "redirect" | "header";

export function HttpAccessPanel({
  domains,
  serverIpv4,
  serverIpv6,
  serverHostname,
}: {
  domains: Domain[];
  serverIpv4?: string;
  serverIpv6?: string;
  serverHostname?: string;
}) {
  const create = useCreateRule();
  const [preset, setPreset] = useState<PresetKind>("basic_auth");
  const [targetDomainId, setTargetDomainId] = useState(domains[0]?.id ?? "");
  const [ruleName, setRuleName] = useState("");
  const [baUser, setBaUser] = useState("");
  const [baPass, setBaPass] = useState("");
  const [ipMode, setIpMode] = useState<"allow" | "deny">("allow");
  const [ipRanges, setIpRanges] = useState("");
  const [redirTo, setRedirTo] = useState("");
  const [redirCode, setRedirCode] = useState("301");
  const [hdrName, setHdrName] = useState("");
  const [hdrVal, setHdrVal] = useState("");

  const effectiveDomainId = targetDomainId || domains[0]?.id || "";

  const applyPreset = async () => {
    if (!effectiveDomainId) {
      toast.error("Attach a domain first.");
      return;
    }
    let configObj: Record<string, unknown> = {};
    let defaultName = "";
    if (preset === "basic_auth") {
      if (!baUser.trim() || !baPass) {
        toast.error("Username and password are required.");
        return;
      }
      configObj = { accounts: [{ username: baUser.trim(), password: baPass }] };
      defaultName = `Basic auth (${baUser.trim()})`;
    } else if (preset === "ip_filter") {
      const ranges = ipRanges
        .split(",")
        .map((s) => s.trim())
        .filter(Boolean);
      if (ranges.length === 0) {
        toast.error("Enter one or more comma-separated IP/CIDR ranges.");
        return;
      }
      configObj = { mode: ipMode, ranges };
      defaultName = `IP ${ipMode}`;
    } else if (preset === "redirect") {
      if (!redirTo.trim()) {
        toast.error("Target URL is required.");
        return;
      }
      configObj = { location: redirTo.trim(), status_code: Number.parseInt(redirCode, 10) || 301 };
      defaultName = `Redirect ${redirCode}`;
    } else {
      if (!hdrName.trim()) {
        toast.error("Header name is required.");
        return;
      }
      configObj = { response_set: { [hdrName.trim()]: hdrVal } };
      defaultName = `Header ${hdrName.trim()}`;
    }

    try {
      await create.mutateAsync({
        domain_id: effectiveDomainId,
        name: ruleName.trim() || defaultName,
        kind: preset,
        config: JSON.stringify(configObj),
        encrypted: preset === "basic_auth",
        priority: 100,
        enabled: true,
      });
      setRuleName("");
      setBaPass("");
      setIpRanges("");
      setRedirTo("");
      setHdrName("");
      setHdrVal("");
      toast.success("HTTP access rule added and synced to Caddy.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <div className="flex flex-col gap-4">
      <Card className="gap-0 py-0">
        <CardHeader className="border-b py-3.5">
          <CardTitle className="text-sm font-semibold">Quick HTTP access rule</CardTitle>
          <CardDescription className="text-xs">
            Enforced directly at the Caddy reverse proxy edge.
          </CardDescription>
        </CardHeader>
        <CardContent className="flex flex-col gap-3 py-4">
          <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Rule type</Label>
              <Select value={preset} onValueChange={(v) => setPreset(v as PresetKind)}>
                <SelectTrigger size="sm" className="w-full text-xs">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    <SelectItem value="basic_auth" className="text-xs">Basic Auth</SelectItem>
                    <SelectItem value="ip_filter" className="text-xs">IP allow / deny</SelectItem>
                    <SelectItem value="redirect" className="text-xs">URL redirect</SelectItem>
                    <SelectItem value="header" className="text-xs">Response header</SelectItem>
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Domain</Label>
              <Select value={effectiveDomainId} onValueChange={setTargetDomainId}>
                <SelectTrigger size="sm" className="w-full font-mono text-xs">
                  <SelectValue placeholder="Attach domain first" />
                </SelectTrigger>
                <SelectContent>
                  <SelectGroup>
                    {domains.map((d) => (
                      <SelectItem key={d.id} value={d.id} className="font-mono text-xs">
                        {d.hostname}
                      </SelectItem>
                    ))}
                  </SelectGroup>
                </SelectContent>
              </Select>
            </div>
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">Label (optional)</Label>
              <Input
                value={ruleName}
                onChange={(e) => setRuleName(e.target.value)}
                placeholder="Rule label"
                className="h-8 text-xs"
              />
            </div>
          </div>

          {preset === "basic_auth" && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Username</Label>
                <Input value={baUser} onChange={(e) => setBaUser(e.target.value)} className="h-8 text-xs" />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Password</Label>
                <Input type="password" value={baPass} onChange={(e) => setBaPass(e.target.value)} className="h-8 text-xs" />
              </div>
            </div>
          )}

          {preset === "ip_filter" && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[140px_minmax(0,1fr)]">
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Mode</Label>
                <Select value={ipMode} onValueChange={(v) => setIpMode(v as "allow" | "deny")}>
                  <SelectTrigger size="sm" className="w-full text-xs">
                    <SelectValue />
                  </SelectTrigger>
                  <SelectContent>
                    <SelectGroup>
                      <SelectItem value="allow" className="text-xs">Allow only</SelectItem>
                      <SelectItem value="deny" className="text-xs">Deny</SelectItem>
                    </SelectGroup>
                  </SelectContent>
                </Select>
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">CIDR / IP ranges (comma-separated)</Label>
                <Input
                  value={ipRanges}
                  onChange={(e) => setIpRanges(e.target.value)}
                  placeholder="203.0.113.0/24, 198.51.100.5/32"
                  className="h-8 font-mono text-xs"
                />
              </div>
            </div>
          )}

          {preset === "redirect" && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-[minmax(0,1fr)_120px]">
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Destination URL</Label>
                <Input
                  value={redirTo}
                  onChange={(e) => setRedirTo(e.target.value)}
                  placeholder="https://example.com"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Status code</Label>
                <Input
                  value={redirCode}
                  onChange={(e) => setRedirCode(e.target.value)}
                  className="h-8 font-mono text-xs"
                />
              </div>
            </div>
          )}

          {preset === "header" && (
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Header name</Label>
                <Input
                  value={hdrName}
                  onChange={(e) => setHdrName(e.target.value)}
                  placeholder="X-Frame-Options"
                  className="h-8 font-mono text-xs"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Value</Label>
                <Input
                  value={hdrVal}
                  onChange={(e) => setHdrVal(e.target.value)}
                  placeholder="DENY"
                  className="h-8 font-mono text-xs"
                />
              </div>
            </div>
          )}
        </CardContent>
        <CardFooter className="justify-end border-t py-3">
          <Button
            size="sm"
            disabled={!effectiveDomainId}
            loading={create.isPending}
            onClick={() => void applyPreset()}
          >
            <HugeiconsIcon icon={Add01Icon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Add rule
          </Button>
        </CardFooter>
      </Card>

      <RulesPanel
        domains={domains}
        serverIpv4={serverIpv4}
        serverIpv6={serverIpv6}
        serverHostname={serverHostname}
      />
    </div>
  );
}
