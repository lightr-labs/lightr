"use client";

import { File01Icon } from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";

import { FadeIn } from "@/components/motion/motion";
import { StateBadge } from "@/components/shared/badge";
import { useOrgContext } from "@/components/shell/context";
import { Input } from "@/components/ui/input";
import { Segment } from "@/components/ui/segment";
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
import { useAudits } from "@/lib/api/defense";
import { useOrgAudits } from "@/lib/api/orgs";

export function AuditView() {
  const { activeOrg } = useOrgContext();
  const [scope, setScope] = useState<"org" | "system">(activeOrg ? "org" : "system");
  const [method, setMethod] = useState("all");
  const [resource, setResource] = useState("");
  const [targetId, setTargetId] = useState("");

  const orgQuery = useOrgAudits(scope === "org" ? activeOrg?.id : undefined, {
    method: method === "all" ? undefined : method,
    resource: resource.trim() || undefined,
  });
  const sysQuery = useAudits({
    method: method === "all" ? undefined : method,
    resource: resource.trim() || undefined,
    target_id: targetId.trim() || undefined,
  });

  const activeQuery = scope === "org" && activeOrg ? orgQuery : sysQuery;
  const audits = activeQuery.data ?? [];
  const isLoading = activeQuery.isLoading;

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <div className="flex items-center gap-3">
          <h1 className="text-lg font-semibold tracking-tight text-foreground">Audit</h1>
          {activeOrg && (
            <Segment
              ariaLabel="Audit scope"
              value={scope}
              onValueChange={setScope}
              options={[
                { value: "org", label: activeOrg.slug },
                { value: "system", label: "system" },
              ]}
            />
          )}
        </div>
        <span className="font-mono text-[11px] tabular-nums text-muted-foreground">
          {audits.length} records
        </span>
      </div>

      <div className="flex flex-wrap items-center gap-2">
        <Select value={method} onValueChange={setMethod}>
          <SelectTrigger size="sm" className="w-[120px] font-mono text-xs">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectGroup>
              <SelectItem value="all" className="font-mono text-xs">ALL</SelectItem>
              <SelectItem value="POST" className="font-mono text-xs">POST</SelectItem>
              <SelectItem value="PUT" className="font-mono text-xs">PUT</SelectItem>
              <SelectItem value="PATCH" className="font-mono text-xs">PATCH</SelectItem>
              <SelectItem value="DELETE" className="font-mono text-xs">DELETE</SelectItem>
              <SelectItem value="GET" className="font-mono text-xs">GET</SelectItem>
            </SelectGroup>
          </SelectContent>
        </Select>
        <Input
          placeholder="Resource (e.g. services)"
          value={resource}
          onChange={(e) => setResource(e.target.value)}
          className="h-8 w-[190px] font-mono text-xs"
        />
        {scope === "system" && (
          <Input
            placeholder="Target ID"
            value={targetId}
            onChange={(e) => setTargetId(e.target.value)}
            className="h-8 w-[180px] font-mono text-xs"
          />
        )}
      </div>

      <div className="rounded-lg border bg-card shadow-card">
        {isLoading ? (
          <div className="flex flex-col gap-2 p-3">
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
            <Skeleton className="h-8 w-full" />
          </div>
        ) : audits.length === 0 ? (
          <div className="flex flex-col items-center gap-2 py-12 text-xs text-muted-foreground">
            <HugeiconsIcon icon={File01Icon} className="size-4" strokeWidth={1.5} />
            No audit events
          </div>
        ) : (
          <Table>
            <TableHeader>
              <TableRow>
                <TableHead className="h-8 text-xs">Time</TableHead>
                <TableHead className="h-8 text-xs">Method</TableHead>
                <TableHead className="h-8 text-xs">Path</TableHead>
                <TableHead className="h-8 text-xs">Status</TableHead>
                <TableHead className="h-8 text-xs">IP</TableHead>
              </TableRow>
            </TableHeader>
            <TableBody>
              {audits.map((row) => (
                <TableRow key={row.id}>
                  <TableCell className="py-2 font-mono text-[11px] tabular-nums text-muted-foreground">
                    {row.created_at.slice(0, 19).replace("T", " ")}
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs font-medium">
                    {row.method}
                  </TableCell>
                  <TableCell className="max-w-[320px] truncate py-2 font-mono text-xs text-muted-foreground">
                    {row.path}
                  </TableCell>
                  <TableCell className="py-2">
                    <StateBadge
                      state={row.status >= 400 ? "error" : "ok"}
                      label={String(row.status)}
                    />
                  </TableCell>
                  <TableCell className="py-2 font-mono text-xs text-muted-foreground">
                    {row.ip || "—"}
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        )}
      </div>
    </FadeIn>
  );
}
