"use client";

import {
  Copy01Icon,
  PlayIcon,
} from "@hugeicons/core-free-icons";
import { HugeiconsIcon } from "@hugeicons/react";
import { useState } from "react";
import { toast } from "sonner";

import { Button } from "@/components/ui/button";
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from "@/components/ui/table";
import { Textarea } from "@/components/ui/textarea";
import { errorMessage } from "@/lib/api/errors";
import { useRunServiceQuery, type QueryResultDTO } from "@/lib/api/platform";

const SAMPLE_QUERIES: Record<string, string[]> = {
  postgres: [
    "SELECT version();",
    "SELECT tablename FROM pg_tables WHERE schemaname = 'public' LIMIT 50;",
    "SELECT current_database(), current_user, now();",
  ],
  pgvector: [
    "SELECT version();",
    "SELECT extname, extversion FROM pg_extension;",
    "SELECT tablename FROM pg_tables WHERE schemaname = 'public' LIMIT 50;",
  ],
  mysql: ["SELECT VERSION();", "SHOW TABLES;", "SHOW DATABASES;"],
  mariadb: ["SELECT VERSION();", "SHOW TABLES;", "SHOW DATABASES;"],
  clickhouse: ["SELECT version();", "SHOW TABLES;", "SHOW DATABASES;"],
  redis: ["PING", "INFO server", "DBSIZE"],
  valkey: ["PING", "INFO server", "DBSIZE"],
  mongo: ["db.runCommand({ ping: 1 })", "db.getCollectionNames()", "db.version()"],
};

function toCSV(columns: string[], rows: string[][]): string {
  const esc = (v: string) =>
    /[",\n]/.test(v) ? `"${v.replace(/"/g, '""')}"` : v;
  return [
    columns.map(esc).join(","),
    ...rows.map((r) => r.map(esc).join(",")),
  ].join("\n");
}

export function QueryWorkbench({
  serviceId,
  engine,
}: {
  serviceId: string;
  engine: string;
}) {
  const key = engine.toLowerCase();
  const samples = SAMPLE_QUERIES[key] ?? SAMPLE_QUERIES.postgres ?? ["SELECT 1;"];
  const [query, setQuery] = useState(samples[0] ?? "SELECT 1;");
  const [result, setResult] = useState<QueryResultDTO | null>(null);
  const [execError, setExecError] = useState<string | null>(null);
  const run = useRunServiceQuery(serviceId);

  const execute = async () => {
    const trimmed = query.trim();
    if (!trimmed) return;
    setExecError(null);
    try {
      const res = await run.mutateAsync({ query: trimmed, limit: 200 });
      setResult(res);
      if (res.error) setExecError(res.error);
    } catch (err) {
      setResult(null);
      setExecError(errorMessage(err));
    }
  };

  const copyCSV = () => {
    if (!result || result.columns.length === 0) return;
    void navigator.clipboard.writeText(toCSV(result.columns, result.rows));
    toast.success("Copied CSV.");
  };

  const copyJSON = () => {
    if (!result) return;
    const objects = result.rows.map((r) =>
      Object.fromEntries(result.columns.map((c, i) => [c, r[i] ?? ""])),
    );
    void navigator.clipboard.writeText(JSON.stringify(objects, null, 2));
    toast.success("Copied JSON.");
  };

  return (
    <div className="flex flex-col gap-3">
      <div className="overflow-hidden rounded-lg border border-zinc-800 bg-[#09090b] shadow-card">
        <div className="flex flex-wrap items-center justify-between gap-2 border-b border-zinc-800 px-3 py-2">
          <div className="flex flex-wrap items-center gap-1.5">
            {samples.map((s) => (
              <button
                key={s}
                type="button"
                onClick={() => setQuery(s)}
                className="rounded border border-zinc-800 bg-zinc-900 px-2 py-0.5 font-mono text-[10.5px] text-zinc-400 transition-colors hover:border-zinc-700 hover:text-zinc-200"
              >
                {s.length > 28 ? `${s.slice(0, 28)}...` : s}
              </button>
            ))}
          </div>
          <Button
            size="sm"
            loading={run.isPending}
            onClick={() => void execute()}
            className="h-7 bg-zinc-100 text-zinc-950 hover:bg-white"
          >
            <HugeiconsIcon icon={PlayIcon} data-icon="inline-start" className="size-3.5" strokeWidth={1.75} />
            Run
          </Button>
        </div>
        <Textarea
          value={query}
          onChange={(e) => setQuery(e.target.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
              e.preventDefault();
              void execute();
            }
          }}
          placeholder="Enter query (Cmd/Ctrl+Enter to run)"
          className="min-h-[120px] resize-y rounded-none border-0 bg-transparent p-3 font-mono text-xs text-zinc-100 placeholder:text-zinc-500 focus-visible:ring-0"
        />
      </div>

      {execError && (
        <div className="flex flex-col gap-1 rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 text-xs text-destructive">
          <div className="font-mono whitespace-pre-wrap break-words">{execError}</div>
          {(result?.username || result?.database) && (
            <div className="font-mono text-[11px] text-destructive/80">
              Attempted user: {result.username || "default"} · database: {result.database || "default"}
            </div>
          )}
        </div>
      )}

      {result && !execError && (
        <div className="flex flex-col gap-2 rounded-lg border bg-card shadow-card">
          <div className="flex flex-wrap items-center justify-between gap-2 border-b px-3 py-2 text-xs">
            <div className="flex items-center gap-3 font-mono text-[11px] text-muted-foreground tabular-nums">
              <span>{result.row_count} rows</span>
              <span>{result.duration_ms}ms</span>
              {result.truncated && <span className="text-status-unconfigured">truncated</span>}
            </div>
            {result.columns.length > 0 && (
              <div className="flex items-center gap-1.5">
                <Button variant="ghost" size="xs" onClick={copyCSV}>
                  <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                  CSV
                </Button>
                <Button variant="ghost" size="xs" onClick={copyJSON}>
                  <HugeiconsIcon icon={Copy01Icon} data-icon="inline-start" className="size-3" strokeWidth={1.75} />
                  JSON
                </Button>
              </div>
            )}
          </div>

          {result.columns.length > 0 ? (
            <div className="max-h-[380px] overflow-auto">
              <Table>
                <TableHeader>
                  <TableRow>
                    {result.columns.map((col, idx) => (
                      <TableHead key={`${col}-${idx}`} className="h-8 font-mono text-[11px]">
                        {col}
                      </TableHead>
                    ))}
                  </TableRow>
                </TableHeader>
                <TableBody>
                  {result.rows.map((row, rIdx) => (
                    <TableRow key={rIdx}>
                      {row.map((cell, cIdx) => (
                        <TableCell key={cIdx} className="py-1.5 font-mono text-[11.5px]">
                          {cell}
                        </TableCell>
                      ))}
                    </TableRow>
                  ))}
                </TableBody>
              </Table>
            </div>
          ) : (
            <pre className="max-h-[320px] overflow-auto bg-[#09090b] p-3 font-mono text-xs whitespace-pre-wrap break-words text-zinc-200">
              {result.raw_output || "OK (0 rows returned)"}
            </pre>
          )}
        </div>
      )}
    </div>
  );
}
