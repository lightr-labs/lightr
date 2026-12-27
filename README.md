# lightr

A self-hosted Linux deployment engine compiled into a single static binary. Zero CGo, zero external databases, zero runtime bloat.

[![Release](https://img.shields.io/github/v/release/lightrlabs/lightr?label=release&color=1f6feb)](https://github.com/lightrlabs/lightr/releases/latest)
[![Dev Pre-Release](https://img.shields.io/github/v/release/lightrlabs/lightr?include_prereleases&label=dev&color=6e7781)](https://github.com/lightrlabs/lightr/releases)
[![Go Version](https://img.shields.io/github/go-mod/go-version/lightrlabs/lightr?filename=engine/go.mod&color=00add8)](engine/go.mod)
[![CI](https://github.com/lightrlabs/lightr/actions/workflows/dev.yml/badge.svg)](https://github.com/lightrlabs/lightr/actions/workflows/dev.yml)
[![License](https://img.shields.io/badge/license-Apache--2.0%20%2F%20Commercial-2da44e)](LICENSE)

> **Production installs pull exclusively from official stable releases on `light`.**  
> The `dev` branch publishes rolling pre-releases (`prerelease: true`, never marked latest) for testing only.

---

## Component Readiness

| Component | Status | Notes |
| --- | --- | --- |
| **Engine Control Plane** | Active · Ready | Single static Go binary (`CGO_ENABLED=0`) for Linux `amd64` and `arm64` |
| **Decoupled Panel Workspace** | Scoped · Upcoming | Reserved workspace; frontend source not yet scaffolded |
| **State Store** | Active · Ready | Embedded SQLite in WAL mode with 38 normalized tables and enforced foreign keys |
| **Reverse Proxy & TLS** | Active · Ready | Automated HTTPS routing, DNS/CAA verification, and authenticated preview URLs |

---

## Core Capabilities

- **Runtime & Builds** — Multi-engine source builds, zero-IP internal service codes, dynamic port discovery, and transactional major database upgrades.
- **Security & Auth** — Atomic first-time onboarding with permanent signup lock, passkeys, TOTP 2FA with recovery codes, BYOK OAuth/OIDC with JWKS verification, org-scoped roles, HKDF-separated AES-256-GCM encryption with AAD, live log secret redaction, and immutable audits.
- **Host Defense** — Firewall ruleset compiler, critical-port lockout guard, timed deadman auto-rollback, dual-layer IP/IPv6-subnet and account brute-force protection, and outbound SSRF guards.
- **Backups & Recovery** — Scheduled S3-compatible and local backups, passphrase-wrapped full-system archives with verify-before-prune retention, same-server emergency rollback, fresh-server disaster recovery, and pinned-TLS 1:1 live migration.
- **Control Plane** — REST API with OpenAPI 3.1 spec, uniform pagination, strict DTOs, real-time workspace event bus, live log/telemetry streams, and interactive terminal and database console WebSockets.

---

## Branch & Release Policy

Version files (`VERSION`, `engine/VERSION`, `panel/VERSION`) are human-controlled and verified for exact parity in CI — no automated bot commits ever modify either branch.

| Branch | Purpose | Release Behavior |
| --- | --- | --- |
| `dev` | Active development, PRs, and integration testing | Embeds `<VERSION>-dev.<run>.<sha>` via `-ldflags` and updates a rolling GitHub **Pre-Release** (`prerelease: true`, `make_latest: false`) |
| `light` | Production release branch updated strictly via reviewed merges from `dev` | Embeds confirmed `v<VERSION>` via `-ldflags`, signs `amd64` and `arm64` binaries + paired manifests, and publishes the official GitHub **Latest Release** (`prerelease: false`, `make_latest: true`) |

Semantic versioning rules (`MAJOR.MINOR.PATCH`):

- **`x.x.N`** — Minor tweaks, fixes, or documentation updates.
- **`x.N.x`** — Major change on a single side (`engine` **or** `panel`).
- **`N.x.x`** — Major change affecting both sides (`engine` **and** `panel`).

PRs targeting `light` are automatically gated: any code change under `engine/` or `panel/` requires an updated `VERSION` and a matching `## <VERSION>` entry in [changelog.md](docs/engine/changelog.md).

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
| [Schema](docs/engine/schema.md) | 38-table normalized SQLite schema and cascades |
| [Security](docs/engine/security.md) | Encryption, auth hardening, firewall, and SSRF guards |
| [Operations](docs/engine/operations.md) | Backups, recovery, upgrades, and live migration |
| [Updates](docs/engine/updates.md) | Signed paired manifests, pre-build gate, and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, telemetry, event bus, and WebSockets |
| [License](docs/engine/license.md) | Open-core free vs commercial enterprise capabilities |
| [Changelog](docs/engine/changelog.md) | Structured release history |
| [Versioning](docs/version.md) | Branch roles and SemVer rules |
| [Panel Status](docs/panel/status.md) | Current status of the reserved frontend workspace |

---

## Contributors

All pull requests land on `dev` first. View verified contributors on [GitHub Contributors](https://github.com/lightrlabs/lightr/graphs/contributors).

---

## License

Dual-licensed open-core model: the core engine is free and open-source under **Apache 2.0**, and isolated commercial enterprise extensions require an active signed license key. See [LICENSE](LICENSE) and [docs/engine/license.md](docs/engine/license.md).
