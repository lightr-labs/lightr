<div align="center">

<h1>lightr</h1>

<p>Self-hosted deployment engine for Linux servers. Single static Go binary, embedded SQLite, decoupled panel.</p>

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

`lightr` deploys apps and databases on any Linux VPS with automatic HTTPS, backups, transactional email workflows, host firewall, and live 1:1 server migration. It ships as one static Go binary (`CGO_ENABLED=0`) with embedded SQLite (WAL), requiring no external database or runtime stack. The engine runs headless over HTTP and WebSockets while the decoupled Next.js panel communicates strictly through a server-side proxy keeping `API_KEY` out of browser bundles.

> Current version: **`1.0.0`** (first beta release candidate: **`v1.0.0-beta`**). Pre-releases flow through `test` → `beta` → `rc`. Production installs accept only immutable stable releases promoted from `rc` (`"channel": "light"`).

## Architecture

```text
Browser (UI)
  |  Session cookies + same-origin HTTP / WS ticket exchange
  v
Decoupled Panel  (Next.js 16 · /api/engine/[...path] · /api/ws · server-only API_KEY)
  |  HTTPS / WebSockets
  v
lightr Engine  (Single Static Go Binary + SQLite WAL · 41 normalized tables)
  +--> Docker Containers · Caddy Proxy & TLS · Resend Email Outbox · Firewall · Backups
```

## What lightr Includes

| Area | Built-in capabilities |
| --- | --- |
| **Workloads & Builds** | Source builds (`dockerfile`, `railpack`, `nixpacks`, `buildpacks`, `static`, `image`), connected Git repository and branch discovery, internal networking with permanent DNS codes, dynamic port discovery, build history/pinning/rollback, and verified major upgrades. |
| **Database Catalog & Lifecycle** | Cached official Docker Hub tag resolver defaulting to current non-Alpine releases (**PostgreSQL 19**, **pgvector pg19**, **MySQL 9.7**, **MariaDB 12.3**, **Redis 8**, **Valkey 9.2**, **MongoDB 9.0**, **ClickHouse 26**) with custom tag overrides, automatic credential generation, auto-start/deploy, PG 18+ `/var/lib/postgresql` volume compatibility (and `/var/lib/postgresql/data` for PG <= 17), and default-off external TCP access. |
| **Domains, Proxy & TLS** | Automatic HTTPS routing, inline automatic DNS, CNAME, and RFC 8659 CAA verification with exact required records and server target IPs, wildcard preview domain configuration, custom PEM/DNS-01 TLS, and authenticated preview URLs. |
| **Email & Notifications** | Normalized Resend transactional email subsystem (`email_configs`, `email_preferences`, `email_logs`), encrypted API keys (AES-256-GCM + AAD), masked reads, live test email sending, bounded async retry outbox, per-event workflow toggles (invites, role updates, auth/MFA, deploy/crash, backups, TLS/DNS, host alerts), plus Discord, Slack, Telegram, SMTP, and HMAC webhooks. |
| **Auth & Encryption** | Atomic first-run onboarding with permanent signup lock, passkeys, TOTP 2FA, BYOK OAuth/OIDC (JWKS), org-scoped invites with auto-email and resend, user avatars and org logos, HKDF + AES-256-GCM (AAD), live secret redaction, and immutable audit logs. |
| **Host Defense** | Automated firewall with critical-port lockout protection and timed deadman rollback, dual-layer IP/account brute-force protection, and outbound SSRF guards. |
| **Backups & Migration** | Scheduled **Cloudflare R2**, **Amazon S3 / S3-compatible**, and **Local** backup targets, passphrase-wrapped full-system archives with verify-before-prune retention, archive download, same-server rollback, fresh-server restore, and pinned-TLS 1:1 live migration. |
| **API & Realtime** | Strict-DTO REST API (OpenAPI 3.1), org event bus, per-resource historical metrics (`GET /v1/services/{id}/metrics`), live container stats/logs/telemetry streams, bounded non-interactive SQL query execution (`POST /v1/services/{id}/query`), and interactive `xterm.js` terminal and database console WebSockets. |
| **Decoupled Panel** | Full-width org-scoped Next.js 16 workspace (`/[slug]/*`) with permanent sidebar navigation, unified Settings tabs, HugeIcons only, bundled local brand SVG logos under `panel/public/logos/`, org/user image uploads, zero native `<select>` elements, dark log viewer and terminal surfaces, and server-side `/api/engine/[...path]` + `/api/ws` proxy boundaries. |
| **Storage** | Embedded SQLite (WAL) with **41 normalized application tables** and enforced foreign keys (`001.sql`, `002_avatars.sql`, `003_email.sql`). |

## Quick Build & Run

### Engine (`engine/`)

```bash
cd engine
go vet ./...
go test -race -timeout 150s ./tests/...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o ./dist/lightr-linux-amd64 ./cmd
```

### Panel (`panel/`)

Configure server-only variables in `panel/.env.local` (never prefix `API_KEY` with `NEXT_PUBLIC_`):

```bash
PANEL_URL=http://localhost
API_URL=https://api.example.com
API_KEY=<server-only-engine-api-key>
```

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

## Release Channels

| Branch | Purpose | Output |
| --- | --- | --- |
| `test` | Continuous integration and early verification | Pre-release `vX.Y.Z-test` (`channel: test`), never marked latest |
| `beta` | Staging and pre-production validation | Pre-release `vX.Y.Z-beta` (`channel: beta`), never marked latest |
| `rc` | Release candidates and stable promotion | Pre-release `vX.Y.Z-rc` (`channel: rc`); manual promotion cuts immutable `vX.Y.Z` (`channel: light`), marked Latest Release |

Root `VERSION`, `engine/VERSION`, and `panel/VERSION` stay in exact SemVer parity with zero automated bot commits: minor tweaks bump `X.Y.Z+1`, single-side major tweaks (`engine/` or `panel/`) bump `X.Y+1.0`, and both-sides major tweaks bump `X+1.0.0`. Every release automatically generates a build-to-build changelog (area diff table, grouped commits, compare link, contributors) attached to both the GitHub Release and workflow summary. Production installs and updates strictly reject `test`, `beta`, and `rc` artifacts and accept only `^v[0-9]+\.[0-9]+\.[0-9]+$` releases declaring `"channel": "light"`.

## Documentation

| Guide | Covers |
| --- | --- |
| [Overview](docs/engine/overview.md) | Engine architecture and subsystems |
| [API](docs/engine/api.md) | REST contracts, email, catalog, metrics, query, and WebSockets |
| [Schema](docs/engine/schema.md) | Normalized 41-table SQLite schema and migrations |
| [Security](docs/engine/security.md) | Encryption, auth, Resend key protection, proxy boundary, firewall, SSRF |
| [Operations](docs/engine/operations.md) | R2/S3/Local backups, PG 18+ mounts, recovery, upgrades, migration |
| [Builders](docs/engine/builders.md) | Auto-detection and build engines |
| [Networking](docs/engine/networking.md) | Docker isolation, DNS/CAA verification, Caddy proxy, previews |
| [Updates](docs/engine/updates.md) | Signed manifests and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, metrics, telemetry, SQL console, and terminal WebSockets |
| [Setup Guide](docs/setup/guide.md) | Standalone installer and release automation |
| [License](docs/engine/license.md) | Open-core and enterprise scope |
| [Changelog](docs/engine/changelog.md) | Structured release history (`1.0.0-beta` and prior) |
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
