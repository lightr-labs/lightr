"use client";

import { LockPasswordIcon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/components/ui/dialog";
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
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import type { components } from "@/lib/api/schema";
import { useUpdateDomainTLS } from "@/lib/api/workloads";
import { TLS_MODES, type TLSMode } from "@/lib/learning";

type Domain = components["schemas"]["DomainDTO"];

export function TlsDialog({
  domain,
  onClose,
}: {
  domain: Domain | null;
  onClose: () => void;
}) {
  if (!domain) return null;
  return <TlsDialogBody key={domain.id} domain={domain} onClose={onClose} />;
}

function TlsDialogBody({
  domain,
  onClose,
}: {
  domain: Domain;
  onClose: () => void;
}) {
  const update = useUpdateDomainTLS();
  const initialMode: TLSMode = TLS_MODES.includes(domain.tls_mode as TLSMode)
    ? (domain.tls_mode as TLSMode)
    : "auto";
  const [mode, setMode] = useState<TLSMode>(initialMode);
  const [certPem, setCertPem] = useState("");
  const [keyPem, setKeyPem] = useState("");
  const [providerId, setProviderId] = useState("");

  const canSave =
    mode === "custom"
      ? Boolean(certPem.trim() && keyPem.trim())
      : mode === "dns01"
        ? Boolean(providerId.trim())
        : true;

  const onSave = async () => {
    if (!canSave) return;
    try {
      await update.mutateAsync({
        id: domain.id,
        tls_mode: mode,
        cert_pem: mode === "custom" ? certPem : undefined,
        key_pem: mode === "custom" ? keyPem : undefined,
        dns_provider_id: mode === "dns01" ? providerId.trim() : undefined,
      });
      toast.success("TLS updated.");
      setCertPem("");
      setKeyPem("");
      setProviderId("");
      onClose();
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Dialog open={Boolean(domain)} onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="sm:max-w-md">
        <DialogHeader>
          <DialogTitle className="flex min-w-0 items-center gap-2 pr-6 text-sm font-semibold">
            <HugeiconsIcon icon={LockPasswordIcon} className="size-4 shrink-0" strokeWidth={1.75} />
            <span className="truncate font-mono">{domain.hostname}</span>
          </DialogTitle>
        </DialogHeader>

        <div className="flex flex-col gap-3.5">
          <div className="flex flex-col gap-1.5">
            <Label className="text-xs">TLS mode</Label>
            <Select value={mode} onValueChange={(v) => setMode(v as TLSMode)}>
              <SelectTrigger className="w-full font-mono text-xs">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {TLS_MODES.map((m) => (
                    <SelectItem key={m} value={m} className="font-mono text-xs">
                      {m}
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          </div>

          {mode === "custom" && (
            <>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Certificate PEM</Label>
                <Textarea
                  placeholder="-----BEGIN CERTIFICATE-----"
                  value={certPem}
                  onChange={(e) => setCertPem(e.target.value)}
                  className="min-h-24 font-mono text-[11px]"
                />
              </div>
              <div className="flex flex-col gap-1.5">
                <Label className="text-xs">Private key PEM</Label>
                <Textarea
                  placeholder="-----BEGIN PRIVATE KEY-----"
                  value={keyPem}
                  onChange={(e) => setKeyPem(e.target.value)}
                  className="min-h-24 font-mono text-[11px]"
                />
              </div>
            </>
          )}

          {mode === "dns01" && (
            <div className="flex flex-col gap-1.5">
              <Label className="text-xs">DNS provider ID</Label>
              <Input
                value={providerId}
                onChange={(e) => setProviderId(e.target.value)}
                className="font-mono text-xs"
              />
            </div>
          )}
        </div>

        <DialogFooter>
          <Button variant="outline" size="sm" onClick={onClose}>
            Cancel
          </Button>
          <Button size="sm" disabled={!canSave} loading={update.isPending} onClick={() => void onSave()}>
            Save
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
