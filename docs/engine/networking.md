# Networking

## Docker Isolation & Zero-IP Service Codes (`engine/docker/`, `engine/core/code.go`)

- Each organization uses a dedicated bridge network named `lightr_net_<org_id>` (`docker.OrgNetwork(orgID)` in `network.go`), isolating containers in one organization from another with zero intermediate project-folder layer.
- Only HTTP-routed projects/apps (`kind="app"`) attach to the shared reverse-proxy network `lightr-edge` (`ServiceExtraNetworks`). Databases (`kind="database"`) are **never** attached to `lightr-edge` and never publish host ports by default.
- Multiple projects/apps may run on the same internal port (e.g. `3000` or `8080`) with zero host port bindings, routed by Caddy hostname matching; multiple databases may run on the same standard internal port (e.g. `5432`, `3306`, `6379`) inside their isolated organization networks with zero conflict.
- Optional Database External TCP Access is disabled by default (`expose_external: false`). When enabled without a custom port (`external_port: 0`), `AllocateExternalDBPort` assigns a guaranteed-unique host port from the managed pool **`20000-29999`**, verified free in both SQLite and live OS TCP bind (`net.Listen("tcp", ...)`). Custom port overrides validate strictly against all allocated DB ports, reserved system ports (`22`, `80`, `443`, `2019`, `9090`), and active OS listeners, returning `409 Conflict` on collision.
- Wildcard DNS-01 ACME policy compiles automatically when `dns.providers.cloudflare` is available and provider tokens exist; missing modules or credentials emit explicit actionable errors. `automatic_https` stays enabled with `disable: false` and `disable_redirects: false`, `/.well-known/acme-challenge/*` is never blocked by app route rules or redirects, and ACME policies emit whenever subjects exist. `POST /v1/domains/{id}/tls/retry` forces Caddy sync and live TLS re-verification, reporting `pending`, `issuing`, `active`, or `failed` with exact error detail.
- Synthetic `sslip.io` auto-domain generation and raw-IP connection URLs are completely removed. Projects auto-assign `<slug>.<wildcard_base>` only when a wildcard preview domain is configured; otherwise they stay on their internal local hostname (`<internal_host>`) until a custom domain is attached.
- Every service receives an immutable, collision-checked internal DNS code formatted as `<sanitized_name>-<6_alnum>` (`services.code`), preserved across restarts, redeployments, and reboots.
- Internal-only services and databases never publish public host ports (`ValidateInternalSpec`). Sibling interpolation and `DBConnURL` resolve strictly to permanent internal service codes rather than raw container IPs.
- Zero-downtime rollouts boot and healthcheck the replacement container without the live internal alias first, then atomically cut over the alias via `SwapAlias`.
- Services launched with `auto_port=true` do not expose host ports; Caddy routes directly to `<container-ip>:<port>` on the organization bridge network (`container.go`, `caddy/sync.go`).
- Default env injection sets `PORT=8080` and `HOST=0.0.0.0` during deployment when omitted by the service's env vars (`api/services.go`).
- Optional `extra_networks` from `AppSpec` connect the container after creation.

## Production vs. Wildcard Preview Domains (`engine/caddy/preview.go`, `engine/api/preview.go`)

- Production domains (`domains.kind="prod"`) attach per service via verified DNS and automatic/custom/DNS-01 HTTPS.
- Preview deployments (`domains.kind="preview"`) require a DNS-verified wildcard preview base domain (`preview_wildcard_domain`, `preview_wildcard_verified` in `settings`). Preview creation fails cleanly if none is verified.
- Each preview receives a random subdomain (`<slug>-<6_alnum>.<wildcard_base>`), protected by either Cloudflare DNS-01 wildcard certs or Caddy On-Demand TLS gated by `GET /v1/preview/ask` (approving active preview hostnames only).
- Every preview route compiles Caddy `forward_auth` pointing to `GET /v1/preview/auth` and bypasses `forward_auth` only for `/__lightr/callback`. Unauthenticated browser requests redirect through `GET /v1/preview/handoff` for a single-use 30-second HMAC-signed ticket exchanged for a preview-scoped `HttpOnly; Secure; SameSite=Lax` cookie (`lightr_preview`) tied to the live `sessions` row. Non-HTML requests receive `401 Unauthorized`.

## Live `/proc` Port Discovery (`engine/docker/port.go`)

`DiscoverPort` polls every `250ms` (default timeout `45s`) using the container's host PID from Docker inspect:

1. Reads `/proc/<pid>/net/tcp` and `/proc/<pid>/net/tcp6` directly on the host (works on `scratch` and distroless containers with no shell or tools inside).
2. Parses sockets in TCP `LISTEN` state (`0A`), decoding little-endian IPv4/IPv6 words and big-endian hex ports.
3. Separates externally reachable listeners from loopback-only listeners (`127.0.0.1` / `::1`).
4. If only loopback listeners exist for `10s`, fails with `ErrLoopbackOnly` and reports that the app must bind to `0.0.0.0`.
5. When multiple reachable ports exist, selection priority is: OCI `ExposedPorts` match -> `PORT` env match -> lowest non-ephemeral port (`< 32768`).
6. Verifies live reachability with a TCP dial and HTTP `GET` probe (`2xx-3xx` if `healthcheck_path` is set; `100-599` otherwise).

## Caddy Reverse Proxy & Rules (`engine/caddy/`)

`lightr` manages native Caddy strictly through its loopback Admin API (`POST /load` with JSON config). Invalid configs are rejected atomically by Caddy so the previous live configuration remains active.

Route order compiled by `caddy.Compile` (`compile.go`):

1. Configured API `hostname` -> internal `api_addr`.
2. Each registered domain (sorted alphabetically) with enabled `rules` ordered by `priority ASC`, optional per-domain `caddy_json`, and `reverse_proxy` to `<container-ip>:<port>` resolved via `caddy.ResolveServiceUpstreams` (`replica.Port` -> `service.Port` -> `domain.Port` -> `8080` fallback for live `auto`-port app containers so `Port: auto` routes are never dropped). When multiple replica upstreams exist, Caddy emits `round_robin` load balancing with passive health checks (`fail_duration: 30s`, `max_fails: 3`, `unhealthy_status: [502, 503, 504]`).
3. Catch-all route without a host matcher returning `404 Not Found` directly from Caddy for raw IPs and unknown hostnames.
4. All ACME issuers (`subjects`, `dns01`, `preview`, `on_demand`) omit empty `email` fields. `caddy.NewClient` writes access logs to `/var/log/caddy/lightr-access.log` when available (avoiding permission failures against mode-`0700` `/var/lib/lightr/logs`), and `Sync` automatically retries `POST /load` without the optional `lightr_access` logger if Caddy reports a log-writer permission error so routing and ACME TLS never stall. `verifyDomain` and `retryDomainTLS` sync Caddy when DNS is verified and SSL is not yet active, then run `dns.ProbeTLSDetail` to report issuer, expiry, and exact failure diagnostics (port 443 refused, timeout, expired/untrusted cert, or ACME issuance pending) instead of a generic stuck pending state.

Magic domains (`caddy/magic.go`) use the optional `magic_base_domain` (or `preview_wildcard_domain`) setting (`<slug>.<base>`) and return empty when unconfigured (no `sslip.io` or raw-IP fallback).

Supported `rules.kind` values compiled to Caddy handlers:

- `maintenance`, `basic_auth` (`bcrypt`), `ip_filter` (`allow`/`deny`), `path_block`, `redirect` (path or regex), `rate_limit`, `cors`, `security`, `header`, `compress` (`zstd`/`gzip`), `strip_prefix`, `add_prefix`, `body_limit`, `forward_auth`.
- `htaccess` is skipped in Caddy JSON and synced to disk under `mounts/<service-id>/.htaccess` (`files/htaccess.go`).
- `HasRateLimit` inspects `caddy list-modules` for `http.handlers.rate_limit`. When absent, `rate_limit` compiles safely to a response header (`X-Lightr-RateLimit-Policy`) so Caddy never rejects the config.

JSON access logs prefer `/var/log/caddy/lightr-access.log` when writable/present on Linux (falling back to `<data-dir>/logs/caddy-access.log`) with rotation (`roll_size_mb: 10`, `roll_keep: 5`). If Caddy rejects `POST /load` due to an unwritable custom log path (`permission denied`, `read-only file system`, or `no such file or directory`), `caddy.Client.Sync` strips the optional `lightr_access` log block and retries immediately so routing and ACME TLS never fail.

## DNS Verifier (`engine/dns/`)

- Queries public DNS resolvers on UDP port `53` with primary/secondary fallback (`verify.go`).
- Auto-detects host public IPv4/IPv6 with a 15-minute cache unless overridden via `public_ipv4`/`public_ipv6` in config.
- Checks resolved IPs against embedded Cloudflare IPv4/IPv6 CIDRs (`cloudflare.go`).
- Evaluates CAA helper logic (`CAAPermits`) to verify whether `letsencrypt.org` is permitted.
- Probes live TLS on port `443` (`tls.go`) to record `ssl_issuer`, `ssl_expiry`, and `ssl_status`.
- Status values: `verified`, `cloudflare_proxied`, `mismatch`, `nxdomain`, `caa_blocked`.
- A `gocron` loop re-checks `pending` domains every `2m` and runs `caddy.Sync` once propagated.

## Edge, DNS & Preview Hardening

- **Caddy Guardrails**: `caddy.Compile` binds the Admin API strictly to loopback, rejects wildcard or control-character hostnames on standard routes, rejects `0.0.0.0/0` `trusted_proxies` CIDRs, validates redirect/prefix rules, and fails closed when a `rate_limit` rule is configured without the `http.handlers.rate_limit` module. `caddy.Client` serializes `Sync` and `DriftCheck` with a mutex, writes materialized custom TLS files atomically, and prunes orphaned certificate directories.
- **DNS & CAA Verification**: `dns.CAAPermits` parses RFC 8659 tag/value records strictly (`issue` / `issuewild` exact CA match). `dns.Classify` rejects private/loopback/link-local IPs when no expected IP is configured, and `dns.ProbeTLS` / `monitor.ProbeDomain` use SSRF-safe dial controls and minimum TLS 1.2.
- **Preview & Limiter Trust Boundaries**: `previewAuth` trusts `X-Forwarded-*` headers only from loopback peers, `previewCallback` re-checks user active status and blocks backslash redirects, `GET /v1/preview/ask` is rate-limited, and `clientIP` trusts `CF-Connecting-IP` only from official Cloudflare CIDR peers.
- **Reboot Replica Refresh**: `system.Reconciler.Once` refreshes shifted bridge IPs for both primary containers and all entries in `service_replicas` after reboot, serialized under a mutex with tracked shutdown goroutines.
