# API

All HTTP routes are registered in `engine/api/server.go` using standard-library `net/http` (`ServeMux` pattern routing).

- Request bodies are capped at `2 MiB` via `http.MaxBytesReader` (webhooks cap at `5 MiB`).
- Responses use `application/json` (except streaming/log endpoints) and return `{"error":"<message>"}` on failure.
- `GET /healthz`, `GET /v1/public/status`, `GET /v1/openapi.json`, `GET /v1/auth/status`, `GET /v1/auth/capabilities`, `POST /v1/auth/setup`, `POST /v1/auth/login`, and `POST /v1/auth/register` are unauthenticated; `GET /v1/git/github/callback`, `POST /v1/webhooks/git/{id}`, `POST /v1/hooks/{token}`, and `POST /v1/hooks/{token}/upload` authenticate externally; all other `/v1/*` routes accept a valid `sessions` cookie/bearer token or `api_keys` bearer token.

## System & Keys

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/health`, `/healthz` | Returns `{"ok":true}` |
| `GET` | `/v1/system/hostname` | Returns current configured single-hostname appliance URL and `configured` flag |
| `POST` | `/v1/system/hostname` | Sets panel hostname (open on first-run before configured; owner-only afterward), checks DNS, saves config, and syncs single-hostname Caddy routing |
| `GET` | `/v1/release/manifest` | Fetches and validates `manifest.json` from configured `release_base_url` (`channel`: `rc` or `stable`) |
| `GET` | `/v1/keys` | Lists scoped API keys with `prefix`, `scope`, `used_at`, and optional `expires_at` (never raw secrets) |
| `POST` | `/v1/keys` | Creates SHA-256 hashed scoped API key (`name`, `scope`, optional `org_id`, `expires_in_days` / `expires_at`); returns raw token once |
| `DELETE` | `/v1/keys/{id}` | Revokes API key immediately |
| `GET` | `/v1/public/status` | Opt-in public status feed exposing only `public_status: true` services (no IPs, ports, container IDs, or hostnames) |
| `GET` | `/v1/openapi.json` | Self-hosted OpenAPI 3.1 JSON specification |
| `GET` | `/v1/auth/status` | Returns `initialized` and node `mode` (`hub`/`worker`) |
| `GET` | `/v1/auth/capabilities` | Unauthenticated discovery returning `initialized`, `mode`, `password_login`, `passkeys`, and active `providers` (`[{key, label}]` only; zero secrets, client IDs, or URLs) |
| `POST` | `/v1/auth/setup` | Atomic one-time onboarding creating owner (`username`, `email`, Argon2id password), initial org, membership, and project (`403` once initialized) |
| `POST` | `/v1/auth/login` | Rate-limited email-or-username login enforcing TOTP or recovery code when enabled |
| `POST` | `/v1/auth/switch-org` | Switches active session organization after verifying live membership |
| `POST` | `/v1/auth/logout` | Revokes current session and clears cookie |
| `GET` | `/v1/auth/me` | Returns authenticated user or API key principal |
| `POST` | `/v1/auth/me/avatar` | Uploads user avatar image (`avatar_url`) |
| `DELETE` | `/v1/auth/me/avatar` | Removes user avatar image |
| `POST` | `/v1/auth/ws-ticket` | Issues short-lived single-use WebSocket ticket for `/exec`, `/console`, or host node terminal (no `API_KEY` exposed to browsers) |
| `GET` | `/v1/auth/sessions` | Lists caller sessions |
| `DELETE` | `/v1/auth/sessions/{id}` | Revokes a session |
| `POST` | `/v1/auth/password` | Changes password and revokes other sessions |
| `POST` | `/v1/auth/invites` | Owner-only single-use 24h invite token creation |
| `POST` | `/v1/auth/register` | Redeems invite token to create `admin`/`member` user |
| `POST` | `/v1/auth/totp/setup` | Generates encrypted RFC 6238 TOTP secret and `otpauth://` URI |
| `POST` | `/v1/auth/totp/enable` | Verifies first TOTP code and returns 8 single-use recovery codes |
| `POST` | `/v1/auth/totp/disable` | Disables TOTP after verifying password and code/recovery code |
| `POST` | `/v1/auth/bridge/redeem` | Redeems single-use 10m login token behind `X-Lightr-Bridge-Secret` |
| `POST` | `/v1/auth/login-url` | Generates admin/owner single-use 10m login link |
| `GET` | `/v1/auth/methods` | Returns active login methods (password, TOTP, passkeys, SSO identities) |
| `PUT` | `/v1/auth/password-mode` | Toggles password login (`409` if disabling with zero alt methods) |
| `GET` | `/v1/auth/passkeys` | Lists user passkeys |
| `POST` | `/v1/auth/passkey/register/options` | Issues WebAuthn registration challenge bound to Frontend RP ID |
| `POST` | `/v1/auth/passkey/register/verify` | Verifies and stores passkey credential |
| `DELETE` | `/v1/auth/passkeys/{id}` | Deletes passkey (`409` if last login method) |
| `POST` | `/v1/auth/passkey/login/options` | Issues discoverable WebAuthn assertion challenge |
| `POST` | `/v1/auth/passkey/login/verify` | Verifies signature and `sign_count` monotonicity, issues session |
| `GET` | `/v1/auth/providers` | Owner-only lists configured Google/GitHub/OIDC providers with masked `client_secret`, derived `callback_url`, and `authorized_origin` |
| `PUT` | `/v1/auth/providers/{kind}` | Owner-only configures BYOK SSO provider (disabled by default; AES-256-GCM encrypted `client_secret`; runs SSRF-safe validation when enabled; `409` with `affected_users` if disabling locks out passwordless users unless `force: true`) |
| `PATCH` | `/v1/auth/providers/{kind}` | Owner-only partial update of BYOK SSO provider with the same masking, validation, and anti-lockout rules |
| `POST` | `/v1/auth/providers/{kind}/test` | Owner-only live validation of saved or draft provider credentials, saved frontend origin, and SSRF-safe OIDC discovery |
| `DELETE` | `/v1/auth/providers/{kind}` | Owner-only removes SSO provider (`409` with `affected_users` if deleting locks out passwordless users unless `?force=true`) |
| `GET` | `/v1/auth/identities` | Lists caller's linked SSO identities |
| `DELETE` | `/v1/auth/identities/{id}` | Unlinks SSO identity (`409` if last login method) |
| `POST` | `/v1/auth/oauth/{kind}/start` | Generates PKCE S256 authorization URL, per-state OIDC `nonce`, and single-use state (`404` if disabled/missing creds; `403` if `link_user_id` is supplied) |
| `POST` | `/v1/auth/oauth/{kind}/link` | Authenticated session-only identity-link start binding target user ID and session ID server-side |
| `POST` | `/v1/auth/oauth/{kind}/callback` | Exchanges code, verifies OIDC `id_token` signature/claims/nonce, verifies matching session for link flows, enforces invite email binding and locked-signup rule (`404` disabled, `403` uninvited/session mismatch) |
| `GET` | `/v1/users` | Owner-only user list |
| `PATCH` | `/v1/users/{id}` | Owner-only role/disabled update (protects sole owner) |
| `DELETE` | `/v1/users/{id}` | Owner-only user deletion (protects sole owner) |
| `GET` | `/v1/orgs` | Lists organizations where caller holds active membership (with exact role) |
| `POST` | `/v1/orgs` | Creates organization and assigns caller as `owner` |
| `GET` | `/v1/orgs/{id}` | Fetches organization metadata (member required) |
| `PATCH` | `/v1/orgs/{id}` | Updates organization name/slug/logo (`admin`/`owner`) |
| `POST` | `/v1/orgs/{id}/logo` | Uploads organization logo image (`logo_url`) |
| `DELETE` | `/v1/orgs/{id}/logo` | Removes organization logo image |
| `DELETE` | `/v1/orgs/{id}` | Deletes organization (`409` if services exist unless `force=true`) |
| `POST` | `/v1/orgs/{id}/transfer` | Transfers organization ownership |
| `GET` | `/v1/orgs/{id}/audits` | Lists organization-scoped audit entries |
| `GET` | `/v1/orgs/{id}/members` | Lists organization members and roles |
| `PATCH` | `/v1/orgs/{id}/members/{uid}` | Updates member role (protects last remaining owner with `409`) |
| `DELETE` | `/v1/orgs/{id}/members/{uid}` | Removes member (protects last remaining owner with `409`) |
| `POST` | `/v1/orgs/{id}/leave` | Leaves organization (`409` for last remaining owner) |
| `GET` | `/v1/orgs/{id}/invites` | Lists active pending organization invites |
| `POST` | `/v1/orgs/{id}/invites` | Creates single-use 24h org-scoped invite token and queues invite email when Resend is enabled |
| `POST` | `/v1/orgs/{id}/invites/{hash}/resend` | Re-sends invite email for an active pending invite |
| `DELETE` | `/v1/orgs/{id}/invites/{hash}` | Revokes pending invite |
| `POST` | `/v1/projects/{id}/move` | Moves project across orgs with dual-org auth, dry-run, and provider safety |
| `POST` | `/v1/services/{id}/move` | Moves service across projects/orgs with dry-run, provider safety, code retention, network rewiring, and dual-org audits |
| `GET` | `/v1/nodes` | Lists cluster nodes with status, capacity, and service counts |
| `POST` | `/v1/nodes` | Owner-only attach remote worker node (`https://`), encrypts token |
| `POST` | `/v1/nodes/provision` | Owner-only ephemeral SSH worker bootstrap job (credentials never persisted) |
| `GET` | `/v1/nodes/join-command` | Returns generic worker install command template |
| `POST` | `/v1/nodes/{id}/test` | Probes remote worker `/v1/system/info` |
| `POST` | `/v1/nodes/{id}/doctor` | Runs/forwards node diagnostics |
| `DELETE` | `/v1/nodes/{id}` | Owner-only delete (`409` if local or services still assigned) |
| `GET` | `/v1/preview/domain` | Reads wildcard preview base domain, verification state, and DNS provider |
| `PUT` | `/v1/preview/domain` | Owner-only sets/verifies wildcard preview base domain and syncs Caddy |
| `POST` | `/v1/services/{id}/preview` | Creates preview with random subdomain (requires verified wildcard preview domain) |
| `DELETE` | `/v1/services/{id}/preview/{pid}` | Deletes preview service, container, and domain route |
| `GET` | `/internal/caddy/ask` | Strict loopback-only Caddy On-Demand TLS allowlist (approves active registered preview subdomains under the configured base domain only; `403` for non-loopback, wildcards, or unknown hosts) |
| `GET` | `/v1/preview/ask` | Caddy On-Demand TLS validator sharing the same active registered preview allowlist |
| `GET` | `/v1/preview/auth` | Caddy `forward_auth` endpoint (`200` on active session, `302` handoff for HTML, `401` for API) |
| `GET` | `/v1/preview/handoff` | Issues single-use 30s HMAC-signed preview ticket for logged-in hub users |
| `GET` | `/__lightr/callback` | Exchanges preview ticket for `HttpOnly; Secure; SameSite=Lax` preview cookie |
| `GET` | `/v1/system/info` | Returns `version`, `hostname`, `uptime_sec`, `go_version` |
| `GET` | `/v1/system/metrics` | Live CPU %, memory, disk, and load snapshot via `gopsutil` |
| `GET` | `/v1/system/metrics/history` | Historical metrics (`service_id`, `range`: `1h`/`6h`/`12h`/`24h`) |
| `GET` | `/v1/system/stream` | Live 2s NDJSON telemetry stream |
| `GET` | `/v1/system/logs` | Streams allowlisted `journalctl` output (`service`: `lightr` or `caddy`, `lines`, `follow`) |
| `POST` | `/v1/system/prune` | Launches Docker image + build-cache prune job |
| `POST` | `/v1/system/janitor` | Runs immediate tracked cleanup of orphan build dirs, expired logs, dangling stopped containers, and WAL checkpoint |
| `GET` | `/v1/system/doctor` | Returns structured host/runtime self-diagnostic checks |
| `POST` | `/v1/system/update` | Owner-only signed binary update verifying detached Ed25519 signature, pinned HTTPS origin, SHA-256, non-downgrade version, SSRF-safe transport (no redirects), size cap, and target architecture before atomic swap |
| `GET` | `/v1/system/export` | Returns sanitized JSON metadata snapshot (encrypted fields remain omitted) |
| `POST` | `/v1/system/import` | Validates and imports exported bundle (`dry_run`: `true`/`false`) |
| `GET` | `/v1/system/audits` | Filterable audit log listing (`method`, `resource`, `target_id`, `limit`) |
| `GET` | `/v1/keys` | Lists API keys (hashes and tokens never returned) |
| `POST` | `/v1/keys` | Creates key and returns raw 64-char hex `token` once |
| `DELETE` | `/v1/keys/{id}` | Deletes API key |

## Builders & Caddy

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/v1/builders` | Reports installed status, path, and version for `docker_buildx`, `railpack`, `nixpacks`, `pack` |
| `POST` | `/v1/builders/install` | Runs allowlisted install command (`railpack`, `nixpacks`, `pack`) as a streamed job |
| `GET` | `/v1/caddy/status` | Admin API reachability and `rate_limit_module` detection |
| `GET` | `/v1/caddy/config` | Returns live Caddy config (or compiled desired config if unreachable) |
| `POST` | `/v1/caddy/sync` | Recompiles SQLite state and pushes via Caddy `POST /load` |

## Org-Scoped Projects (Apps) & Databases (`/v1/services`)

The obsolete intermediate folder-only `/v1/projects*` routes have been removed. Projects (apps) and Databases are owned directly by Organizations (`org_id`) and run inside isolated `lightr_net_<org_id>` Docker bridge networks.

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/v1/services` | Lists org-scoped projects/apps and databases (optional `org_id`, `kind`, `q`, pagination) |
| `POST` | `/v1/services` | Creates project/app or database directly under `org_id` (auto-enqueues initial detached build/start for apps with repo/image unless `auto_deploy: false`, and immediately pulls/starts databases while surfacing any launch error as `deploy_error`) |
| `GET` | `/v1/services/{id}` | Fetches single service DTO; for databases, includes structured `connection` object (`engine`, `version`, `internal_host`, `internal_port`, `database`, `username`, `password`, `internal_uri`, `internal_http_uri`, `external_enabled`, `external_host`, `external_ip`, `external_domain`, `external_port`, `external_uri`, `external_ip_uri`, `external_http_uri`) with container env fallback for legacy databases |
| `DELETE` | `/v1/services/{id}` | Removes active container and replicas, deletes row, syncs Caddy |
| `POST` | `/v1/services/{id}/deploy` | Enqueues deploy job in strict single-worker FIFO queue (`concurrency = 1`); returns `JobDTO` with `status: "queued"` and 1-based `queue_position` when waiting behind an active deploy (never supersedes earlier queued jobs; accepts `no_cache: true`). Alias: `POST /v1/projects/{id}/deploy` |
| `POST` | `/v1/services/{id}/detect` | Dry-run clone and auto-detection updating `AppSpec` metadata |
| `POST` | `/v1/services/{id}/start` | Starts active container; when no container exists yet and a repo URL or image is configured, auto-enqueues the initial build/deploy (`202 Accepted` with `queued_job_id`); otherwise returns explicit `400 Bad Request`. Alias: `POST /v1/projects/{id}/start` |
| `POST` | `/v1/services/{id}/stop` | Stops active container (marked intentional for event watcher). Alias: `POST /v1/projects/{id}/stop` |
| `POST` | `/v1/services/{id}/restart` | Restarts active container. Alias: `POST /v1/projects/{id}/restart` |
| `GET` | `/v1/databases/versions` | Returns cached official Docker Hub database tags (non-Alpine late-2026 defaults: PostgreSQL `19`, pgvector `pg19`, MySQL `9.7`, MariaDB `12.3`, Redis `8`, Valkey `9.2`, MongoDB `9.0`, ClickHouse `26`) |
| `GET` | `/v1/services/{id}/connection` | Returns structured internal/external database connection fields (`internal_host`, `internal_port`, `database`, `username`, `password`, `internal_uri`, `internal_http_uri`, `external_enabled`, `external_host`, `external_domain`, `external_port`, `external_uri`, `external_http_uri`) with domain-only standard default-port external URIs (`5432`, `3306`, `6379`, `27017`, `9440`; zero `:20000` pool and zero raw server IPs) |
| `GET` | `/v1/domains/database` | Returns org Default Database Wildcard Domain (`wildcard_domain`, `verified`, `dns_provider_id`, `tls_mode`, `required_records`, optional `check`); never falls back to preview domain |
| `PUT` | `/v1/domains/database` | Configures Default Database Wildcard Domain (`org_id`, `wildcard_domain`, `dns_provider_id`) separately from preview wildcard settings |
| `PATCH` | `/v1/services/{id}/database-domain` | Database external hostname lifecycle: `edit_prefix` (`<label>.<db_base>`), `regenerate` (`<6randc>.<db_base>`), or `custom` (`<fqdn>`), syncing Caddy and L4 router |
| `DELETE` | `/v1/services/{id}/database-domain` | Deletes assigned DB hostname(s), removes L4 router entry, and disables external exposure immediately |
| `PATCH` | `/v1/services/{id}/access` | Enables/disables external access routed by the built-in Go L4 Protocol/SNI router on standard default ports (`5432`, `3306`, `6379`, `27017`, `9440`). Assigns a permanent strictly 6-char `<6randc>.<db_base_domain>` hostname from the Default Database Wildcard Domain (never falls back to preview domain; `400` if neither custom nor Default Database Domain exists; `409` if enabling a second MySQL/MariaDB instance on `:3306`) |
| `GET` | `/v1/services/{id}/logs` | Streams demuxed NDJSON container logs (`tail`, `follow`, `since`, `stream`, `search`) |
| `ANY` | `/v1/services/{id}/preview-proxy/{path...}` | Authenticated reverse proxy dialing the running container's live private Docker bridge IP and port for the panel Safari preview iframe (strips upstream `X-Frame-Options` and CSP `frame-ancestors`, rewrites root-relative and `localhost`/`127.0.0.1`/container-IP redirects back to `/api/preview/{id}/...`; served through same-origin `/api/preview/{id}` returning `X-Frame-Options: SAMEORIGIN` and `Content-Security-Policy: frame-ancestors 'self'` on every response plus HTML/CSS/asset path rewriting) |
| `GET` | `/v1/services/{id}/exec` | Upgrades to interactive WebSocket PTY exec session |
| `GET` | `/v1/services/{id}/console` | Upgrades to interactive WebSocket native DB CLI console (`psql`, `mysql`, `mariadb`, `redis-cli`, `valkey-cli`, `mongosh`, `clickhouse-client`) using `buildDBConnection` credentials (PostgreSQL/pgvector healthchecks, role init, backup/restore, console, and queries never connect as `root`) |
| `POST` | `/v1/services/{id}/query` | Admin+ bounded non-interactive database query execution using `buildDBConnection` credentials (passwords passed strictly via env vars, `15s` timeout, max `500` rows, returns `{columns, rows, row_count, truncated, duration_ms, raw_output?, username?, database?, error?}` with actionable auth/role mismatch diagnostics) |
| `GET` | `/v1/services/{id}/stats` | One-shot Docker stats JSON |
| `GET` | `/v1/services/{id}/metrics` | Historical per-service metrics series (`range`: `15m`, `1h`, `6h`, `24h`) |
| `POST` | `/v1/services/{id}/backup` | Admin+ backup job (`provider_id`, `encrypt`, `include_key` requiring platform `owner` + `confirm_key_export: true`) |
| `POST` | `/v1/services/{id}/rollback/{job}` | Redeploys using `image_tag` from a previous job |
| `POST` | `/v1/services/{id}/hook` | Rotates per-service 64-char deploy webhook token (SHA-256 stored; raw returned once) |
| `POST` | `/v1/services/{id}/clone` | Clones service spec, strips live state, rotates hook token, and re-encrypts cloned envs/mounts under fresh AADs |
| `POST` | `/v1/services/{id}/magicdomain` | Generates and persists a strictly 6-char random preview URL (`<6randc>.<wildcard_base>`, `^[a-z0-9]{6}$`, strictly `kind: "preview"`, never `kind: "prod"`) under `preview_wildcard_domain` and syncs Caddy (`409` if unconfigured). Projects auto-assign on create/wildcard-save/reconcile and auto-rotate to a fresh 6-char URL on every build. |
| `GET` | `/v1/services/{id}/workflow` | Generates GitHub Actions YAML workflow (`mode`: `registry` or `direct`) using secrets/placeholders only |

Native database URI formats (credentials safely URL-encoded; external URIs use domain hostnames and standard default ports routed by `engine/router/`):
- PostgreSQL / pgvector: `postgresql://<user>:<pass>@<domain>:5432/<db>` (dual TLS SNI + plaintext `StartupMessage` routing)
- MySQL / MariaDB: `mysql://<user>:<pass>@<domain>:3306/<db>` (single primary instance per host)
- Redis / Valkey: `rediss://:<pass>@<domain>:6379/0`
- MongoDB: `mongodb://<user>:<pass>@<domain>:27017/<db>?authSource=admin&tls=true`
- ClickHouse: `clickhouse://<user>:<pass>@<domain>:9440/<db>?secure=true` and HTTPS `https://<user>:<pass>@<domain>/<db>`

## Envs, Domains, Rules, Mounts & Files

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/v1/envs` | Lists env vars by `service_id` or shared `org_id` + `environment` (encrypted values masked) |
| `POST` | `/v1/envs` | Upserts single service or shared org env var (`encrypted`, `build_arg`, `environment`) |
| `POST` | `/v1/envs/bulk` | Parses raw `.env` text and upserts service or shared org entries |
| `GET` | `/v1/envs/{id}/reveal` | Returns decrypted or plain value |
| `DELETE` | `/v1/envs/{id}` | Deletes env var |
| `GET` | `/v1/domains` | Lists domains (optional `service_id`) |
| `POST` | `/v1/domains` | Creates domain and syncs Caddy |
| `DELETE` | `/v1/domains/{id}` | Deletes domain and syncs Caddy |
| `POST` | `/v1/domains/{id}/verify` | Runs DNS/Cloudflare/RFC 8659 CAA/CNAME/TLS check, returns exact required records and server target IPs, persists status, syncs Caddy if verified |
| `POST` | `/v1/domains/{id}/tls` | Sets `tls_mode` (`auto`, `custom` PEM validated + encrypted, or `dns01` with Cloudflare DNS provider) and syncs Caddy |
| `POST` | `/v1/domains/{id}/tls/retry` | Forces Caddy sync and live TLS verification, returning `{domain_id, hostname, dns_status, ssl_status, tls_state, last_error}` |
| `POST` | `/v1/dns/check` | Inline live DNS/CNAME/CAA/wildcard check for any `hostname` without saving, returning exact required records |
| `GET` | `/v1/domains/{id}/logs` | Streams Caddy JSON access logs filtered for that domain's hostname |
| `GET` | `/v1/rules` | Lists rules (optional `domain_id`, encrypted configs masked) |
| `POST` | `/v1/rules` | Creates rule, syncs `.htaccess` if `kind="htaccess"`, syncs Caddy |
| `PUT` | `/v1/rules/{id}` | Updates rule and syncs Caddy |
| `GET` | `/v1/rules/{id}/reveal` | Returns decrypted or plain rule config |
| `DELETE` | `/v1/rules/{id}` | Deletes rule and syncs Caddy |
| `GET` | `/v1/mounts` | Lists mounts (optional `service_id`) |
| `POST` | `/v1/mounts` | Creates mount (file mounts materialized under sandbox; encrypted written `0600`) |
| `DELETE` | `/v1/mounts/{id}` | Deletes mount |
| `GET` | `/v1/mounts/{id}/archive` | Streams `.tar.gz` archive of mount directory |
| `POST` | `/v1/mounts/{id}/archive` | Extracts `.tar.gz` archive into mount with zip-slip, symlink, and size protection |
| `GET` | `/v1/files` | Lists sandbox directory (`root`: `mounts`/`volumes`, `path`) |
| `GET` | `/v1/files/content` | Reads sandboxed file |
| `PUT` | `/v1/files/content` | Writes sandboxed file |
| `DELETE` | `/v1/files` | Deletes sandboxed file or directory |
| `POST` | `/v1/files/chmod` | Updates octal permissions on sandboxed entry |

## Providers, Git, Schedules & Jobs

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/v1/providers` | Lists providers (optional `kind`; encrypted configs masked) |
| `POST` | `/v1/providers` | Creates provider (auto-generates ED25519 keypair for `kind="git"`, `driver="ssh"`) |
| `GET` | `/v1/providers/{id}/reveal` | Returns decrypted or plain provider config |
| `DELETE` | `/v1/providers/{id}` | Deletes provider |
| `POST` | `/v1/providers/{id}/test` | Runs storage probe (`HeadBucket` + put/delete) or sends test notification |
| `GET` | `/v1/providers/{id}/repos` | Discovers GitHub PAT or GitLab repositories |
| `GET` | `/v1/providers/{id}/branches` | Lists repository branches (`repo`) |
| `POST` | `/v1/git/github/manifest` | Creates placeholder `github_app` provider and returns dynamic manifest JSON |
| `GET` | `/v1/git/github/callback` | Exchanges GitHub manifest conversion `code` and encrypts PEM + webhook secret |
| `POST` | `/v1/webhooks/git/{id}` | Verifies HMAC-SHA256 signature (`X-Hub-Signature-256`), filters `watch_paths`, triggers matching `auto_deploy` services |
| `POST` | `/v1/hooks/{token}` | Unauthenticated per-service deploy webhook verified via constant-time SHA-256 match; accepts optional `image`, `tag`, `commit_sha`, `no_cache` locked strictly to the service's base repository (`403` on mismatch) |
| `POST` | `/v1/hooks/{token}/upload` | Streams `docker save` tarball (`application/x-tar` or gzip auto-detected) into Docker `ImageLoad`, enforces `max_upload_bytes` (default `2 GiB`, `413` on overflow), retags `lightr/<service-id>:<job-id>`, and queues zero-downtime rollout |
| `GET` | `/v1/docker/overview` | Docker `system df` disk usage breakdown |
| `GET` | `/v1/docker/containers` | Lists Docker containers (`all` default `true`) |
| `GET` | `/v1/docker/images` | Lists Docker images |
| `GET` | `/v1/docker/volumes` | Lists Docker volumes |
| `GET` | `/v1/docker/networks` | Lists Docker networks |
| `POST` | `/v1/docker/prune` | Selective prune job (`target`: `containers`, `images`, `volumes`, `networks`, `buildcache`, `all`) |
| `POST` | `/v1/blueprints/preview` | Parses external JSON/YAML blueprint and resolves tokens with masked secrets |
| `POST` | `/v1/blueprints/deploy` | Resolves blueprint, creates project/compose service/envs/domains, queues deploy job |
| `GET` | `/v1/monitor/overview` | Host thresholds, active alerts, service 24h/7d uptime %, latency, restarts, and SSL countdowns |
| `GET` | `/v1/monitor/thresholds` | Reads global alert thresholds from `settings` |
| `PUT` | `/v1/monitor/thresholds` | Updates global alert thresholds in `settings` |
| `GET` | `/v1/monitor/uptime/{id}` | Per-service uptime %, p50/p95 latency, and granular metrics (`range`: `24h`/`7d`) |
| `GET` | `/v1/monitor/alerts` | Currently active/firing alerts and recent fire/recovery transitions |
| `GET` | `/v1/schedules` | Lists schedules (optional `service_id`, `kind`) |
| `POST` | `/v1/schedules` | Validates 5-field cron expression, stores, and registers in `gocron` |
| `DELETE` | `/v1/schedules/{id}` | Unregisters and deletes schedule |
| `POST` | `/v1/schedules/{id}/trigger` | Executes schedule immediately as a tracked job |
| `GET` | `/v1/jobs` | Lists jobs (optional `service_id`, `kind`, `limit`); queued deploy/rollback jobs include 1-based FIFO `queue_position` |
| `GET` | `/v1/jobs/config` | Returns active queue configuration (`concurrency`, `timeout_sec`, `max_retries`, `backoff_sec`, `retention_days`, `max_history`) |
| `PUT` | `/v1/jobs/config` | Persists and applies normalized queue configuration with dynamic worker scaling (`1..8`) |
| `GET` | `/v1/jobs/{id}` | Fetches job metadata including `queue_position` when `status` is `queued` |
| `GET` | `/v1/jobs/{id}/logs` | Returns persisted JSONL job output lines |
| `POST` | `/v1/jobs/{id}/retry` | Retries a failed or canceled deploy/rollback or scheduled job |
| `GET` | `/v1/jobs/{id}/stream` | Streams NDJSON job log with replay, dedupe, and heartbeats |
| `POST` | `/v1/jobs/{id}/cancel` | Cancels a `queued` job cleanly (`status: "cancelled"`, `cancelled: true`) without affecting the active deploy or other queued jobs, or cancels a running job process group (`cancelling: true`) |
| `POST` | `/v1/jobs/{id}/restore` | Runs pre-restore safety snapshot (unless `skip_safety_snapshot: true`), verifies SHA-256, decrypts if `.enc`, and restores |
| `POST` | `/v1/jobs/{id}/verify` | Non-destructively downloads artifact, checks SHA-256, tests AES-256-GCM decrypt, and validates gzip stream |
| `POST` | `/v1/backups/runs/{id}/restore` | Alias for `POST /v1/jobs/{id}/restore` |
| `POST` | `/v1/backups/runs/{id}/verify` | Alias for `POST /v1/jobs/{id}/verify` |
| `GET` | `/v1/backups/runs/{id}/download` | Admin+ downloads local backup archive safely with path-traversal confinement |

## Transactional Email (Resend)

| Method | Path | Behavior |
| --- | --- | --- |
| `GET` | `/v1/email/config` | Returns Resend email configuration with masked `api_key` (never plaintext) |
| `PUT` | `/v1/email/config` | Creates or updates Resend config (keeps existing key if blank; encrypts `api_key_enc` via AES-256-GCM + AAD) |
| `POST` | `/v1/email/test` | Validates recipient and sends an immediate live test email via Resend |
| `GET` | `/v1/email/preferences` | Lists per-event workflow toggle settings |
| `PUT` | `/v1/email/preferences` | Updates per-event email delivery preferences |
| `GET` | `/v1/email/logs` | Paginated delivery outbox log (`queued`, `sent`, `failed`, `skipped`) with status, attempts, and sanitized error |
| `POST` | `/v1/email/logs/{id}/retry` | Retries a failed delivery outbox entry |

## Event Bus, Pagination & Additional 1:1 Routes

- **Workspace Event Bus Stream**: `GET /v1/events/stream?org_id=<id>` (viewer+; organization-isolated NDJSON push stream with `15s` heartbeats, bounded subscriber buffers, and guaranteed disconnect cleanup).
- **Host System Logs Access**: `GET /v1/system/logs?service=lightr|caddy` is restricted to platform `owner` only.
- **Additional CRUD & Alias Routes**: `GET`/`PATCH /v1/projects/{id}`, `PATCH /v1/services/{id}`, `GET /v1/domains/{id}`, `GET`/`PATCH /v1/providers/{id}`, `PATCH /v1/schedules/{id}`, `GET`/`POST /v1/backups/schedules`, `DELETE /v1/backups/schedules/{id}`, `GET /v1/backups/runs`, and `org_id` filtering on `GET /v1/jobs`.
- **Uniform Pagination & Sorting**: Collection endpoints (`projects`, `services`, `domains`, `rules`, `envs`, `mounts`, `providers`, `schedules`, `jobs`, `audits`) accept `page`, `limit` (max `200`), `sort` (allowlisted per resource), `order` (`asc`/`desc`), `q`, and `status`, returning a `pagination` object (`total`, `page`, `limit`, `has_more`, `sort`, `order`).
- **Remote Worker Transparent Proxying**: Service lifecycle actions, rollbacks, stats, deploy/job streams, container logs, domain access logs, terminal WebSockets, and database console WebSockets transparently proxy over HTTPS to the owning worker node without buffering.
- **OpenAPI 3.1**: `GET /v1/openapi.json` documents the complete route surface, all 8 live streams, security schemes, pagination parameters, and strict DTO schemas.

## Upgrades, Cleanup & Security Intelligence

- `POST /v1/services/{id}/upgrade/preflight` (developer+) & `POST /v1/services/{id}/upgrade` (admin+): Non-destructive upgrade plan classification and tracked zero-data-loss upgrade job.
- `GET /v1/system/cleanup` (admin+), `PUT /v1/system/cleanup` (owner), & `POST /v1/system/cleanup` (admin+): Inspect reclaimable cache/image/log/disk usage, update retention policy, and run tracked cleanup jobs respecting active build locks.
- `GET`/`PUT`/`DELETE /v1/security/ai` & `POST /v1/security/ai/test` (owner): Platform-level encrypted BYOK AI provider config and SSRF-safe live validation.
- `POST /v1/security/scans` (owner), `GET /v1/security/scans` (admin+), `GET /v1/security/warnings` (admin+), & `PATCH /v1/security/warnings/{id}` (admin+): Run local + optional AI security scans, list severity-ranked warnings, and acknowledge or dismiss findings.

## Release Gating, Manual Updates, and Build History

- Authenticated compatibility handshake returning backend version, capability contract, gate mode, and allow decision.
- Release gate inspection, policy updates, explicit release approval, and release revocation restricted by role.
- Manual update posture inspection and atomic rollback to the retained previous binary.
- Per-service build history listing, prior build activation, build pinning and unpinning, and automatic pruning plus retention count configuration.

## Migration, Structured Backups, and Host Shield

- Fresh-instance migration eligibility check reporting whether initialization or full-instance transfer is permitted, pinned-fingerprint direct transfer reception on uninitialized instances only (rejected on initialized instances), and owner-only workload resume after an aborted transfer.
- Auto-discovered backup catalog across local and optional remote object storage with health flags, dry-run pre-restore compatibility and integrity analyzer, and warning-gated restore execution requiring explicit confirmation for non-blocking warnings while refusing blocking integrity, key, or disk-space errors.
- Platform-owner-only host firewall posture and policy management with critical-port lockout protection and timed deadman auto-rollback, explicit policy confirmation, firewall rule CRUD, manual IP ban and unban management, permanent allowlist and denylist replacement, live listening port exposure inspection, and blocked-packet, rate-limit, and ban telemetry.
- Platform-owner-only repeated-attempt protection settings covering global and per-surface thresholds, progressive cooldown steps, repeat-offender multipliers, subnet grouping, and verified proxy exemptions; active account lockout and source ban inspection showing failure counts, trigger surfaces, attempt timestamps, and remaining durations; one-click manual account unlock and source unban; and host authentication failure ingestion.
- Platform-owner-only full-system backup scheduling and policy management, structured timeline summary with saved count, retention limit, latest and previous backup timestamps, next scheduled run time, total bytes, verification state, trigger source, and pin flag; manual full-system backup triggering; snapshot pin, verify, and safe delete operations; same-server dry-run restore analyzer and warning-gated restore with automatic emergency rollback; and uninitialized fresh-server disaster recovery eligibility, remote object storage auto-discovery, direct upload restore, and remote snapshot restore.
- Pairing-authenticated zero-auto-deploy pre-build gate approving only the exact backend-permitted paired frontend release identifier and returning skip decisions for unapproved candidates; synchronization status inspection; manual signed paired release manifest verification; encrypted frontend deployment trigger hook management with masked reads; single-action lockstep update orchestration; and paired backend plus release gate rollback.
- Platform-owner-only enterprise license inspection via strict status DTO (edition, licensee, active flags, active versus licensed node and seat counts, expiration, grace state, and verification status), signed key activation or rotation, and removal returning cleanly to Community mode; server-side gated endpoints for enterprise identity policies, custom roles, compliance audit exports, encrypted external event drains, white-label branding, and organization quotas; plus non-sensitive boolean entitlement flags inside authentication capabilities and release handshakes.
