"use client";

import { useRouter, useSearchParams } from "next/navigation";

import { EventsPanel } from "@/components/live/events";
import { LogsPanel } from "@/components/live/logs";
import { TelemetryPanel } from "@/components/live/telemetry";
import { TerminalPanel } from "@/components/live/terminal";
import { FadeIn } from "@/components/motion/motion";
import { useOrgContext } from "@/components/shell/context";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

const ALLOWED_TABS = new Set(["telemetry", "logs", "events", "terminal", "console"]);

export function LiveView({ initialTab }: { initialTab?: string } = {}) {
  const router = useRouter();
  const params = useSearchParams();
  const { href } = useOrgContext();
  const tabParam = initialTab ?? params.get("tab") ?? "telemetry";
  const activeTab = ALLOWED_TABS.has(tabParam) ? tabParam : "telemetry";
  const serviceId = params.get("service") ?? undefined;
  const jobId = params.get("job") ?? undefined;

  const onTabChange = (next: string) => {
    const query = new URLSearchParams(params.toString());
    query.delete("tab");
    const qs = query.toString();
    router.replace(href(`/live/${next}${qs ? `?${qs}` : ""}`), { scroll: false });
  };

  return (
    <FadeIn className="flex flex-col gap-5">
      <div className="flex items-center justify-between gap-3">
        <h1 className="text-lg font-semibold tracking-tight text-foreground">Live</h1>
      </div>

      <Tabs value={activeTab} onValueChange={onTabChange}>
        <div className="overflow-x-auto pb-0.5">
          <TabsList>
            <TabsTrigger value="telemetry">Telemetry</TabsTrigger>
            <TabsTrigger value="logs">Logs</TabsTrigger>
            <TabsTrigger value="events">Events</TabsTrigger>
            <TabsTrigger value="terminal">Terminal</TabsTrigger>
            <TabsTrigger value="console">DB console</TabsTrigger>
          </TabsList>
        </div>

        <TabsContent value="telemetry" className="pt-4">
          <TelemetryPanel />
        </TabsContent>

        <TabsContent value="logs" className="pt-4">
          <LogsPanel initialServiceId={serviceId} initialJobId={jobId} />
        </TabsContent>

        <TabsContent value="events" className="pt-4">
          <EventsPanel />
        </TabsContent>

        <TabsContent value="terminal" className="pt-4">
          <TerminalPanel mode="exec" initialServiceId={serviceId} />
        </TabsContent>

        <TabsContent value="console" className="pt-4">
          <TerminalPanel mode="console" initialServiceId={serviceId} />
        </TabsContent>
      </Tabs>
    </FadeIn>
  );
}
