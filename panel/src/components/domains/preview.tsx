"use client";

import { Loading03Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Input } from "@/components/ui/input";
import { Label } from "@/components/ui/label";
import { errorMessage } from "@/lib/api/errors";
import { usePreviewDomain, useSetPreviewDomain } from "@/lib/api/workloads";

export function PreviewPanel() {
  const { data } = usePreviewDomain();
  const save = useSetPreviewDomain();

  const [domain, setDomain] = useState("");
  const [providerId, setProviderId] = useState("");

  const onSave = async () => {
    const val = (domain || data?.wildcard_domain || "").trim();
    if (!val) return;
    try {
      await save.mutateAsync({
        wildcard_domain: val,
        dns_provider_id: providerId.trim() || undefined,
      });
      toast.success("Preview domain saved.");
    } catch (err) {
      toast.error(errorMessage(err));
    }
  };

  return (
    <Card className="max-w-lg">
      <CardHeader className="flex flex-row items-center justify-between gap-3 pb-3">
        <CardTitle className="text-sm font-medium">Wildcard preview domain</CardTitle>
        <StateBadge
          state={data?.verified ? "verified" : "pending"}
          label={data?.verified ? "verified" : "unverified"}
        />
      </CardHeader>
      <CardContent className="flex flex-col gap-3">
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="wildcard-domain" className="text-xs">Base domain</Label>
          <Input
            id="wildcard-domain"
            placeholder={data?.wildcard_domain || "preview.example.com"}
            value={domain}
            onChange={(e) => setDomain(e.target.value)}
            className="font-mono text-xs"
          />
        </div>
        <div className="flex flex-col gap-1.5">
          <Label htmlFor="dns-provider" className="text-xs">DNS provider ID</Label>
          <Input
            id="dns-provider"
            placeholder={data?.dns_provider_id || "optional"}
            value={providerId}
            onChange={(e) => setProviderId(e.target.value)}
            className="font-mono text-xs"
          />
        </div>
        <div className="flex justify-end pt-1">
          <Button size="sm" disabled={save.isPending} onClick={() => void onSave()}>
            {save.isPending && (
              <HugeiconsIcon icon={Loading03Icon} data-icon="inline-start" className="size-3.5 animate-spin" strokeWidth={1.75} />
            )}
            Save
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}
