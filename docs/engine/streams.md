# Streams

All unidirectional live streams send non-buffering headers (`Cache-Control: no-cache`, `Connection: keep-alive`, `X-Accel-Buffering: no`), flush every frame immediately via `http.NewResponseController(w).Flush()`, scrub active secrets via `crypto.Redactor`, emit `15s` keepalive heartbeats, and close cleanly on context cancellation.

## 1. Live Deployment & Job Stream (`GET /v1/jobs/{id}/stream`)

- Implemented in `engine/jobs/`. Replays persisted NDJSON lines from `seq: 1`, deduplicates live pushes by `seq`, parses `[stage:<name>]` markers with automatic per-stage `duration_ms` timing, redacts active secrets before persisting or streaming, supports mid-stream cancellation (`POST /v1/jobs/{id}/cancel`), and forwards transparently to remote worker nodes.
- When a job is still `queued` (no log file created yet), `Stream()` emits an explicit `[stage:queue]` frame (`queued — waiting for active deploy to finish`) before the closing `done` frame so clients never render an empty screen. Every failed job always persists `[stage:error] <reason>` in its log file.
- Ends cleanly with `{"event":"done","status":"...","exit_code":...}`.

## 2. Live Container Runtime Logs Stream (`GET /v1/services/{id}/logs`)

- Implemented in `engine/docker/logs.go` (`StreamServiceLogs`). Demuxes non-TTY Docker streams with `stdcopy.StdCopy`, parses and strips leading Docker RFC3339Nano timestamps via `SplitDockerTimestamp` (emitting one clean timestamp per frame), compiles `search` regex once per stream, guards writes with a mutex, redacts service secrets, emits `15s` keepalive heartbeats, and performs seamless zero-downtime handoff when a deployment replaces the active container (emitting `{"event":"container_switched","old_id":"...","new_id":"...","ts":"..."}` without disconnecting the client).
- Panel clients replace/deduplicate buffered tail snapshots on reconnect (`resetOnReconnect: true` + `dedupeKey`) so historical lines never duplicate across reconnects. Container log requests always send `stream=all` and filter client-side by parsed severity (`ERR_RE` covers `FATAL`, `PANIC`, `CRIT`/`critical`, `ERROR`, `exception`, `permission denied`, `operation not permitted`, and non-zero exits; `WARN`/`WARNING` -> amber `WARN`; `LOG:`/`INFO:`/`NOTICE:` and non-error `stderr` -> neutral `LOG`): `[err]` shows strictly parsed error lines (never healthy PostgreSQL `LOG:` or `WARN:` lines written to `stderr`), `[out]` shows non-error lines, and `[all]` shows everything. Project logs open in active `Live` mode (`Live` + `Pause`, toggling to `Paused` + `Resume`) and stay connected while jobs are `queued`/`running`.
- Query parameters: `tail` (default `200`), `follow` (default `true`), `since`, `stream` (`all`/`stdout`/`stderr`), `search`. Forwards transparently for remote worker services.

## 3. Live Domain Access Logs Stream (`GET /v1/domains/{id}/logs`)

- Implemented in `engine/system/logs.go` (`StreamAccessLogs`). Tails `<data-dir>/logs/caddy-access.log` incrementally from a bounded tail window, detects file rotation/truncation, scrubs sensitive tokens, filters strictly to the authorized domain `hostname`, and forwards transparently for remote worker services.

## 4. Live Telemetry & Monitoring Stream (`GET /v1/system/stream`)

- Implemented in `engine/system/metrics.go` and `engine/api/system.go`. Pushes `2s` NDJSON snapshots including CPU, memory, disk, network bytes and throughput rates (`rx_rate`, `tx_rate`), active jobs, container states, probes, and alerts.
- Platform `admin`/`owner` callers receive host-wide snapshots; org-scoped callers receive strictly filtered telemetry containing only their authorized organizations' services and active jobs.

## 5. Live Workspace State Bus Stream (`GET /v1/events/stream`)

- Implemented in `engine/api/events.go`. Organization-isolated in-memory pub/sub (`EventBus`) with bounded per-subscriber buffers (dropping slow consumers cleanly without blocking publishers) and guaranteed cleanup on disconnect.
- Publishes typed events (`service.state`, `job.started`, `job.finished`, `container.event`, `domain.dns`, `backup.finished`, `schedule.finished`, `node.status`).

## 6. Interactive Container Terminal WebSocket (`GET /v1/services/{id}/exec`)

- Implemented in `engine/docker/exec.go`. Full-duplex PTY shell (`DefaultShellCmd` preferring `bash` with `sh` fallback) with strict frontend `Origin` matching (`WSOriginPatterns`), fail-closed short-lived one-time ticket auth (`POST /v1/auth/ws-ticket` via panel `/api/ws`, which rejects any non-2xx ticket response with an explicit error instead of returning an unauthenticated URL), JSON terminal resize control messages (`{"type":"resize","cols":N,"rows":M}`), idle timeout (`ExecIdleTimeout`), guaranteed process cleanup on disconnect, explicit error frames on exec/attach failure, and transparent remote worker proxying.

## 7. Interactive Database Console WebSocket (`GET /v1/services/{id}/console`)

- Launches the engine's native CLI client inside running database containers with decrypted credentials passed strictly via environment variables (never command arguments or logs), strict `Origin` matching, resize, idle timeout, and transparent remote worker proxying.

## 8. Host System & Reverse Proxy Logs Stream (`GET /v1/system/logs`)

- Platform-owner-only read-only text stream (`lightr` or `caddy` unit allowlist only) with `15s` keepalive heartbeats, write-mutex safety, and secret redaction.

## 9. Per-Resource Historical Metrics & Query Execution

- **Historical Container Metrics (`GET /v1/services/{id}/metrics`)**: Queries SQLite `metrics` scoped by `service_id` for `15m`, `1h`, `6h`, or `24h` windows, returning `{service_id, range, points}` (`cpu_pct`, `mem_used`, `mem_limit`, `net_rx`, `net_tx`, `net_rx_rate`, `net_tx_rate`, `block_read`, `block_write`, `pids`, `healthy`). Live single-shot snapshots are served from `GET /v1/services/{id}/stats`.
- **Bounded Database Query Execution (`POST /v1/services/{id}/query`)**: Non-interactive SQL/CLI execution via `docker.ExecOutput` with passwords strictly in env vars, `15s` timeout, `1 MiB` output cap, and `500`-row cap returning structured `{columns, rows, row_count, truncated, duration_ms, raw_output?, error?}`.
