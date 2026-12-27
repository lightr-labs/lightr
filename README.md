# lightr

**Turn any Linux VPS into a fast, private deployment platform.**  
Deploy apps, databases, automatic HTTPS, encrypted backups, and live server migrations from one static binary — without cloud PaaS markups or heavy control-plane stacks.

[![Release](https://img.shields.io/github/v/release/lightrlabs/lightr?label=release&color=1f6feb)](https://github.com/lightrlabs/lightr/releases/latest)
[![Dev Pre-Release](https://img.shields.io/github/v/release/lightrlabs/lightr?include_prereleases&label=dev&color=6e7781)](https://github.com/lightrlabs/lightr/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/lightrlabs/lightr?filename=engine/go.mod&color=00add8)](engine/go.mod)
[![CI](https://github.com/lightrlabs/lightr/actions/workflows/dev.yml/badge.svg)](https://github.com/lightrlabs/lightr/actions/workflows/dev.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0%20%2F%20Commercial-2da44e)](LICENSE)

> **Production installs track official stable releases on `light`.**  
> The `dev` branch publishes rolling pre-releases (`prerelease: true`, never marked latest) for testing only.

---

## Why lightr Makes More Sense

Managed cloud PaaS platforms punish growth with unpredictable bandwidth bills, per-seat fees, and platform lock-in. Traditional heavy self-hosted panels burn significant idle RAM and CPU just running their own web runtime, external database containers, and background workers before your first app even starts.

lightr eliminates both trade-offs. The entire control plane ships as a single statically linked Go binary (`CGO_ENABLED=0`) with an embedded SQLite WAL state store and a completely decoupled panel workspace — leaving server resources for your actual workloads while keeping 100% infrastructure ownership.

| Dimension | Managed Cloud PaaS | Traditional Heavy Self-Hosted Panels | lightr |
| --- | --- | --- | --- |
| **Server Overhead** | Hidden behind shared tiers | Heavy multi-container web, DB, and worker stack | Single static binary + embedded SQLite |
| **Pricing & Ownership** | Usage markups, bandwidth overages, per-seat pricing | Free or bundled, locked inside monolithic runtime | Free Apache 2.0 core; full VPS & data ownership |
| **Security & Host Hardening** | Shared control plane, opaque host boundary | Optional add-ons, mixed secret handling | Built-in HKDF + AES-256-GCM AAD, firewall, brute-force guard |
| **Recovery & Portability** | Platform-specific exports and lock-in | Manual dumps and fragile restore scripts | Passphrase-wrapped full backups + pinned-TLS 1:1 live migration |
| **Control Plane Architecture** | Proprietary closed SaaS | Coupled monolith UI + backend | Headless API-first engine + decoupled panel |

---

## Capabilities

- **Deploy Apps and Databases Effortlessly** — Ship from source using multi-engine builders (`dockerfile`, `railpack`, `nixpacks`, `buildpacks`, `static`, `image`) with zero-IP internal service networking, dynamic port discovery, and transactional major database upgrades that verify before cutover.
- **Automatic HTTPS and Instant Previews** — Provision TLS certificates automatically through native reverse proxy routing with live DNS and CAA verification, plus authenticated preview URLs isolated per organization.
- **Production-Grade Security Out of the Box** — Lock down access from day one with atomic first-time onboarding and permanent signup closure, passkeys, TOTP 2FA with recovery codes, BYOK OAuth/OIDC with full JWKS validation, HKDF-separated AES-256-GCM encryption with row/column AAD, live log secret redaction, and immutable audit logs.
- **Built-In Host Defense** — Protect the VPS directly with automated firewall ruleset compilation, critical-port lockout protection, timed deadman auto-rollback, dual-layer IP/IPv6-subnet and account brute-force tracking, and outbound SSRF guards.
- **Backups, Disaster Recovery, and Zero-Pain Migration** — Run scheduled S3-compatible and local backups, capture passphrase-wrapped full-system archives with verify-before-prune retention, recover via same-server emergency rollback or fresh-server disaster recovery, and move instances 1:1 over pinned-TLS direct IP migration.
- **Real-Time Visibility and Control** — Automate everything against a strict-DTO REST API with an OpenAPI 3.1 spec, uniform pagination, organization-scoped event bus, live log and telemetry streams, and interactive browser terminal and database console WebSockets.

---

## Who lightr Is Built For

- **Solo Developers & Indie Builders** — Run production apps, databases, TLS, and backups on modest VPS nodes without dedicating half the server to a management panel.
- **Startups Leaving Escalating PaaS Bills** — Regain predictable infrastructure costs and full portability without sacrificing automated builds, previews, or safe upgrades.
- **Agencies & Enterprises** — Enforce strict security defaults, immutable audit trails, compliance readiness, and optional multi-node orchestration under full self-hosted ownership.

---

## Component Readiness

| Component | Status | Details |
| --- | --- | --- |
| **Engine Control Plane** | Active · Ready | Single static Go binary (`CGO_ENABLED=0`) for Linux `amd64` and `arm64` |
| **Decoupled Panel Workspace** | Scoped · Upcoming | Reserved workspace; frontend source not yet scaffolded |
| **State Store** | Active · Ready | Embedded SQLite WAL with 38 normalized tables and enforced foreign keys |
| **Reverse Proxy & TLS** | Active · Ready | Automated HTTPS routing, DNS/CAA verification, and authenticated previews |

---

## Open-Core vs Commercial Enterprise

All core deployment, database management, automatic HTTPS, backups, disaster recovery, live migration, host firewall, authentication, and single-server operations remain **100% free forever under Apache 2.0**. Isolated commercial enterprise extensions (enterprise SSO/directory sync, granular custom RBAC, multi-node cluster orchestration beyond the local node, compliance audit exports and SIEM drains, white-label branding, and organization resource quotas) require an active signed license key.

---

## Branch & Release Policy

Version files (`VERSION`, `engine/VERSION`, `panel/VERSION`) are human-controlled and checked for exact SemVer parity in CI. No automated bot commits ever modify either branch.

| Branch | Purpose | Release Behavior |
| --- | --- | --- |
| `dev` | Active development, PRs, and integration checks | Injects `<VERSION>-dev.<run>.<sha>` via `-ldflags` and updates a rolling GitHub **Pre-Release** (`prerelease: true`, `make_latest: false`) |
| `light` | Confirmed production releases via reviewed PRs from `dev` | Injects confirmed `v<VERSION>` via `-ldflags`, signs `amd64` and `arm64` binaries plus paired manifests, and publishes the official **Latest Release** (`prerelease: false`, `make_latest: true`) |

Semantic versioning (`MAJOR.MINOR.PATCH`): **`x.x.N`** for minor tweaks/fixes, **`x.N.x`** for single-side major changes (`engine` or `panel`), and **`N.x.x`** for coordinated changes affecting both sides. PRs targeting `light` require an updated `VERSION` and a matching `## <VERSION>` entry in [changelog.md](docs/engine/changelog.md) whenever code changes under `engine/` or `panel/`.

---

## Build & Verify

```bash
cd engine
go vet ./...
go test -race -timeout 150s ./tests/...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o lightr ./cmd
```

---

## Documentation

| Guide | Covers |
| --- | --- |
| [Overview](docs/engine/overview.md) | Engine architecture and subsystems |
| [API](docs/engine/api.md) | REST endpoints, pagination, and DTO contracts |
| [Schema](docs/engine/schema.md) | 38-table normalized SQLite schema and relationships |
| [Security](docs/engine/security.md) | Encryption, auth hardening, firewall, and SSRF guards |
| [Operations](docs/engine/operations.md) | Backups, recovery, upgrades, and live migration |
| [Updates](docs/engine/updates.md) | Signed paired manifests, pre-build gate, and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, telemetry, event bus, and WebSockets |
| [License](docs/engine/license.md) | Open-core free vs commercial enterprise capabilities |
| [Changelog](docs/engine/changelog.md) | Structured release history |
| [Versioning](docs/version.md) | Branch roles and SemVer policy |
| [Policy](docs/policy.md) | Documentation organization rules |
| [Panel Status](docs/panel/status.md) | Current status of the decoupled frontend workspace |

---

## Contributors

All pull requests land on `dev` first. View verified contributors on [GitHub Contributors](https://github.com/lightrlabs/lightr/graphs/contributors).

---

## License

Dual-licensed under an open-core model: **Apache License 2.0** for the core engine and a **Commercial Enterprise License** for isolated enterprise extensions. See [LICENSE](LICENSE) and [docs/engine/license.md](docs/engine/license.md).
