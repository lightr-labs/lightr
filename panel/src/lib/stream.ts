"use client";

import { useCallback, useEffect, useRef, useState, useSyncExternalStore } from "react";

export type StreamState =
  | "idle"
  | "connecting"
  | "live"
  | "reconnecting"
  | "paused"
  | "closed"
  | "error";

function subscribeVisibility(cb: () => void) {
  document.addEventListener("visibilitychange", cb);
  return () => document.removeEventListener("visibilitychange", cb);
}

function usePageVisible(): boolean {
  return useSyncExternalStore(
    subscribeVisibility,
    () => document.visibilityState !== "hidden",
    () => true,
  );
}

interface StreamOptions<T> {
  url: string | null;
  enabled?: boolean;
  maxItems?: number;
  reconnect?: boolean;
  resetOnReconnect?: boolean;
  dedupeKey?: (item: T) => string | null;
  onItem?: (item: T) => void;
  onReset?: () => void;
}

interface StreamResult<T> {
  items: T[];
  state: StreamState;
  error: string | null;
  clear: () => void;
  retry: () => void;
}

const BACKOFF_MS = [1000, 2000, 4000, 8000, 15000] as const;

export function useStream<T>({
  url,
  enabled = true,
  maxItems = 500,
  reconnect = true,
  resetOnReconnect = true,
  dedupeKey,
  onItem,
  onReset,
}: StreamOptions<T>): StreamResult<T> {
  const [items, setItems] = useState<T[]>([]);
  const [state, setState] = useState<StreamState>("idle");
  const [error, setError] = useState<string | null>(null);
  const [attemptKey, setAttemptKey] = useState(0);

  const onItemRef = useRef(onItem);
  const onResetRef = useRef(onReset);
  const dedupeKeyRef = useRef(dedupeKey);
  useEffect(() => {
    onItemRef.current = onItem;
    onResetRef.current = onReset;
    dedupeKeyRef.current = dedupeKey;
  });

  const seenRef = useRef<Set<string>>(new Set());

  const clear = useCallback(() => {
    seenRef.current.clear();
    setItems([]);
  }, []);

  const retry = useCallback(() => {
    setAttemptKey((k) => k + 1);
  }, []);

  const visible = usePageVisible();
  const active = Boolean(url && enabled);
  const running = active && visible;

  useEffect(() => {
    if (!url || !enabled || !visible) return;

    let cancelled = false;
    let attempt = 0;
    let timer: ReturnType<typeof setTimeout> | null = null;
    let controller: AbortController | null = null;
    let didReset = false;

    const connect = async () => {
      if (cancelled) return;
      controller = new AbortController();

      if (!didReset || resetOnReconnect) {
        didReset = true;
        seenRef.current.clear();
        setItems([]);
        onResetRef.current?.();
      }

      setState(attempt === 0 ? "connecting" : "reconnecting");
      setError(null);

      try {
        const res = await fetch(url, {
          method: "GET",
          signal: controller.signal,
          cache: "no-store",
        });

        if (!res.ok) {
          let msg = `HTTP ${res.status}`;
          try {
            const payload = (await res.json()) as { error?: string };
            if (payload.error) msg = payload.error;
          } catch {
            // Keep HTTP status fallback.
          }
          if (!cancelled) {
            setError(msg);
            setState("error");
          }
          return;
        }

        if (!res.body) {
          if (!cancelled) setState("closed");
          return;
        }

        attempt = 0;
        if (!cancelled) setState("live");

        const reader = res.body.getReader();
        const decoder = new TextDecoder();
        let buffer = "";

        while (!cancelled) {
          const { done, value } = await reader.read();
          if (done) break;
          buffer += decoder.decode(value, { stream: true });

          const lines = buffer.split("\n");
          buffer = lines.pop() ?? "";

          const batch: T[] = [];
          for (const raw of lines) {
            const trimmed = raw.trim();
            if (!trimmed) continue;
            try {
              const parsed = JSON.parse(trimmed) as T;
              const keyFn = dedupeKeyRef.current;
              if (keyFn) {
                const k = keyFn(parsed);
                if (k !== null) {
                  if (seenRef.current.has(k)) continue;
                  seenRef.current.add(k);
                  if (seenRef.current.size > maxItems * 3) {
                    const keep = Array.from(seenRef.current).slice(-maxItems);
                    seenRef.current = new Set(keep);
                  }
                }
              }
              batch.push(parsed);
              onItemRef.current?.(parsed);
            } catch {
              // Ignore malformed NDJSON frames.
            }
          }

          if (batch.length > 0 && !cancelled) {
            setItems((prev) =>
              prev.length + batch.length > maxItems
                ? [...prev, ...batch].slice(-maxItems)
                : [...prev, ...batch],
            );
          }
        }

        if (!cancelled) {
          if (reconnect) {
            const delay = BACKOFF_MS[Math.min(attempt, BACKOFF_MS.length - 1)] ?? 15000;
            attempt += 1;
            setState("reconnecting");
            timer = setTimeout(() => void connect(), delay);
          } else {
            setState("closed");
          }
        }
      } catch (err) {
        if (cancelled) return;
        if (err instanceof DOMException && err.name === "AbortError") return;
        const msg = err instanceof Error ? err.message : "Stream disconnected";
        setError(msg);
        if (reconnect) {
          const delay = BACKOFF_MS[Math.min(attempt, BACKOFF_MS.length - 1)] ?? 15000;
          attempt += 1;
          setState("reconnecting");
          timer = setTimeout(() => void connect(), delay);
        } else {
          setState("error");
        }
      }
    };

    void connect();

    return () => {
      cancelled = true;
      if (timer) clearTimeout(timer);
      controller?.abort();
    };
  }, [url, enabled, visible, maxItems, reconnect, resetOnReconnect, attemptKey]);

  return {
    items: active ? items : [],
    state: !active ? "idle" : !visible ? "paused" : state,
    error: running ? error : null,
    clear,
    retry,
  };
}
