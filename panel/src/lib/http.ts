import http from "node:http";
import https from "node:https";
import { Readable } from "node:stream";

const AGENT_KEY_HTTP = Symbol.for("lightr.panel.httpAgent");
const AGENT_KEY_HTTPS = Symbol.for("lightr.panel.httpsAgent");

type GlobalWithAgents = typeof globalThis & {
  [AGENT_KEY_HTTP]?: http.Agent;
  [AGENT_KEY_HTTPS]?: https.Agent;
};

const AGENT_OPTIONS: https.AgentOptions = {
  keepAlive: true,
  keepAliveMsecs: 30_000,
  maxSockets: 64,
  maxFreeSockets: 16,
  scheduling: "lifo",
  timeout: 300_000,
};

function getAgent(protocol: string): http.Agent | https.Agent {
  const g = globalThis as GlobalWithAgents;
  if (protocol === "https:") {
    if (!g[AGENT_KEY_HTTPS]) {
      g[AGENT_KEY_HTTPS] = new https.Agent(AGENT_OPTIONS);
    }
    return g[AGENT_KEY_HTTPS];
  }
  if (!g[AGENT_KEY_HTTP]) {
    g[AGENT_KEY_HTTP] = new http.Agent(AGENT_OPTIONS);
  }
  return g[AGENT_KEY_HTTP];
}

export interface UpstreamResponse {
  status: number;
  headers: Headers;
  body: ReadableStream<Uint8Array> | null;
  text(): Promise<string>;
  json<T>(): Promise<T>;
}

function incomingToHeaders(raw: http.IncomingHttpHeaders): Headers {
  const out = new Headers();
  for (const [key, val] of Object.entries(raw)) {
    if (val === undefined) continue;
    if (Array.isArray(val)) {
      for (const item of val) out.append(key, item);
    } else {
      out.set(key, val);
    }
  }
  return out;
}

function headersToOutgoing(headers?: HeadersInit): Record<string, string> {
  const out: Record<string, string> = {};
  if (!headers) return out;
  new Headers(headers).forEach((value, key) => {
    out[key] = value;
  });
  return out;
}

function readAll(res: http.IncomingMessage): Promise<Buffer> {
  return new Promise((resolve, reject) => {
    const chunks: Buffer[] = [];
    res.on("data", (chunk: Buffer | string) => {
      chunks.push(Buffer.isBuffer(chunk) ? chunk : Buffer.from(chunk));
    });
    res.on("end", () => resolve(Buffer.concat(chunks)));
    res.on("error", reject);
  });
}

/**
 * Performs an HTTP/HTTPS request reusing a process-wide keep-alive connection pool.
 * Supports streaming both request bodies and responses without buffering.
 */
export function pooledRequest(
  rawUrl: string,
  init: {
    method?: string;
    headers?: HeadersInit;
    body?: Buffer | ReadableStream<Uint8Array> | null;
    signal?: AbortSignal;
    stream?: boolean;
    timeoutMs?: number;
    socketPath?: string;
  } = {},
): Promise<UpstreamResponse> {
  const target = new URL(rawUrl);
  const isHttps = !init.socketPath && target.protocol === "https:";
  const transport = isHttps ? https : http;
  const method = (init.method || "GET").toUpperCase();
  const headers = headersToOutgoing(init.headers);
  const agent = init.socketPath ? undefined : getAgent(target.protocol);

  return new Promise((resolve, reject) => {
    let settled = false;
    const reqOpts: http.RequestOptions = init.socketPath
      ? {
          socketPath: init.socketPath,
          path: `${target.pathname}${target.search}`,
          method,
          headers,
        }
      : {
          protocol: target.protocol,
          hostname: target.hostname,
          port: target.port || (isHttps ? 443 : 80),
          path: `${target.pathname}${target.search}`,
          method,
          headers,
          agent,
        };
    const req = transport.request(
      reqOpts,
      (res) => {
        if (settled) return;
        settled = true;

        const status = res.statusCode ?? 502;
        const resHeaders = incomingToHeaders(res.headers);
        const nullBody = method === "HEAD" || status === 204 || status === 304;

        if (init.stream) {
          const webStream = nullBody
            ? null
            : (Readable.toWeb(res) as ReadableStream<Uint8Array>);
          if (nullBody) res.resume();
          resolve({
            status,
            headers: resHeaders,
            body: webStream,
            text: () => Promise.resolve(""),
            json: () => Promise.reject(new Error("Response is streamed.")),
          });
          return;
        }

        const bufPromise = nullBody ? Promise.resolve(Buffer.alloc(0)) : readAll(res);
        if (nullBody) res.resume();
        resolve({
          status,
          headers: resHeaders,
          body: null,
          text: async () => (await bufPromise).toString("utf8"),
          json: async <T>() => JSON.parse((await bufPromise).toString("utf8")) as T,
        });
      },
    );

    const onAbort = () => {
      req.destroy(new DOMException("The operation was aborted.", "AbortError"));
    };

    if (init.signal) {
      if (init.signal.aborted) {
        onAbort();
      } else {
        init.signal.addEventListener("abort", onAbort, { once: true });
        req.on("close", () => init.signal?.removeEventListener("abort", onAbort));
      }
    }

    const timeoutMs = init.timeoutMs ?? 300_000;
    if (timeoutMs > 0) {
      req.setTimeout(timeoutMs, () => {
        req.destroy(new Error("Upstream engine request timed out."));
      });
    }

    req.on("error", (err) => {
      if (settled) return;
      settled = true;
      reject(err);
    });

    if (init.body && method !== "GET" && method !== "HEAD") {
      if (Buffer.isBuffer(init.body)) {
        req.end(init.body);
      } else {
        const nodeBody = Readable.fromWeb(
          init.body as unknown as Parameters<typeof Readable.fromWeb>[0],
        );
        nodeBody.on("error", (err) => req.destroy(err));
        nodeBody.pipe(req);
      }
    } else {
      req.end();
    }
  });
}

export async function pooledJson<T>(
  rawUrl: string,
  opts: { bearer?: string; timeoutMs?: number; socketPath?: string } = {},
): Promise<{ status: number; data: T | null }> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), opts.timeoutMs ?? 4000);
  try {
    const res = await pooledRequest(rawUrl, {
      method: "GET",
      headers: opts.bearer
        ? { Authorization: `Bearer ${opts.bearer}`, Accept: "application/json" }
        : { Accept: "application/json" },
      signal: controller.signal,
      socketPath: opts.socketPath,
    });
    if (res.status < 200 || res.status >= 300) {
      return { status: res.status, data: null };
    }
    try {
      const data = await res.json<T>();
      return { status: res.status, data };
    } catch {
      return { status: res.status, data: null };
    }
  } finally {
    clearTimeout(timer);
  }
}
