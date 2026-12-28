# Changelog

## 1.0.0

Release Date: 2026-12-28
Protocol Compatibility: Revision 1 (unified single-host appliance — static Go engine + bundled Next.js standalone panel)
Channel: `stable` (zero-CI pure `X.Y.Z` release bundle via `scripts/release.sh` + `install.sh`)

### Added
- **Unified Single-Host, Single-Hostname Appliance**: Go `lightr` binary supervises the bundled Next.js standalone server (`127.0.0.1:3000`, `engine/supervisor/panel.go`) with bounded restart backoff (`1s → 10s`) and clean process-group `SIGTERM → SIGKILL` shutdown under a single `lightr.service` unit (zero PM2). Single-hostname Caddy routing forwards `/v1/*`, `/health`, `/healthz`, `/__lightr/callback`, and `/__lightr_preview_cb` to the engine (`127.0.0.1:9090`) and `/*` to the panel (`127.0.0.1:3000`).
- **Keyless Internal Unix Socket & Scoped Public API Keys**: Internal SSR/BFF routes (`/api/engine/[...path]`, `/api/preview/[id]`) communicate over `/run/lightr/internal.sock` (mode `0600`) with zero static `API_KEY` required internally while strictly enforcing user session authentication and org membership. Public `/v1/*` API compatibility is preserved via SHA-256 hashed, scoped, expiring API keys (`005_appliance.sql`: `keys.prefix`, `keys.expires_at`), managed inside **Settings → Security → API Keys** (`panel/src/components/settings/keys.tsx`).
- **First-Run Hostname Setup & Live Running Apps Indicator**: Replaced legacy manual `PANEL_URL`/`API_URL`/`API_KEY` connect screen with a first-run single-hostname setup flow (`panel/src/components/auth/hostname.tsx`, `GET`/`POST /v1/system/hostname`). Removed dead unused `panel/src/components/auth/pair.tsx`. Replaced the topbar engine status pill with a live **Running apps** indicator (`N running`, green dot, linking directly to `/[slug]/projects`).
- **Dedicated Default Database Wildcard Domain (`*.db.*`)**: Added org-scoped Default Database Wildcard Domain config (`GET`/`PUT /v1/domains/database`, `panel/src/components/domains/database.tsx`, new `Database` tab under `/[slug]/domains`). Databases strictly never read or fall back to preview wildcard domains (`*.pre.*`). Enabling external access assigns a permanent strictly 6-char hostname (`<6randc>.<db_base>`, `^[a-z0-9]{6}$`, zero slug). Added full lifecycle controls (`PATCH`/`DELETE /v1/services/{id}/database-domain`): edit subdomain prefix, regenerate 6-char prefix, replace with custom domain, and delete hostname/disable external access immediately.
- **Private Authenticated, No-Index, Auto-Rotating 6-Char Per-Build Previews (`*.pre.*`)**: Strictly 6-char random hostnames (`<6randc>.<preview_base>`, zero project slug) auto-assigned on create, wildcard save (`PUT /v1/preview/domain`), startup reconcile, and `GET /v1/domains?service_id=...`, and automatically rotated on every successful build (`caddy.RotatePreviewDomain`, retiring prior preview URLs immediately). Enforced Caddy `forward_auth` via loopback-only `GET /internal/caddy/preview-auth`, signed cross-domain handshake (`/__lightr_preview_cb?token=...` with `HttpOnly; Secure; SameSite=Lax` cookie), double-layered no-index (`X-Robots-Tag: noindex, nofollow, noarchive, nosnippet` on every response + `/robots.txt` `User-agent: *\nDisallow: /`), and `SAMEORIGIN` preview proxy asset/redirect rewriting (`/api/preview/[id]`).
- **Complete Jobs System & Configuration**: Expanded `schedules.kind` check (`http`, `prune`, `reconcile`, `exec`, `backup`, `state`, `oneoff`), added `next_run_at` enrichment, dynamic queue config persistence and worker scaling (`GET`/`PUT /v1/jobs/config`: `concurrency`, `timeout_sec`, `max_retries`, `backoff_sec`, `retention_days`, `max_history`), persisted log reading (`GET /v1/jobs/{id}/logs`), and retry support (`POST /v1/jobs/{id}/retry`). Upgraded `/[slug]/jobs` with 3 full-width tabs: `Queue & Runs`, `Schedules`, and `Configuration`.
- **Zero-CI Release Packager, Universal `install.sh` & Release Card**: Added `scripts/release.sh` (pure `X.Y.Z` validation, static Linux engine + Next.js standalone tarball, `checksums.txt`, `manifest.json`, `RELEASE_NOTES.md`), idempotent `install.sh` (default `CHANNEL=stable`, Node LTS check/install, SHA-256 verify before touching `/opt/lightr`, atomic symlink flip, zero-data-loss upgrades preserving `/etc/lightr` and `/var/lib/lightr`, single `lightr.service` unit with `RuntimeDirectory=lightr` `0700`), and upgraded `ReleaseCard` under **Settings → System**.
- **Built-In Go L4 Protocol/SNI Database Router**: Replaced legacy `:20000-29999` Docker host port pool and raw IP external URIs with default-port routing (`5432`, `3306`, `6379`, `27017`, `9440`) keeping databases strictly isolated on `lightr_net_<org_id>` with zero shared DB networks and zero direct host port bindings.

### Security & Bug Fixes
- **Preview Proxy Credential Stripping**: Stripped `Authorization`, `Cookie`, `Proxy-Authorization`, `X-Api-Key`, and all `X-Lightr-*` headers in `servicePreviewProxy` before forwarding to untrusted user app containers.
- **Internal Endpoint Hardening**: Blocked `/internal/*` with `404 Not Found` in Caddy headless mode (`panelAddr == ""`) and rejected `X-Forwarded-For`/`X-Forwarded-Proto` headers on `/internal/caddy/ask`.
- **Preview Domain Separation & `refused to connect` Fix**: Removed production custom domain fallback from `WorkloadPreview`, removed `previewFallback` from DB access/router/connection builders, added proxy status probe with clean HTTP error/Retry state, and rewrote HTML/CSS/Next.js/Vite root-relative assets and `localhost`/`127.0.0.1`/container-IP redirects.
- **L4 Router DoS & Cert Hot-Reload Hardening**: Lowered `maxPGStartupLen` to `16 KiB`, tightened handshake read deadline to `5s`, cleared `tlsConn` deadlines after handshake, and added `mtime`-checked hot reload for renewed Caddy TLS certificates in `router/certs.go`.
- **Per-Job Queue Timeout Enforcement**: Enforced `q.GetConfig().TimeoutSec` inside `Queue.execute` with explicit timeout log & exit code `124`.
- **Turbopack Client Bundle Fix**: Removed server-only `getServerEnv` import from browser-imported `panel/src/lib/api/client.ts` and added `/*turbopackIgnore: true*/` to `fs.existsSync` in `env.ts`.
- **Restored `system/manifest.go` Paired Manifest APIs**: Preserved all `PairedManifest`/`SignManifest`/`VerifyManifest`/`EvaluateSyncStatus`/`Channel*`/`Sync*` APIs alongside `ReleaseManifest`/`ParseReleaseManifest`/`VerifyFileSHA256`/`FetchReleaseManifest`.
- **Hygiene & `.gitignore`**: Added `dist/` and `engine/dist/` to `.gitignore`, aligned default channel to `stable` across scripts/engine/panel, removed competitor reference comment from test file, and synced `README.md` + `docs/engine/{overview,api,networking,operations,security,updates,changelog}.md` + `docs/panel/status.md`.

### Upgrade Notes
- In-place upgrades via `install.sh` preserve `/etc/lightr/config.yaml`, `/etc/lightr/master.key`, `/var/lib/lightr/state.db`, and all Docker volumes.
- Forward migration `005_appliance.sql` runs automatically on startup.
- Databases previously relying on a preview wildcard domain must configure a dedicated **Default Database Wildcard Domain** under **Domains → Database** (or attach a custom domain).

## 1.1.2-test

Release Date: 2026-12-28
Protocol Compatibility: Revision 1 (paired `engine/` + `panel/` 1.1.2 test patch release)
Channel: `test` (fixes — non-root Postgres/pgvector healthchecks & role verification, writable buildx env under hardened systemd)

### Fixes
- **PostgreSQL & pgvector Non-Root Healthchecks & Role Verification**: Replaced bare `pg_isready` (which probed as OS user `root`, logging `FATAL: role "root" does not exist`) with explicit `pg_isready -U <user> -d <db>` via `docker.DBHealthcheck`, added idempotent post-start `ensurePostgresReady` (`docker.EnsurePostgresRoleCmd` using `psql` `format(...) \gexec` and env-bound passwords), and normalized backup/restore credentials via `docker.NormalizeDBCreds`.
- **Writable Build Environment Under Hardened Systemd**: Added `build.EnsureWritableBuildEnv` (called by `MinimalHostEnv` and `runCmd`) redirecting `DOCKER_CONFIG`, `HOME`, `XDG_CONFIG_HOME`, and `XDG_CACHE_HOME` to a writable directory under `/var/lib/lightr/builds/.state` (or temp dir) when `/root/.docker` is read-only under `ProtectSystem=strict` / `ProtectHome=yes`.
- **Deduplicated Build Error Logging**: Removed duplicate `stderr` emissions in `makeDeployFunc` so failures emit once via `[stage:error]`.

## 1.1.1-test

Release Date: 2026-12-28
Protocol Compatibility: Revision 1 (paired `engine/` + `panel/` 1.1.1 test patch release)
Channel: `test` (fixes — unconstrained containers, strict FIFO deploy queue, DB role/credential parity, and project deploy/start/logs lifecycle)

### Fixes and Improvements
- **Container Boot, TLS, URIs & Auto-Deploy**: Switched database persistence to writable Docker named volumes (`lightr_vol_<service_id>`), kept rootfs writable with `DAC_READ_SEARCH`, passed `--requirepass` + `REDIS_PASSWORD` for Redis/Valkey, removed `sslip.io` and raw-IP URI fallbacks, fixed Caddy ACME issuer/challenge routing, and surfaced `tls_error` on domain sync failures.
- **Unconstrained Containers & Strict FIFO Deploy Queue**: Removed default `512 MiB` / `1 CPU` / `256 PIDs` Docker `HostConfig` limits and UI fields, replaced per-service superseding queues with a persistent single-worker SQLite FIFO queue (`concurrency = 1`) with restart recovery (`ReconcileJobsOnRestart` + `Queue.Recover`), exposed `queue_position` and queued cancellation, and surfaced `Queued (#N)` / `On hold` badges across `panel/`.
- **Database Credential & Role Parity**: Added `NormalizeDBCreds` (rejecting `"root"` for PostgreSQL/pgvector and defaulting strictly to `"postgres"`), synced `DBInitEnv`, `ExtractDBCredsFromEnv`, `buildDBConnection`, `serviceQuery`, `serviceConsole`, and `upgrade.go`, and added `FormatDBAuthError` with attempted `username`/`database` diagnostics.
- **Project Deploy, Start & Build Logs**: Added `/v1/projects/{id}/{deploy,start,stop,restart,logs}` aliases, auto-enqueued initial builds on `Start` when no container exists (or explicit `400` if unconfigured), guaranteed persisted `[stage:*]`/`[stage:queue]`/`[stage:error]` log lines, and updated `LogsPanel` to automatically display `Build job` logs with `Retry deploy` when no container exists or a build fails.

## 1.1.0-test

Release Date: 2026-12-28
Protocol Compatibility: Revision 1 (paired `engine/` + `panel/` 1.1.0 test pre-release)
Channel: `test` (both-sides feature milestone — flat org-scoped Projects, isolation, unified 8-engine DB registry, dual Internal/External URIs, and full-width workspace tabs)

### Major Changes
- **Flat Org-Scoped Projects (`004_org_scoped_resources.sql`)**: Removed the intermediate project-folder layer across `engine/` and `panel/`. `services` and `envs` attach directly to `org_id` (41 → **40 normalized tables**), Docker isolation uses `lightr_net_<org_id>`, obsolete `/v1/projects*` endpoints are removed, and `panel/` promotes Workloads into **Projects** (`/[slug]/projects`, `/[slug]/projects/new`, `/[slug]/projects/[id]`) with clean redirects from `/[slug]/workloads*`.
- **Container Isolation, PG 19 Boot Permissions & Managed External TCP Pool**: Added `DBMinimalCaps` (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID`, `SETUID`) while keeping `CapDrop: ["ALL"]`, excluded databases from `lightr-edge`, added managed `20000-29999` external TCP port allocation, honest container state mapping (`crashloop`, `restarting`, `failed`, `running`, `stopped`), and `POST /v1/domains/{id}/tls/retry`.
- **Unified 8-Engine Database Registry & Dual Connection Strings**: Consolidated `postgres`, `pgvector`, `mysql`, `mariadb`, `redis`, `valkey`, `mongo`, and `clickhouse` defaults and metadata into one `dbEngines` registry, added container-env fallback credential extraction (`ExtractDBCredsFromEnv`), returned structured `connection` objects on `GET /v1/services/{id}` and `/connection` with URL-encoded internal (no forced TLS) and external (domain or IP fallback) native URIs, and routed `POST /v1/services/{id}/query` through `buildDBConnection` across all SQL and database engines.
- **Full-Width Workspace Tabs, Fail-Closed WS Tickets & Detached Builds**: Removed the boxed pill tab variant in favor of one full-width bottom-bordered underline strip across all tabbed pages, added fail-closed WebSocket ticket exchange in `/api/ws`, fixed single-timestamp log parsing and reconnect deduplication, detached build jobs from HTTP request cancellation, and added builder preflight checks.
- **README & Documentation Sync**: Fixed broken `docs/setup/guide.md` link in `README.md` and synced `README.md`, `docs/engine/*`, and `docs/panel/status.md` to `1.1.0` / `40` tables.

## 1.0.1-test

Release Date: 2026-12-27
Channel: `test` (patch bump — `panel/` responsive layout and `docs/panel/status.md` only)

### Improvements and Optimizations
- Wrapped org shell `<main>` children in one authoritative centered container (`max-w-[1200px]`) across all org routes with zero competing per-page width caps.
- Moved sidebar rail/drawer breakpoint to `lg` (`>=1024px`) so mobile and tablet use the off-canvas slide-over drawer with auto-close on navigation and pinned footer.
- Tightened topbar responsiveness (`360px+`), made horizontal `TabsList` bars scroll smoothly, added `overscroll-x-contain` on tables, collapsed fixed 2-column grids to single-column on phones, viewport-clamped overlays (`Dialog`, `Sheet`, `DropdownMenu`, `Select`, `Tooltip`), and made terminal/log views viewport-aware.
- Synced `docs/panel/status.md` with the centered container and responsive standards.

## 1.0.0-beta

Release Date: 2026-12-27
Protocol Compatibility: Revision 1 (paired `engine/` + `panel/` 1.0.0 release candidate)
Channel: `beta` (promoted from `test`; pre-release only — production installs accept only `v1.0.0` with `"channel": "light"`)

### New Capabilities
- **First Synchronized 1.0.0 Beta Release (`engine/` + `panel/`)**: Both-sides major milestone bumping root `VERSION`, `engine/VERSION`, and `panel/VERSION` in exact parity to `1.0.0`.
- **Resend Transactional Email Subsystem**: Added normalized SQLite tables (`email_configs`, `email_preferences`, `email_logs`), Go HTTP API driver (`engine/email/`), encrypted API key storage (HKDF + AES-256-GCM AAD), masked config reads, live test send, bounded async retry outbox, per-event workflow toggles, automatic hooks across team invites/role changes/removals/auth/deploys/backups/TLS/firewall, and dedicated panel configuration and delivery log UI.
- **Live Official Database Version Catalog**: Added cached Docker Hub tag resolver (`engine/docker/dbtags.go`, `GET /v1/databases/versions`) defaulting to current non-Alpine releases (PostgreSQL `19`, pgvector `pg19`, MySQL `9.7`, MariaDB `12.3`, Redis `8`, Valkey `9.2`, MongoDB `9.0`, ClickHouse `26`), custom tag override, automatic blank-field credential generation, and PostgreSQL/pgvector 18+ `/var/lib/postgresql` volume path handling (`/var/lib/postgresql/data` for `<= 17`).
- **Inline Automatic DNS, CNAME & RFC 8659 CAA Verification**: Upgraded `engine/dns/verify.go` with exact required record tables, server target IPs, wildcard checks, and automatic inline verification across Domains, Rules, Wildcard Preview, and Workload/Database domain tabs.
- **Per-Resource Metrics, Bounded Query Console & Archive Download**: Added `GET /v1/services/{id}/metrics`, `POST /v1/services/{id}/query`, `GET /v1/services/{id}/connection`, `PATCH /v1/services/{id}/access` (default-off external DB TCP access), and `GET /v1/backups/runs/{id}/download`.
- **Decoupled Next.js 16 Panel**: Complete org-scoped workspace (`/[slug]/*`) with uniform full-width layout (`shell.tsx` `<main>`), permanent sidebar navigation, unified Settings tabs, HugeIcons only, bundled local brand SVG logos under `panel/public/logos/`, user avatar and org logo uploads (`002_avatars.sql`), connected Git repository/branch pickers, cohesive database and workload workspaces, `@xterm/xterm` terminal, dark log viewer, and server-side `/api/engine/[...path]` + `/api/ws` proxy boundaries.

### Improvements and Optimizations
- Fixed proxy timeouts (`300s`), buffered request body forwarding with exact `Content-Length`, persistent HTTP connection reuse, and actionable non-JSON error propagation in `/api/engine/[...path]`.
- Standardized full-width page geometry across every org route, form, and Settings tab by removing all page-level `max-w-*` and `mx-auto` caps.
- Updated `README.md` and `docs/` to reflect exact `engine/` paths, **41** normalized SQLite tables, implemented `panel/` status, and the `test → beta → rc → light` promotion flow.

### Security Hardening
- Kept `API_KEY`, `API_URL`, and `PANEL_URL` strictly server-side behind `/api/engine/[...path]` and short-lived WebSocket tickets (`POST /v1/auth/ws-ticket`).
- Encrypted Resend API keys with HKDF + AES-256-GCM AAD, redacted secrets from logs and responses, enforced non-shell-interpolated env-var password passing for `POST /v1/services/{id}/query`, confined backup archive downloads to `BackupsDir()`, and kept database external TCP access disabled by default.

### Bug Fixes
- Fixed database auto-deploy on creation and auto-deploy on `start` when no container exists yet.
- Fixed blank database title fallbacks on detail pages and removed raw `"Failed to fetch"` errors across mutations.
- Cleaned up stale `install/` path references and outdated table counts across documentation.

### Schema, Migration, or Upgrade Notes
- Applies `002_avatars.sql` (`orgs.logo_url`, `users.avatar_url`) and `003_email.sql` (`email_configs`, `email_preferences`, `email_logs`), bringing the schema from 38 to **41 normalized application tables**.
- Existing `0.3.x` remote engine binaries must be upgraded to `1.0.0` to serve `/v1/databases/versions`, `/v1/services/{id}/connection`, `/v1/services/{id}/access`, `/v1/services/{id}/metrics`, `/v1/services/{id}/query`, `/v1/backups/runs/{id}/download`, and `/v1/email/*`.

## 0.1.1

Release Date: 2026-12-27
Protocol Compatibility: Revision 1 (initial baseline release pair)

### New Capabilities
- Initial tagged baseline release `0.1.1` tracking paired version control across the backend control engine and reserved frontend workspace.
- Includes all implemented core runtime, security, backup, recovery, live migration, repeated-attempt protection, lockstep release orchestration, manifest-embedded notes, and dual-license open-core enterprise licensing capabilities.

### Improvements and Optimizations
- Added dedicated version files and documented `MAJOR.MINOR.PATCH` rules separating patch tweaks, single-side major updates, and both-sides major updates.

### Security Hardening
- Preserved static zero-CGo build verification, strict signature checking, encrypted secret storage, and ignored local deployment scripts.

### Bug Fixes
- None; initial tagged baseline snapshot.

### Schema, Migration, or Upgrade Notes
- Initializes from the canonical 38-table baseline schema with write-ahead logging and enforced foreign keys.

## 1.20.0

Release Date: 2026-12-27
Protocol Compatibility: Revision 1 (paired lockstep control contract with entitlement flags)

### New Capabilities
- Open-core dual-license separation dividing the permanently free core engine from isolated commercial enterprise extensions.
- Offline cryptographic enterprise license engine verifying signed payloads with encrypted at-rest storage, strict status DTO projection, configurable 14-day grace period, non-destructive expiry downgrade, and optional fail-open revocation checking.
- Server-side enterprise feature gates covering enterprise identity policies, granular custom roles, multi-node cluster orchestration with licensed node caps, compliance audit exports, encrypted external event drains, white-label branding, and organization resource quotas.
- Platform-owner license management endpoints plus non-sensitive boolean entitlement flags inside authentication capabilities and release handshakes.

### Improvements and Optimizations
- Kept all single-server core workflows, standard authentication, passkeys, two-factor authentication, default roles, built-in audits, backups, and security defenses completely unrestricted in Community mode.
- Added real-time event emissions, configurable alerts, and immutable audit entries for license lifecycle and tamper-rejection events.

### Security Hardening
- Embedded strictly the public license verification key while keeping signing keys outside the repository.
- Rejected forged, unsigned, malformed, or tampered license payloads immediately without altering running workloads.
- Encrypted stored license keys and external event drain settings at rest with domain-bound associated data and stripped raw keys from all read responses.

### Bug Fixes
- Ensured expired licenses gracefully pause only enterprise features after the grace period while keeping running applications, databases, and backups online.

### Schema, Migration, or Upgrade Notes
- No database schema change; existing deployments default cleanly to Community mode with zero license key required.
- Configure the embedded public verification key before issuing or activating commercial enterprise license keys.

## 1.19.0

Release Date: 2026-12-27
Protocol Compatibility: Revision 1 (paired lockstep control contract)

### New Capabilities
- Unified signed paired release manifest binding backend version, protocol revision, binary integrity metadata, paired frontend release identifier, and embedded structured release notes.
- Pairing-authenticated zero-auto-deploy frontend pre-build gate approving only exact matches to the backend-permitted paired release and skipping unapproved candidates.
- Single-action lockstep update orchestration executing manifest verification, pre-update safety snapshot, backend-first upgrade, integrity verification, release gate unlock, transition window syncing, optional encrypted deploy hook dispatch, and paired rollback.
- Structured changelog section extraction wired into automated multi-architecture release publishing and manual update inspection responses.
- Full-system passphrase-wrapped backup engine with cron scheduling, timeline summary tracking, verify-before-prune retention, same-server emergency rollback, and uninitialized fresh-server disaster recovery.
- Dual-layer repeated-attempt brute-force protection across password login, two-factor verification, recovery codes, invites, key validation, migration keys, and host login failures.

### Improvements and Optimizations
- Consolidated pre-release incremental database definitions into a single canonical baseline covering 38 normalized relational tables with forward-compatible sequential migration loading.
- Upgraded standalone installer to a single-prompt controlling-terminal flow with live unbuffered output, non-interactive package handling, lock waiting, low-memory swap allocation, and minimal pairing output.
- Separated backend control engine, reserved frontend workspace, standalone release setup, and mirrored living documentation cleanly.
- Reduced cold database bootstrap time by removing redundant historical schema rebuild stages.

### Security Hardening
- Bound structured release notes directly under the manifest cryptographic signature so any post-signing edit invalidates verification.
- Enforced strict outbound transport checks, encrypted storage, and masked read responses on optional frontend deployment trigger hooks.
- Enforced mandatory checksum and detached signature verification before installing or executing any downloaded release binary.
- Enforced neutral non-enumerating throttling responses, progressive temporary account cooldowns, subnet-based ban escalation, and permanent allowlist immunity.
- Stripped internal signatures, paths, credentials, and raw secrets from update inspection and resource response DTOs.

### Bug Fixes
- Added full-system backup and restore job kinds to the jobs kind constraint so API-triggered full-system backup and restore jobs persist cleanly.
- Preserved active operator sessions gracefully during the lockstep transition window instead of terminating handshakes while a frontend rebuild finishes.
- Verified trailing stream integrity during full-instance migration bundle extraction to reject corrupted archive tails cleanly.

### Schema, Migration, or Upgrade Notes
- Canonical baseline initializes 38 normalized relational tables with write-ahead logging, enforced foreign keys, and zero integrity warnings.
- Existing deployments require explicit manual upgrade approval and must configure the release verification public key before performing signed lockstep updates.
- Updates remain strictly manual-only; verify the embedded release summary and compatibility status prior to executing a lockstep upgrade.

## 1.18.0

Added automated official multi-architecture release publishing for `lightr-labs/lightr`, paired manifest signing CLI support, and upgraded the standalone installer to a single-prompt, live-streaming, stall-proof flow:

- **Official Release Pipeline**: Automated release workflow triggered on version tags builds reproducible static zero-CGo binaries for `amd64` and `arm64`, generates checksums, detached cryptographic signatures, and signed paired release manifests, and publishes all assets together with the standalone installer.
- **Manifest Signing Command**: Added built-in release signing support using the configured signing key secret to produce detached binary signatures and signed paired release manifests.
- **Single-Prompt Live Installer**: Fetches official release assets directly without unauthenticated API calls, verifies checksums and detached cryptographic signatures before execution, prompts strictly for the allowed frontend origin from the controlling terminal, validates clean origin format, auto-detects server public address, streams every provisioning command live with non-interactive package handling, lock waiting, low-memory swap allocation, cleanup traps, and health checks, and prints only the minimal pairing summary.

## 1.17.0

Added synchronized lockstep release orchestration, signed paired release manifests, zero-auto-deploy frontend pre-build gating, encrypted deployment hook triggering, transition window handling, and paired rollback:

- **Signed Paired Manifest Contract**: Added deterministic signed release manifests cryptographically binding backend version, protocol revision, binary integrity metadata, and exact paired frontend release identifier, plus manual-only synchronization status reporting.
- **Zero-Auto-Deploy Pre-Build Gate**: Added pairing-authenticated pre-build gate evaluation approving only exact matches to the backend-permitted paired release identifier and skipping all ordinary unapproved builds, paired with a reusable fail-closed build gate helper script.
- **Lockstep Orchestrator and Paired Rollback**: Added encrypted, outbound-guarded, masked deployment trigger hook management and a single tracked lockstep update job executing manifest verification, safety snapshot, signed backend upgrade, health check, gate unlock, transition window syncing, optional hook dispatch, live event streaming, and clean rollback of both backend state and release gate.

## 1.16.0

Pre-release repository organization, installer separation, canonical SQL baseline consolidation, and verification gate pass:

- **Clean Top-Level Structure**: Reorganized repository into clean single-word top-level folders separating the backend control engine, decoupled frontend workspace, standalone release installer and packager, and mirrored documentation. Updated module naming and internal imports atomically with zero broken references.
- **Minimal Separated Installer**: Separated standalone server installation and release bundle generation from development source, required checksum verification on downloaded artifacts, reduced prompts strictly to frontend UI origin, backend API hostname, and certificate contact email, and simplified final output strictly to the pairing connection block.
- **Canonical Baseline Schema**: Consolidated all pre-release incremental SQL definitions into one clean baseline containing 38 normalized relational tables, all indexes, check constraints (including full-system backup and restore job kinds), foreign-key cascade and restrict rules, and local node seeding. Replaced migration runner boilerplate with a clean forward-compatible embedded provider.
- **Verification Gate**: Added consolidated baseline, foreign-key cascade and restrict, real full-system backup API job persistence, and DTO hygiene checks covering all security, model, and workflow layers.

## 1.15.0

Added end-to-end full-system atomic backup and disaster recovery with zero-knowledge passphrase key wrapping, cron scheduling, timeline tracking, verify-before-prune FIFO retention, same-server automatic rollback, and fresh-server recovery:

- **Zero-Knowledge Full-System Backup Engine**: Captures consistent online database snapshots, service state, mounts, volumes, certificates, settings, and policies inside a self-describing streaming authenticated archive wrapped via memory-hard passphrase key derivation under the global concurrency semaphore, with header-only inspection and full chunk plus digest verification.
- **Cron Scheduling, Timeline, and FIFO Retention**: Added platform-owner schedule policy management with validated cron expressions and timezones, next-run calculation, chronological timeline summary metrics, manual triggers, pin and unpin immunity, verify-before-prune oldest-first deletion, protection for the last remaining verified backup, and safe metadata retention when remote deletion fails.
- **Same-Server Rollback and Fresh-Server Disaster Recovery**: Added dry-run pre-restore analysis with confirmation warnings, mandatory local emergency safety snapshots, database integrity and foreign-key checks, automatic rollback on mid-restore failure, and strictly uninitialized fresh-server recovery supporting both direct uploads and temporary remote storage discovery with DNS cutover reporting.

## 1.14.0

Added dedicated dual-layer repeated-attempt brute-force protection with progressive account cooldowns, persistent bounded tracking, firewall subnet escalation, neutral throttling responses, and platform-owner controls:

- **Dual-Layer Persistent Tracking**: Added coordinated tracking by source network (with configurable IPv6 subnet prefix grouping) and case-insensitive target account across password login, two-factor verification, recovery code redemption, invite redemption, API key validation, migration key verification, and host login failure ingestion, with bounded eviction and restart persistence.
- **Progressive Cooldowns, Neutral Responses, and Recovery**: Default-on thresholds enforce temporary progressive account cooldowns instead of permanent lockouts, escalate abusive sources into expiring firewall ban rules (honoring allowlists and verified edge proxy ranges), emit neutral rate-limit responses with retry timing headers, reset consecutive counters on verified login, and clear cooldowns on single-prompt login and local emergency recovery commands.
- **Owner Controls, Events, and Notifications**: Added platform-owner endpoints for reading and updating protection policies and per-surface toggles, inspecting active account lockouts and banned sources, manually unlocking accounts and unbanning sources, ingesting host login failures, emitting real-time security events, dispatching security notifications, and auditing changes.

## 1.13.0

Added full-instance fresh-destination live migration, structured backup discovery and warning-gated restore analysis, and platform-owner host network firewall, brute-force jail, deadman rollback, and port exposure controls:

- **Full-Instance Live Migration**: Added ephemeral pinned-fingerprint direct transport, single-use encoded migration keys, strict fresh-destination enforcement, architecture and disk preflight validation, checksum-verified staged bundle export and atomic restore, acknowledgment-driven listener teardown, CLI export and serve support, eligibility status reporting, and aborted-transfer workload resume.
- **Structured Backup Catalog and Analyzer**: Added deterministic scope, entity, engine, timestamp, and encryption-aware archive naming with sidecar integrity manifests, automatic local and remote storage discovery flagging malformed, incomplete, orphaned, unencrypted, and external items, dry-run pre-restore compatibility analysis separating blocking errors from warnings, and explicit warning confirmation gating on restore.
- **Host Network Shield**: Added default-deny host firewall policy management preserving container bridge forwarding, SYN flood, connection-rate, ICMP, and invalid-packet protections, rule CRUD, escalating brute-force auto-ban jail tied to failed authentication attempts, permanent allowlist immunity and denylist controls, critical-port lockout checks, timed deadman automatic rollback with explicit confirmation, live listening port exposure inspection, real-time event emission, telemetry counters, platform-owner authorization gating, and emergency CLI recovery commands.

## 1.12.0

Added backend-gated frontend release control, manual-only update posture and rollback, and inside-app build version control with retained switching:

- **Backend-Gated Frontend Releases**: Safe default allowlist denies unapproved or newer-than-backend releases. Added authenticated handshake, platform-owner gate policy management, explicit approve and revoke actions, upgrade-required request lock middleware blocking partial mutations, webhook and deploy trigger gating, and release check step in generated workflows.
- **Manual-Only Update and Rollback**: Disabled automatic update behavior strictly; added local update posture inspection and atomic rollback to the retained previous binary.
- **Inside-App Build Version Control**: Added versioned build history inspection with active and pinned flags, on-demand activation of retained earlier builds, pin and unpin protection, and per-service automatic pruning and retention controls.

## 1.11.0

Added universal zero-data-loss auto-migrating upgrade engine, automated build cache & disk-watermark cleanup controls, and platform-level BYOK AI security & version audit engine (38 application tables via migration `009.sql`):

- **Zero-Data-Loss Upgrade Engine (`docker/upgrade.go`, `api/upgrade.go`)**: Added `POST /v1/services/{id}/upgrade/preflight` and `POST /v1/services/{id}/upgrade` supporting compatible minor/app/compose upgrades (snapshot, zero-downtime replace, auto-rollback) and 5-step transactional major database version bumps (verified logical dump, isolated volume + candidate container without live alias, readiness wait, real `backup.BuildRestoreCommand` restore + verification, atomic `SwapAlias` cutover, timed volume quarantine, and full rollback leaving source DB untouched on any failure).
- **Automated Build Cache & Disk Cleanup (`build/limit.go`, `system/janitor.go`, `api/system.go`, `api/services.go`)**: Added configurable global `CachePolicy` settings (`build_cache_max_mb`, `build_cache_max_age_hours`, `build_image_retention`, `build_dir_max_age_hours`, `disk_watermark_pct`, `quarantine_hours`, `log_retention_days`, `log_max_mb`), active build semaphore lock checks (`Semaphore.IsActive`), post-deploy safe BuildKit cache pruning, expired quarantined volume cleanup, and `GET`/`PUT`/`POST /v1/system/cleanup`.
- **Platform BYOK AI Security Engine (`core/migrations/009.sql`, `core/scans.go`, `audit/`, `api/security.go`)**: Added normalized `scans` and `warnings` tables, platform-owner-only encrypted BYOK AI provider config (`/v1/security/ai`, `secret=1` AES-256-GCM at rest with SSRF validation and opt-in `allow_local` for local inference), always-safe local deterministic security/version scanner (EOL DB versions, plaintext/leaked `sk-`/`ghp_`/`AKIA` secrets, missing HTTPS/expiring TLS, external unencrypted DBs, missing limits), strict outbound secret redaction (`SanitizeJSON`), structured AI warning generation, warning acknowledge/dismiss workflow, EventBus push updates, and notifications.

## 1.10.0

Completed 1:1 API surface, organization-scoped real-time event bus, all 8 live streaming connections, uniform pagination contracts, remote worker transparent forwarding, and full self-hosted OpenAPI 3.1 spec (36 tables unchanged):

- **Organization-Scoped Event Bus (`api/events.go`)**: Added lock-safe bounded in-memory `EventBus` strictly isolated by `org_id`, dropping slow consumers cleanly without blocking publishers, guaranteeing unsubscribe cleanup on disconnect, and exposing `GET /v1/events/stream`. Wired typed event publishing across services, jobs, backups, schedules, domains, Docker container events, and cluster nodes (using `atomic.Pointer` in `cmd/main.go`).
- **All 8 Live Streams Parity (`jobs/runner.go`, `jobs/queue.go`, `docker/logs.go`, `docker/exec.go`, `system/logs.go`, `system/metrics.go`)**: Added per-stage `duration_ms` timing and secret redaction on job streams, seamless zero-downtime `container_switched` handoff in `StreamServiceLogs`, `net` throughput rates and org-scoped telemetry filtering on `GET /v1/system/stream`, WebSocket terminal resize (`{"type":"resize","cols":N,"rows":M}`) and idle timeout (`ExecIdleTimeout`), remote worker transparent forwarding across `serviceConsole`, `serviceStats`, `serviceAction`, `rollbackService`, `domainLogs`, `streamJob`, and `cancelJob`, and owner-only gating with heartbeats and redaction on `GET /v1/system/logs`.
- **API Gaps & Uniform Contracts (`api/page.go`, `api/*.go`, `api/public.go`)**: Added `GET`/`PATCH /v1/projects/{id}`, `PATCH /v1/services/{id}`, `GET /v1/domains/{id}`, `GET`/`PATCH /v1/providers/{id}`, `PATCH /v1/schedules/{id}`, `/v1/backups/schedules` & `/v1/backups/runs` aliases, `org_id` job listing, uniform `pagination` metadata (`total`, `page`, `limit`, `has_more`, `sort`, `order`), strict `toJobDTO` responses on restore/verify/backup, and a complete OpenAPI 3.1 specification at `GET /v1/openapi.json`.

## 1.9.0

Batch 3 final High, Medium, and operational Low hardening across container isolation, sandboxing, WebSocket/CSRF locking, secret redaction, SSRF/SMTP/storage/DNS/cluster security, concurrency safety, systemd sandboxing, and bundle checksum verification (36 tables unchanged):

- **Container, Sandbox & Decompression Hardening (`docker/`, `files/`, `backup/verify.go`)**: Replaced bind denylist with canonical symlink-resolved allowlist (`BindRoots`, `ValidateBindsWithRoots`), added `CapDrop: ["ALL"]`, invoked `ValidateInternalSpec` at creation, fixed `SwapAlias` attach-before-detach order, prevented closed-channel event watcher spin, validated webhook image tags/digests, switched `RegistryAuth` to standard base64 and `RunOneOff` to `stdcopy.StdCopy`, URL-encoded DB connection strings with TLS awareness (`DBConnURLTLS`), checked DB TLS cert expiry with atomic writes, bounded gzip decompression across image uploads, tar extraction, and backup verification, hardened `files.Sandbox` with `O_NOFOLLOW`, regular-file read caps, root-delete blocks, and `0o777` mode masks, and routed `.htaccess` through `Sandbox.Write`.
- **WebSocket CSWSH, CSRF & Zero Secret Leakage (`docker/exec.go`, `api/auth.go`, `crypto/redact.go`, `build/`, `git/clone.go`, `cmd/main.go`)**: Locked exec/console WebSockets to exact frontend `Origin` patterns, added CSRF `Origin` enforcement on cookie-authenticated mutating requests, introduced live `crypto.Redactor` scrubbing secrets/URL-encoded variants/64-char hex tokens, moved builder args and Git HTTPS credentials off argv/URLs (`GIT_ASKPASS` `0700` script, child process env), added process-group cancellation (`Setpgid`), fixed `static.go` Caddyfile base64 decoding, and replaced `reset-password --password` with `--password-stdin`.
- **SSRF, Notify, Storage, Backup, Blueprint, DNS & Cluster (`crypto/ssrf.go`, `notify/`, `backup/`, `git/repos.go`, `blueprint/`, `dns/`, `cluster/`)**: Upgraded SSRF guard to `netip` with IPv6 zone-ID stripping, IPv4-mapped unmapping, reserved/transition CIDR blocks, userinfo rejection, and `SafeCheckRedirect`; enforced HTTPS-only webhooks with no redirects, TLS/STARTTLS SMTP with `SafeControl` + `mail.ParseAddress` + CRLF stripping, and Telegram token redaction; disabled ambient AWS creds fallback, enforced S3 prefix/key containment and download caps, parameterized `VACUUM INTO ?`, required SHA-256 on restore, encrypted/cleaned pre-restore snapshots, and prevented deleting DB rows on failed remote prune; blocked YAML aliases/bombs in blueprints; enforced RFC 8659 CAA tag parsing and SSRF-safe TLS probing; locked cluster proxying to HTTPS with header stripping and SSH provisioning to pinned `host_key_sha256` fingerprints.
- **Proxy, Config, Concurrency & Reliability (`caddy/`, `api/`, `config/`, `jobs/`, `cron/`, `system/`, `monitor/`)**: Enforced loopback Caddy admin listen, strict hostnames, non-`/0` `trusted_proxies` CIDRs, fail-closed `rate_limit`, serialized `Sync`/`DriftCheck`, atomic cert writes with orphan cleanup, loopback-only `X-Forwarded-*` trust on `previewAuth`, rate-limited `/v1/preview/ask`, bounded rate-limiter buckets, `http.MaxBytesReader` on webhooks, atomic `WithImmediateTx` last-owner guards, strict `config.Validate`, race-free `jobs.Runner`/`Queue` returning shallow copies with mutex-free cancellation and log-path confinement, cron timezone validation + manual overlap locks, unlimited active-job lookup + 1h grace in `Janitor`, replica bridge IP refresh in `Reconciler`, access-log rotation tailing, and map eviction/underflow guards in `monitor` and `cluster.Heartbeat`.
- **Systemd & Bundle Integrity (`deploy/lightr.service`, `scripts/install.sh`, `scripts/bundle.sh`)**: Added strict systemd sandboxing directives (`UMask=0077`, `ProtectSystem=strict`, `ReadWritePaths`, `NoNewPrivileges`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, `ProtectKernel*`, `RestrictRealtime`, `RestrictSUIDSGID`, `LockPersonality`, `OOMScoreAdjust=-300`), HTTPS/TLS 1.2+ installer curls with `umask 077` swap creation, `VERSION` validation, and SHA-256 payload verification in `.run` bundles.

## 1.8.2

Batch 2 relational normalization (21 → 36 application tables), strict response DTOs, HKDF subkey separation, chunked streaming backup encryption, and auth cryptography hardening:

- **36-Table Normalized Schema (`core/migrations/008.sql`, `core/migrate.go`, `core/*.go`)**: Atomic `BEGIN IMMEDIATE` migration with lossless JSON backfill, in-tx version recording, and `PRAGMA foreign_key_check` before commit. Replaced JSON/overloaded blobs (`recovery_hashes_json`, `transports`, `invite:*`/`login:*` in `settings`, `events_json`, `spec_json`, `replicas_json`, `dns_json`, `caddy_json`) with 15 dedicated relational tables (`user_recovery_codes`, `passkey_transports`, `auth_tokens`, `provider_events`, `service_apps`, `service_databases`, `service_composes`, `service_previews`, `service_thresholds`, `service_replicas`, `service_dependencies`, `service_labels`, `service_list_items`, `domain_dns_checks`, `domain_dns_records`), renamed `auths` → `auth_providers`, added `users.totp_last_step` and `settings.secret`, fixed `CreateUser` persisting `password_enabled`, and updated `UpdateDomain` to preserve existing `cert_enc`/`key_enc`.
- **Strict API DTOs, Reveal Audits & Hardened Move/Clone/Import (`api/dto.go`, `api/clone.go`, `api/move.go`, `system/import.go`)**: Stripped DB passwords, hook hashes, `spec_json`, `replicas_json`, `host_path`, `log_path`, `secret=1` settings, and embedded Caddy DNS API tokens from API responses; added reveal audit logging and sanitized 5xx errors; hardened `clone` (fail-closed re-encryption, `WithImmediateTx`), `move` (destination-org provider remap validation, schedule/domain DNS provider audits, child preview move, safe network rewiring), and `system.Import` (setting allowlist, fail-closed encryption).
- **HKDF Subkeys, Key Hygiene & Streaming Backup Encryption (`crypto/hkdf.go`, `crypto/aes.go`, `crypto/stream.go`, `crypto/rekey.go`, `backup/dump.go`)**: Derived distinct 32-byte HKDF-SHA256 subkeys for DB, backup, preview cookie, and preview ticket domains; rejected symlinks and non-`0600` key files; added strict AAD validation and `ErrDoubleEncrypt`; updated `Rekey` for all 36 tables with `O_CREATE|O_EXCL|O_NOFOLLOW`; replaced whole-file backup encryption with 64 KiB chunked streaming AES-256-GCM (`LENC` header, per-chunk nonce/sequence/final-flag authentication).
- **Auth Cryptography & Memory Guards (`auth/password.go`, `auth/totp.go`, `auth/webauthn.go`, `auth/invites.go`, `auth/bridge.go`)**: Bounded Argon2id concurrency semaphore (`3`), strict PHC validation + `1024`-byte cap, TOTP `totp_last_step` replay lock + re-auth before resetting active 2FA + 80-bit atomic recovery codes, WebAuthn `UV` + `AT`/COSE ES256/RS256≥2048 binding + HTTPS RP + monotonic SQL `sign_count`, `auth_tokens` pre-validated atomic consumption with role ceilings and no blank-identity owner fallback, and `10,000`-entry caps on OAuth state, WebAuthn challenge, and preview ticket maps.

## 1.8.1

Batch 1 Critical security remediation across authentication, authorization, builders, backups, Git, mounts, Compose, Caddy, key rotation, and self-update (21 tables unchanged):

- **Auth, OIDC & Key Ceilings (`auth/oauth.go`, `auth/invites.go`, `api/sso.go`, `api/users.go`, `api/auth.go`, `api/orgs.go`)**: Removed unauthenticated `link_user_id` hijacking in favor of session-bound `POST /v1/auth/oauth/{kind}/link`; enforced verified password or matching active session for existing-account invite redemption and exact invite email binding; implemented full stdlib OIDC `id_token` verification against discovered JWKS (RS/ES/EdDSA, `iss`/`aud`/`exp`/`iat`/`nonce`, `userinfo.sub == id_token.sub`); enforced API key role ceiling and owner-only unscoped keys.
- **Centralized Tenant Authz & Audit Redaction (`api/`)**: Enforced org membership and minimum roles across tenant endpoints (services, envs, domains, rules, mounts, files, providers, schedules, jobs, blueprints, previews, sessions, workflows, rollbacks), gated platform routes to `owner`/`admin`, fixed inverted `deleteProject` force check, required platform `owner` + `confirm_key_export=true` for `include_key` backups, added CSRF `state` verification on GitHub manifest callback, and redacted `/v1/hooks/` tokens in `audits`.
- **Host RCE, Injection, Traversal & Compose Policy (`build/`, `backup/`, `git/clone.go`, `files/`, `blueprint/parse.go`)**: Enforced env key identifier allowlist + minimal builder host env; eliminated `sh -c` in DB dump/restore with native Go gzip streaming and strict identifier checks; hardened `git clone` scheme/config/branch/`--`; added canonical symlink-contained path checks across builders, mounts, and archives (`0o777` mode mask, `0o600` encrypted mounts, no colons, root-delete block); added structural Compose YAML security sanitizer.
- **Caddy, Crash-Safe Rekey & Signed Self-Update (`caddy/compile.go`, `crypto/rekey.go`, `system/update.go`)**: Restricted raw `caddy_json` to owner-only safe handler allowlist, replaced empty-upstream loopback fallback with HTTP `503`, fixed real `forward_auth` semantics with SSRF upstream guard, made `Rekey` write exclusively with fsync before commit and disable cleanup before rename, and required pinned Ed25519 signature + origin + non-downgrade + arch checks on `system.Update`.

## 1.8.0

Strict Bring Your Own Keys (BYOK) external auth hardening, dynamic capabilities discovery, and provider-level anti-lockout inside `install/` (21 tables unchanged, zero new migrations):

- **Strict BYOK Defaults & Validation (`auth/oauth.go`, `api/sso.go`)**: Kept zero default OAuth credentials anywhere in code or installer; new Google, GitHub, and generic OIDC providers default to `enabled: false` until explicitly enabled. Added `PATCH /v1/auth/providers/{kind}` and `POST /v1/auth/providers/{kind}/test` with SSRF-safe OIDC discovery validation, masked `client_secret` reads, and derived `callback_url` and `authorized_origin` from the saved frontend URL.
- **Public Auth Capabilities (`GET /v1/auth/capabilities`)**: Added unauthenticated hostname-matched discovery reporting `initialized`, `mode`, `password_login`, `passkeys`, and `{key, label}` entries only for enabled providers with credentials. Tightened OAuth start and callback routes to reject disabled or incomplete providers with `404`.
- **Instance Passwordless Setting & Provider Anti-Lockout**: Enforced optional `passwordless_only` instance setting in `POST /v1/auth/login` (`403` without leaking account existence) and blocked disabling or deleting an enabled provider (`409` with `affected_users`) if doing so would leave active passwordless users with zero login methods, unless explicitly overridden with `force=true`.

## 1.7.0

Two-value Frontend pairing, Single-Prompt Login URL, WebAuthn Passkeys, OAuth/OIDC SSO, and passwordless anti-lockout guardrails inside `install/` (21 tables via additive `migrations/007.sql`):

- **Two-Value Pairing & Bridge Secret (`auth/bridge.go`, `api/bridge.go`)**: `lightr init` generates a 64-char hex Bridge Secret (stored strictly as SHA-256 hash) and prints both Backend URL and Bridge Secret alongside exact Frontend URL origin enforcement. Added `lightr bridge-reset` and `X-Lightr-Bridge-Secret` verification.
- **Single-Prompt Login URL**: Added `lightr login-url [--email <email>]`, `POST /v1/auth/login-url`, and bridge-protected `POST /v1/auth/bridge/redeem` with atomic single-use 10-minute token consumption.
- **WebAuthn Passkeys (`auth/webauthn.go`, `api/passkeys.go`)**: Pure-Go FIDO2 registration and assertion verification bound strictly to Frontend RP ID/Origin with ECDSA/RSA verification and `sign_count` replay protection.
- **Google, GitHub & Generic OIDC SSO (`auth/oauth.go`, `api/sso.go`)**: Added encrypted dynamic provider config (`/v1/auth/providers/*`), PKCE S256 + state nonces, GitHub primary+verified email enforcement, strict locked-signup rejection (`403` without existing account or valid invite), and identity link/unlink.
- **Passwordless Mode & Anti-Lockout**: Added `users.password_enabled`, `GET /v1/auth/methods`, `PUT /v1/auth/password-mode`, and strict `409` guards blocking disabling password or removing the last remaining login method.

## 1.6.0

Multi-organization hierarchy, org-scoped teams/invites, preview org enforcement, and atomic cross-project/cross-org moves inside `install/` (18 tables via additive `migrations/006.sql`):

- **Complete Onboarding & Login**: Upgraded `POST /v1/auth/setup` to atomically create the platform owner (`name`, `username`, `email`, Argon2id password), initial organization, owner membership, and initial project in one `BEGIN IMMEDIATE` transaction before permanently locking public signup (`403`). Added email-or-username login and `POST /v1/auth/switch-org`.
- **Organizations & Teams (`orgs`, `members`, `api/orgs.go`)**: Added strict org scoping across projects, services, providers, API keys, shared envs, and audits with roles `owner`, `admin`, `developer`, and `viewer`, last-owner protection (`409`), ownership transfer, leave flow, and org-scoped single-use 24h invites supporting both new and existing users without duplicating accounts.
- **Org-Scoped Protected Previews**: Upgraded `GET /v1/preview/auth` and `GET /v1/preview/handoff` to enforce both active session validity and live membership in the preview's owning organization.
- **Safe Cross-Project & Cross-Org Moves (`api/move.go`)**: Added `POST /v1/services/{id}/move` and `POST /v1/projects/{id}/move` with dual-org authorization, preflight dry-run reports (collisions, broken `depends_on`/env refs, cross-org provider non-leakage), transactional updates preserving internal service codes, Docker bridge network rewiring, and immutable dual-org audit entries.

## 1.5.0

Zero-IP internal service codes, mandatory wildcard preview domains, and logged-in-only preview protection inside `install/` (strictly 16 tables via additive `migrations/005.sql`):

- **Permanent Internal Service Codes (`core/code.go`, `docker/network.go`, `docker/dbs.go`)**: Added immutable `services.code` (`<sanitized_name>-<6_alnum>`, unique index), zero public host port guardrail (`ValidateInternalSpec`), atomic `SwapAlias` cutover after healthcheck, and code-based `DBConnURL` + env interpolation (never raw IPs).
- **Production vs. Wildcard Preview Domains (`caddy/preview.go`, `caddy/compile.go`)**: Added `domains.kind` (`prod`/`preview`), mandatory verified wildcard preview domain check (`settings`), random `<slug>-<6_alnum>.<wildcard_base>` preview URLs, Cloudflare DNS-01 wildcard policy support, and Caddy On-Demand TLS `GET /v1/preview/ask` validation.
- **Logged-In-Only Preview Protection (`api/preview.go`)**: Compiled Caddy `forward_auth` (`GET /v1/preview/auth`) onto every preview route, cross-domain hub handoff (`GET /v1/preview/handoff`) issuing single-use 30-second HMAC-signed tickets, `/__lightr/callback` cookie exchange (`lightr_preview`, `HttpOnly; Secure; SameSite=Lax`) bound to live `sessions` rows, immediate revocation on logout, and `401` for non-HTML API requests.

## 1.4.0

Open-Source Readiness Pass inside `install/` (strictly 16 tables via additive `migrations/004.sql`):

- **16-Table Schema (`users`, `sessions`, `nodes`)**: Added `users`, `sessions` (`ON DELETE CASCADE`), and `nodes` (auto-seeded `local=1` host row) with FK links `services.node_id` (`ON DELETE RESTRICT`), `keys.user_id`, `audits.user_id`, and `metrics.node_id`.
- **Reboot Recovery & Caddy Drift Watcher**: Upgraded `system/reconcile.go` to refresh live Docker bridge IPs after reboot, retry Caddy sync with exponential backoff, and watch Caddy every `30s` via SHA-256 config hash comparison (`caddy/sync.go`).
- **Auth, Roles, Invites & TOTP 2FA**: Added `auth/` (PHC Argon2id, pure-Go RFC 6238 TOTP with 8 single-use recovery codes, 24h single-use invites), atomic `BEGIN IMMEDIATE` first-time owner setup (`POST /v1/auth/setup`), unified session/API-key auth middleware with role checks, and `lightr reset-password`.
- **Multi-Server HTTPS Clustering**: Added `cluster/` transparent HTTPS/NDJSON/WebSocket proxy forwarding, 15s worker heartbeat watcher (`node.offline`/`node.online`), ephemeral SSH worker bootstrap (`POST /v1/nodes/provision`), `--mode hub|worker` on `init`/`install.sh`, and `/v1/nodes/*` endpoints (`409` delete protection).
- **Open-Source Essentials**: Added opt-in public status feed (`GET /v1/public/status` with zero private metadata), self-hosted OpenAPI 3.1 spec (`GET /v1/openapi.json`), and root `LICENSE`, `SECURITY.md`, and `CONTRIBUTING.md`.

## 1.3.0

Final production hardening pass inside `install/` (strictly 13 tables via additive `migrations/003.sql`):

- **Build Guardrails & Janitor**: Added global build concurrency semaphore and resource limits (`build/limit.go`, `settings` keys) plus `system/janitor.go` (`POST /v1/system/janitor`) pruning orphaned build dirs, expired logs, dangling stopped containers, and running `PRAGMA wal_checkpoint(TRUNCATE)`.
- **SSRF Guard, Rate Limiter & Rekey**: Added dial-time SSRF blocker (`crypto/ssrf.go`) wired into outbound notifications and S3 (`allow_private_ip` opt-in), per-IP token-bucket rate limiter (`api/limit.go`, `429` + `Retry-After`), and atomic `lightr rekey` rotation (`crypto/rekey.go`).
- **Real-World TLS & Trusted Proxies**: Extended `domains` (`tls_mode`, `cert_enc`, `key_enc`, `dns_provider_id`) and `providers` (`kind=dns`, `driver=cloudflare`), added `POST /v1/domains/{id}/tls` custom PEM upload and DNS-01 module check, and wired Cloudflare + custom `trusted_proxies` and upstream `ProxySpec` tuning in `caddy/compile.go`.
- **Draining, Dependency Ordering & Shutdown**: Added `stop_grace_sec` drain window before stopping old containers, topological `depends_on` boot ordering (`core/deps.go`), and staged graceful shutdown ending with `PRAGMA wal_checkpoint(TRUNCATE)`.
- **Safety Snapshot, Verify & Clone**: Added mandatory pre-restore safety snapshots (`skip_safety_snapshot` opt-out), non-destructive `backup/verify.go` (`POST /v1/jobs/{id}/verify`), and transactional `POST /v1/services/{id}/clone` re-encrypting envs/mounts under fresh AADs.
- **Doctor, Swap & DR Import**: Added `lightr doctor` / `GET /v1/system/doctor` (`system/doctor.go`), optional 2 GB swapfile setup on low-RAM VPSes in `scripts/install.sh`, and validated `POST /v1/system/import` (`dry_run=true|false`).

## 1.2.0

External CI/CD artifact deployment support inside `install/` (strictly 13 tables, zero schema changes):

- **Registry-Backed Immutable Tag Webhook**: Extended `POST /v1/hooks/{token}` to accept optional `image`, `tag`, `commit_sha`, and `no_cache` payloads with strict base-repository locking (`docker/load.go`, `403` on mismatch), `tag`/digest shorthand resolution, registry pull credentials, and exact `commit_sha`/`image_tag` recording on `jobs`.
- **Direct Zero-Registry Artifact Upload**: Added `POST /v1/hooks/{token}/upload` auto-detecting gzip or raw tar streams, enforcing `max_upload_bytes` (default `2 GiB`), streaming straight into Docker `ImageLoad`, retagging deterministically as `lightr/<service-id>:<job-id>`, and queueing zero-downtime rollout.
- **GitHub Actions Workflow Generator**: Added `GET /v1/services/{id}/workflow?mode=registry|direct` (`api/workflow.go`) emitting ready-to-paste workflows using `docker/build-push-action` with `type=gha` caching and secret placeholders only.

## 1.1.0

Backend parity pass inside `install/` (strictly 13 tables via additive `migrations/002.sql`):

- **Deploy Queue, No-Cache & Webhook Tokens**: Added per-service serial `jobs/queue.go` with latest-commit-wins cancellation of superseded queued deploys, `no_cache` support across all builders, and SHA-256 hashed per-service deploy webhook tokens (`POST /v1/services/{id}/hook`, `POST /v1/hooks/{token}`).
- **Magic Domains**: Added `caddy/magic.go` wildcard base domain and `sslip.io` fallback plus `POST /v1/services/{id}/magicdomain` and auto-assign on service creation.
- **Project Environments & Interpolation**: Added `services.environment`, nullable `envs.service_id` with `project_id` cascade FK for shared project variables, and deterministic `core/interp.go` resolution (`{{shared.KEY}}`, `{{service.<name>.HOST|PORT|URL}}`) with cycle and missing-key checks.
- **Stateless Blueprint Engine**: Added `blueprint/` JSON/YAML parser and secret/domain token resolver (`LIGHTR_PASSWORD_N`, `LIGHTR_HEX_N`, `LIGHTR_BASE64_N`, `LIGHTR_DOMAIN`, `LIGHTR_EMAIL`) with masked preview and deploy routes (`/v1/blueprints/preview`, `/v1/blueprints/deploy`).
- **Docker Inspector & Image Retention**: Added `docker/inspect.go` endpoints (`/v1/docker/*`) with selective pruning and post-deploy `image_retention` cleanup (default `3`).
- **Local Replicas, `shm_size`, Expanded DBs & TLS**: Added Swarm-free `replicas` with Caddy `round_robin` load balancing and passive health checks, `shm_size_mb`, `valkey`/`clickhouse`/`pgvector` database specs and dump/restore support, and optional self-signed DB TLS certs (`docker/tls.go`).
- **Volume Archive Transfer & DB CLI Console**: Added zip-slip-safe `.tar.gz` mount archives (`files/archive.go`, `/v1/mounts/{id}/archive`) and native WebSocket DB CLI console (`GET /v1/services/{id}/console`) passing passwords via exec env.
- **Native Monitoring**: Added `monitor/` with active HTTP/TCP/SSL probing, sustained threshold breach windows with hysteresis recovery, deduplicated 14/7/3-day SSL milestones, 24h `raw` -> 7d 15m `rollup` downsampling, `/v1/monitor/*` endpoints, and live alert/health enrichment in `/v1/system/stream`.

## 1.0.0

Current implemented state of `install/` (`module install`):

- **Flat Single-Word Structure**: All Go packages live directly under `install/` with single-word lowercase folder and non-test filenames (no `internal/` nesting, binary named `lightr`, zero `lightrd` references).
- **13-Table Relational Schema**: Consolidated SQLite WAL migration (`core/migrations/001.sql`) with `PRAGMA foreign_keys = ON`, real foreign-key cascades/nulling, zero polymorphic columns, and 1:1 table DAL files in `core/`.
- **Multi-Engine Builders**: Pluggable `build/` package supporting `auto` detection (including nested monorepos), `dockerfile`, 2-step `railpack` BuildKit frontend with `secrets-hash` and `--secret` env forwarding, `nixpacks`, `buildpacks`, `static` SPA Caddy image, and prebuilt `image` pulls.
- **Runtime Port Discovery & Caddy Edge**: Direct container bridge IP routing, host-side `/proc/<pid>/net/tcp` and `tcp6` listening socket scanning, loopback-only diagnostic error, deterministic Caddy Admin API JSON compilation across 15 rule kinds with safe `rate_limit` module fallback, rotating JSON access logs, and strict `404` catch-all.
- **DNS & TLS Verification**: Public resolver lookup, Cloudflare CIDR proxy detection, CAA issuance check, live TLS expiry probing, and 2-minute background re-checks.
- **Hardening & Operations**: AES-256-GCM AAD encryption with explicit `encrypted` toggles, constant-time bearer auth, exact-origin CORS, mutating-request audit logging, sandboxed filesystem mounts, `.htaccess` sync, `no-new-privileges` and log-rotated containers, `docker.sock` mount rejection, Docker `die`/`oom` event watching, S3-compatible backups with `VACUUM INTO` hot state snapshots and retention pruning, `gocron` singleton schedules, bounded async notifications with HMAC webhooks and retries, 24h metrics collector with >85% disk alert, allowlisted `journalctl` streaming, SHA-256 verified atomic binary self-update, and real-time NDJSON streaming with 15s keepalive heartbeats.
- **Direct Installer & Bundle**: `scripts/install.sh` installs Docker + Compose plugin, `railpack`, and native Caddy without pre-configured Git; `scripts/bundle.sh` builds the self-extracting `lightr-linux-<arch>.run` executable.
- **Tests**: Consolidated under `install/tests/all_test.go`.
