<div align="center">

<h1>lightr</h1>

<p>Self-hosted deployment engine for Linux servers. Unified single-host appliance: static Go binary, embedded SQLite, bundled standalone panel.</p>

<p>
  <a href="https://github.com/lightr-labs/lightr/releases/latest"><img src="https://img.shields.io/github/v/release/lightr-labs/lightr?style=flat-square&label=release&color=1f6feb" alt="Latest Release" /></a>
  <a href="https://github.com/lightr-labs/lightr/releases"><img src="https://img.shields.io/github/v/release/lightr-labs/lightr?include_prereleases&style=flat-square&label=pre-release&color=6e7781" alt="Pre-Release" /></a>
  <a href="engine/go.mod"><img src="https://img.shields.io/github/go-mod/go-version/lightr-labs/lightr?filename=engine/go.mod&style=flat-square&color=00add8" alt="Go Version" /></a>
  <a href="https://github.com/lightr-labs/lightr/actions/workflows/test.yml"><img src="https://github.com/lightr-labs/lightr/actions/workflows/test.yml/badge.svg" alt="CI" /></a>
  <a href="LICENSE"><img src="https://img.shields.io/badge/license-Apache--2.0%20%2F%20Commercial-2da44e?style=flat-square" alt="License" /></a>
</p>

<p>
  <a href="#documentation">Documentation</a> ·
  <a href="https://github.com/lightr-labs/lightr/releases">Releases</a> ·
  <a href="CONTRIBUTING.md">Contributing</a> ·
  <a href="SECURITY.md">Security</a> ·
  <a href="LICENSE">License</a>
</p>

</div>

---

`lightr` deploys apps and databases on any Linux VPS with automatic HTTPS, backups, transactional email workflows, host firewall, and live 1:1 server migration. It ships as a **unified single-host, single-hostname appliance** combining one static Go binary (`CGO_ENABLED=0`) with embedded SQLite (WAL) and the bundled Next.js standalone panel under one `lightr.service` systemd unit (zero PM2). Internal panel-to-engine traffic runs over a host-local Unix domain socket (`/run/lightr/internal.sock`, mode `0600`) with strict user session enforcement, while preserving full public `/v1/*` API compatibility secured by SHA-256 hashed scoped API keys.

> Current version: **`1.0.0`**. Pure `X.Y.Z` release bundles are built locally (zero CI) with `scripts/release.sh` and installed/upgraded in place via idempotent `install.sh` from any static HTTPS host.

## Architecture

```text
Browser (UI) / Public API Clients (/v1/* with scoped API key)
  |  HTTPS on one hostname (e.g. panel.example.com)
  v
Caddy Reverse Proxy
  +-- /v1/*, /health, /healthz, /__lightr/callback --> Go Engine (127.0.0.1:9090)
  +-- /*                                           --> Bundled Next.js Standalone Panel (127.0.0.1:3000)
                                                         |
                                                         +-- Keyless Unix Socket (/run/lightr/internal.sock, 0600)
                                                             (user session cookies strictly enforced)
```

## What lightr Includes

| Area | Built-in capabilities |
| --- | --- |
| **Projects & Builds** | Flat org-scoped Projects (Apps/Services) with zero intermediate folder layer (`Org → Projects + Databases`), source builds (`dockerfile`, `railpack`, `nixpacks`, `buildpacks`, `static`, `image`), detached background build execution, connected Git repository and branch discovery, per-org Docker network isolation (`lightr_net_<org_id>`), permanent DNS codes, dynamic port discovery, build history/pinning/rollback, and verified major upgrades. |
| **Database Catalog & Lifecycle** | Unified per-engine driver registry covering **PostgreSQL 19**, **pgvector pg19**, **MySQL 9.7**, **MariaDB 12.3**, **Redis 8**, **Valkey 9.2**, **MongoDB 9.0**, and **ClickHouse 26** with live cached Docker Hub tags, custom tag overrides, automatic credential generation, PG 18+ `/var/lib/postgresql` volume compatibility (`/var/lib/postgresql/data` for `<= 17`), minimal POSIX capabilities (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID`, `SETUID`), default-off external access routed on standard default ports (`5432`, `3306`, `6379`, `27017`, `9440`) by the built-in Go L4 Protocol/SNI router (`engine/router/`), dedicated **Default Database Wildcard Domains** (`*.db.*`, permanent `<6randc>.<db_base>` hostnames, zero fallback to preview domains, editable/regenerable/deletable/customizable), and URL-encoded internal/external native URIs. |
| **Domains, Proxy & Private Previews** | Automatic HTTPS routing over `lightr-edge` (databases never join `lightr-edge`), inline automatic DNS/CNAME/CAA verification, dedicated `Domains -> Database` (`*.db.*`) vs `Domains -> Preview` (`*.pre.*`) tabs, strictly 6-char auto-rotating per-build private preview URLs (`<6randc>.<preview_base>`) protected by Caddy `forward_auth` (`/internal/caddy/preview-auth`), signed cross-domain handshake (`/__lightr_preview_cb`), and double-layered no-index (`X-Robots-Tag: noindex, nofollow, noarchive, nosnippet` + `/robots.txt` `Disallow: /`). |
| **Email & Notifications** | Normalized Resend transactional email subsystem (`email_configs`, `email_preferences`, `email_logs`), encrypted API keys (AES-256-GCM + AAD), masked reads, live test email sending, bounded async retry outbox, per-event workflow toggles (invites, role updates, auth/MFA, deploy/crash, backups, TLS/DNS, host alerts), plus Discord, Slack, Telegram, SMTP, and HMAC webhooks. |
| **Auth & Encryption** | Atomic first-run onboarding with permanent signup lock, passkeys, TOTP 2FA, BYOK OAuth/OIDC (JWKS), org-scoped invites with auto-email and resend, user avatars and org logos, HKDF + AES-256-GCM (AAD), live secret redaction, and immutable audit logs. |
| **Host Defense** | Automated firewall with critical-port lockout protection and timed deadman rollback, dual-layer IP/account brute-force protection, and outbound SSRF guards. |
| **Backups & Migration** | Scheduled **Cloudflare R2**, **Amazon S3 / S3-compatible**, and **Local** backup targets, passphrase-wrapped full-system archives with verify-before-prune retention, archive download, same-server rollback, fresh-server restore, and pinned-TLS 1:1 live migration. |
| **API & Realtime** | Strict-DTO REST API (OpenAPI 3.1) returning structured `connection` objects on `GET /v1/services/{id}` and `/connection`, org event bus, per-resource historical metrics (`GET /v1/services/{id}/metrics`), live container stats/logs/telemetry streams with single parsed timestamps, tabular SQL query workbench (`POST /v1/services/{id}/query`) across PostgreSQL, pgvector, MySQL, MariaDB, and ClickHouse (plus Redis/Valkey/MongoDB commands), and fail-closed ticket-authenticated `xterm.js` terminal and database console WebSockets. |
| **Decoupled Panel** | Org-scoped Next.js 16 workspace (`/[slug]/projects/*`, `/[slug]/databases/*`, with legacy `/workloads*` redirects), centered `max-w-[1200px]` responsive layout with mobile/tablet off-canvas drawer, unified full-width bottom-bordered tab strip, dual Internal/External masked-copy database connection card, HugeIcons only, bundled local brand SVG logos under `panel/public/logos/`, zero native `<select>` elements, dark log viewer and terminal surfaces, and server-side `/api/engine/[...path]` + `/api/ws` proxy boundaries. |
| **Unified Appliance & Install** | Go binary supervises the bundled Next.js standalone panel (`panel_dir`, `panel_addr`) under one `lightr.service` unit with zero PM2. `scripts/release.sh` builds host-anywhere tarballs + `checksums.txt` + `manifest.json` + `RELEASE_NOTES.md`; idempotent `install.sh` verifies SHA-256 checksums, installs Node LTS if missing, and upgrades in place with zero data loss. |
| **Jobs & Scheduling** | Dynamic queue configuration (`concurrency`, `timeout_sec`, `max_retries`, `backoff_sec`, `retention_days`, `max_history`), recurring cron schedules (`exec`, `backup`, `http`, `prune`, `reconcile`, `state`, `oneoff`) with `next_run_at`, manual triggers, cancel/retry, and persisted JSONL log inspection. |
| **Storage** | Embedded SQLite (WAL) with **40 normalized application tables** and enforced foreign keys (`001.sql`, `002_avatars.sql`, `003_email.sql`, `004_org_scoped_resources.sql`, `005_appliance.sql`). |

## Quick Build & Run

### Engine (`engine/`)

```bash
cd engine
go vet ./...
go test -race -timeout 150s ./tests/...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ./dist/lightr-linux-amd64 ./cmd
```

### Unified Appliance Install / Upgrade (Recommended)

```bash
RELEASE_BASE_URL="https://releases.example.com/lightr" bash install.sh
```

`install.sh` verifies Node.js LTS, downloads `lightr-<X.Y.Z>-linux-<arch>.tar.gz`, verifies its SHA-256 checksum **before** touching live files, atomically updates `/opt/lightr/current`, preserves `/etc/lightr/config.yaml` and `/var/lib/lightr`, configures a single `lightr.service` unit (with `RuntimeDirectory=lightr` `0700`, zero PM2), and checks `http://127.0.0.1:9090/healthz`. Open your server hostname in a browser to complete first-run setup; scoped API keys for public `/v1/*` automation are managed under **Settings → Security → API Keys**.

### Local Development (`panel/`)

For local dev without a Unix socket, `panel/` automatically falls back to loopback `http://127.0.0.1:9090` (optional `API_URL` override in `panel/.env.local`; never prefix any server variable with `NEXT_PUBLIC_`).

Build and verify:

```bash
cd panel
npm run typecheck
npm run lint
npm run build
```

Run locally via Docker Compose (`http://localhost`, port 80 mapped to container port 3000):

```bash
docker compose -f panel/docker-compose.yml up -d --build
```

## Release Packaging

Package a pure `X.Y.Z` unified appliance release bundle locally (zero CI dependency):

```bash
RELEASE_BASE_URL="https://releases.example.com/lightr" bash scripts/release.sh
```

Emits `dist/releases/<X.Y.Z>/`: `lightr-<X.Y.Z>-linux-amd64.tar.gz`, `checksums.txt`, `manifest.json`, and `RELEASE_NOTES.md`. Root `VERSION`, `engine/VERSION`, and `panel/VERSION` stay in exact SemVer parity with zero automated bot commits.

## Documentation

| Guide | Covers |
| --- | --- |
| [Overview](docs/engine/overview.md) | Engine architecture and subsystems |
| [API](docs/engine/api.md) | REST contracts, `connection` DTO, 8-engine URIs, metrics, query, and WebSockets |
| [Schema](docs/engine/schema.md) | Normalized 40-table SQLite schema and migrations |
| [Security](docs/engine/security.md) | Encryption, auth, Resend key protection, proxy boundary, firewall, SSRF |
| [Operations](docs/engine/operations.md) | R2/S3/Local backups, 8-engine driver matrix, PG 18+ mounts, recovery, upgrades, migration |
| [Builders](docs/engine/builders.md) | Auto-detection and build engines |
| [Networking](docs/engine/networking.md) | Per-org Docker isolation, DNS/CAA verification, Caddy proxy, previews |
| [Updates](docs/engine/updates.md) | Signed manifests and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, metrics, telemetry, SQL console, and terminal WebSockets |
| [License](docs/engine/license.md) | Open-core and enterprise scope |
| [Changelog](docs/engine/changelog.md) | Structured release history (`1.1.0-test` and prior) |
| [Versioning](docs/version.md) | Branch roles and SemVer policy |
| [Policy](docs/policy.md) | Documentation structure rules |
| [Panel Status](docs/panel/status.md) | Decoupled Next.js 16 frontend architecture and status |

## Dual License

Core deployment, databases, TLS, email workflows, backups, recovery, migration, firewall, and single-server operations are free under **Apache License 2.0**. Isolated enterprise features (SSO/directory sync, custom RBAC, multi-node orchestration, compliance/SIEM exports, white-label branding, org quotas) require a **Commercial Enterprise License**. See [LICENSE](LICENSE) and [docs/engine/license.md](docs/engine/license.md).

## Contributors

<a href="https://github.com/lightr-labs/lightr/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=lightr-labs/lightr" alt="Contributors" />
</a>

All pull requests target `test` first, then promote through `beta` and `rc`.
