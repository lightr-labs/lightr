"use client";

import "@xterm/xterm/css/xterm.css";

import { useEffect, useRef, useState } from "react";

import { StateBadge } from "@/components/shared/badge";
import { Button } from "@/components/ui/button";
import {
  Select,
  SelectContent,
  SelectGroup,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from "@/components/ui/select";
import { resolveWsTarget } from "@/lib/api/live";
import { useServices } from "@/lib/api/workloads";

type ConnState = "idle" | "connecting" | "connected" | "closed" | "error";

export function TerminalPanel({
  mode,
  initialServiceId,
  nodeId,
  hidePicker = false,
  autoConnect = false,
}: {
  mode: "exec" | "console" | "node";
  initialServiceId?: string;
  nodeId?: string;
  hidePicker?: boolean;
  autoConnect?: boolean;
}) {
  const { data: services = [] } = useServices(
    mode === "console" ? "database" : undefined,
  );
  const [selectedId, setSelectedId] = useState(initialServiceId ?? "");
  const [prevPropId, setPrevPropId] = useState(initialServiceId ?? "");
  const [connState, setConnState] = useState<ConnState>("idle");
  const [errorMsg, setErrorMsg] = useState<string | null>(null);
  const [sessionKey, setSessionKey] = useState(0);
  const [connected, setConnected] = useState(autoConnect);

  if ((initialServiceId ?? "") !== prevPropId) {
    setPrevPropId(initialServiceId ?? "");
    setSelectedId(initialServiceId ?? "");
  }

  const hostRef = useRef<HTMLDivElement | null>(null);
  const activeTargetId =
    mode === "node"
      ? nodeId || "local"
      : selectedId || initialServiceId || services[0]?.id || "";

  useEffect(() => {
    if (!connected || !activeTargetId || !hostRef.current) return;

    let cancelled = false;
    let socket: WebSocket | null = null;
    let observer: ResizeObserver | null = null;
    let resizeTimer: ReturnType<typeof setTimeout> | null = null;
    let disposeTerm: (() => void) | null = null;
    let disposeData: (() => void) | null = null;

    const container = hostRef.current;

    const start = async () => {
      setConnState("connecting");
      setErrorMsg(null);

      try {
        const [{ Terminal }, { FitAddon }, target] = await Promise.all([
          import("@xterm/xterm"),
          import("@xterm/addon-fit"),
          resolveWsTarget(mode, activeTargetId),
        ]);

        if (cancelled) return;

        const term = new Terminal({
          cursorBlink: true,
          fontSize: 12,
          fontFamily:
            "var(--font-geist-mono), ui-monospace, SFMono-Regular, monospace",
          theme: {
            background: "#09090b",
            foreground: "#fafafa",
            cursor: "#fafafa",
            selectionBackground: "rgba(250, 250, 250, 0.2)",
          },
          scrollback: 5000,
        });

        const fit = new FitAddon();
        term.loadAddon(fit);
        term.open(container);
        if (container.clientWidth > 0 && container.clientHeight > 0) {
          fit.fit();
        }

        disposeTerm = () => term.dispose();
        requestAnimationFrame(() => {
          if (!cancelled && container.clientWidth > 0 && container.clientHeight > 0) {
            fit.fit();
          }
        });

        socket = new WebSocket(target.url);
        socket.binaryType = "arraybuffer";

        const sendResize = () => {
          if (
            !socket ||
            socket.readyState !== WebSocket.OPEN ||
            container.clientWidth <= 0 ||
            container.clientHeight <= 0
          ) {
            return;
          }
          fit.fit();
          if (term.cols > 0 && term.rows > 0) {
            socket.send(
              JSON.stringify({
                type: "resize",
                cols: term.cols,
                rows: term.rows,
              }),
            );
          }
        };

        socket.onopen = () => {
          if (cancelled) return;
          setConnState("connected");
          sendResize();
          term.focus();
        };

        socket.onmessage = (evt) => {
          if (evt.data instanceof ArrayBuffer) {
            term.write(new Uint8Array(evt.data));
          } else if (typeof evt.data === "string") {
            term.write(evt.data);
          }
        };

        let hadError = false;

        socket.onerror = () => {
          if (cancelled) return;
          hadError = true;
          setErrorMsg("WebSocket handshake failed.");
          setConnState("error");
        };

        socket.onclose = (evt) => {
          if (cancelled) return;
          if (evt.code !== 1000 && !hadError) {
            setErrorMsg(`Closed (${evt.code})`);
          }
          if (!hadError) {
            setConnState("closed");
          }
        };

        const dataSub = term.onData((data) => {
          if (socket && socket.readyState === WebSocket.OPEN) {
            socket.send(data);
          }
        });
        disposeData = () => dataSub.dispose();

        observer = new ResizeObserver(() => {
          if (resizeTimer) clearTimeout(resizeTimer);
          resizeTimer = setTimeout(sendResize, 60);
        });
        observer.observe(container);
      } catch (err) {
        if (cancelled) return;
        setErrorMsg(err instanceof Error ? err.message : "Connection failed.");
        setConnState("error");
      }
    };

    void start();

    return () => {
      cancelled = true;
      if (resizeTimer) clearTimeout(resizeTimer);
      observer?.disconnect();
      disposeData?.();
      if (
        socket &&
        (socket.readyState === WebSocket.OPEN ||
          socket.readyState === WebSocket.CONNECTING)
      ) {
        socket.close(1000, "closed");
      }
      disposeTerm?.();
    };
  }, [connected, activeTargetId, mode, sessionKey]);

  const tone =
    connState === "connected"
      ? "running"
      : connState === "connecting"
        ? "pending"
        : connState === "error"
          ? "error"
          : "idle";

  return (
    <div className="flex flex-col gap-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex items-center gap-2">
          {!hidePicker && mode !== "node" && (
            <Select
              value={activeTargetId}
              onValueChange={(next) => {
                setSelectedId(next);
                setConnected(false);
                setConnState("idle");
                setErrorMsg(null);
              }}
            >
              <SelectTrigger className="h-8 w-full text-xs sm:w-[220px]">
                <SelectValue
                  placeholder={
                    mode === "console" ? "Select database" : "Select service"
                  }
                />
              </SelectTrigger>
              <SelectContent>
                <SelectGroup>
                  {services.map((s) => (
                    <SelectItem key={s.id} value={s.id}>
                      {s.name} ({s.engine})
                    </SelectItem>
                  ))}
                </SelectGroup>
              </SelectContent>
            </Select>
          )}

          <StateBadge state={tone} label={connState} />
        </div>

        <div className="flex items-center gap-2">
          {connected ? (
            <>
              <Button
                variant="secondary"
                size="sm"
                onClick={() => setSessionKey((k) => k + 1)}
              >
                Reconnect
              </Button>
              <Button
                variant="outline"
                size="sm"
                onClick={() => {
                  setConnected(false);
                  setConnState("closed");
                }}
              >
                Disconnect
              </Button>
            </>
          ) : (
            <Button
              size="sm"
              disabled={!activeTargetId}
              loading={connState === "connecting"}
              onClick={() => {
                setConnected(true);
                setSessionKey((k) => k + 1);
              }}
            >
              Connect
            </Button>
          )}
        </div>
      </div>

      {errorMsg && (
        <div className="rounded-lg border border-destructive/30 bg-destructive/5 px-3 py-2 font-mono text-xs text-destructive">
          {errorMsg}
        </div>
      )}

      <div className="overflow-hidden rounded-lg border bg-[#09090b] shadow-card">
        <div ref={hostRef} className="h-[52vh] min-h-[280px] max-h-[520px] w-full p-2 sm:h-[440px]">
          {!connected && (
            <div className="flex h-full items-center justify-center font-mono text-xs text-zinc-400">
              {mode === "console"
                ? "DB console idle"
                : mode === "node"
                  ? "Host shell idle"
                  : "Terminal idle"}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
