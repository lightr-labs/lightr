# lightr

A self-hosted Linux deployment engine compiled into a single static binary. Zero CGo, zero external databases, zero runtime bloat.

<!-- LIGHTR:VERSION:START -->
**Version:** `0.1.2` · **Release branch:** `light` · **Development branch:** `dev` · **Schema:** 38 tables (SQLite WAL)
<!-- LIGHTR:VERSION:END -->

---

## Why lightr

Most self-hosted platforms trade simplicity for a stack of background services, heavyweight runtimes, and fragile upgrade scripts. lightr puts the entire control plane inside one statically linked Go binary backed by SQLite, native container orchestration, and an automated reverse proxy.

- **One binary, minimal footprint** — runs directly under systemd with strict sandboxing.
- **Zero-trust by default** — domain-separated HKDF keys, AES-256-GCM with row/column AAD, Argon2id, passkeys, TOTP, and dual-layer brute-force protection.
- **Zero-data-loss operations** — transactional major database upgrades, passphrase-wrapped full-system backups, automatic emergency rollback, and pinned-fingerprint 1:1 live server migration.
- **No silent surprises** — updates are manual-only, cryptographically signed, and lockstep-paired with the frontend.

---

## Capabilities

| Area | What ships today |
| --- | --- |
| **Runtime & Routing** | Multi-engine builds (`dockerfile`, `railpack`, `nixpacks`, `buildpacks`, `static`, `image`), zero-IP internal service codes, dynamic port discovery, automatic HTTPS via reverse proxy Admin API, DNS/CAA verification, and authenticated preview URLs. |
| **Identity & Access** | Atomic first-time onboarding with permanent signup lock, email/username login, passkeys, TOTP 2FA with recovery codes, BYOK OAuth/OIDC with JWKS verification, organization-scoped teams and invites, pairing secrets, and single-prompt login URLs. |
| **Security & Firewall** | Host firewall ruleset compiler, critical-port lockout guard, timed deadman auto-rollback, dual-layer IP/IPv6-subnet and account brute-force tracking, SSRF guards, live log secret redaction, immutable audit log, and platform-level security scanning. |
| **Backups & Recovery** | Scheduled S3-compatible and local backups, passphrase-wrapped full-system archives with timeline and verify-before-prune retention, same-server rollback, fresh-server disaster recovery, and pinned-TLS server-to-server live migration. |
| **Control Plane** | REST API with OpenAPI 3.1 spec, uniform pagination, strict DTOs, organization-scoped event bus, live log and telemetry streams, and interactive terminal/database console WebSockets. |

---

## Repository Layout

Updated automatically from tracked files whenever `dev` merges into `light`.

<!-- LIGHTR:TREE:START -->
```text
├── .github/
│   └── workflows/
├── docs/
│   ├── engine/
│   ├── panel/
│   ├── policy.md
│   └── version.md
├── engine/
│   ├── api/
│   ├── audit/
│   ├── auth/
│   ├── backup/
│   ├── blueprint/
│   ├── build/
│   ├── caddy/
│   ├── cluster/
│   ├── cmd/
│   ├── config/
│   ├── core/
│   ├── cron/
│   ├── crypto/
│   ├── dns/
│   ├── docker/
│   ├── enterprise/
│   ├── files/
│   ├── git/
│   ├── jobs/
│   ├── migrate/
│   ├── monitor/
│   ├── notify/
│   ├── shield/
│   ├── system/
│   ├── tests/
│   ├── VERSION
│   ├── go.mod
│   └── go.sum
├── panel/
│   ├── README.md
│   └── VERSION
├── .gitignore
├── CONTRIBUTING.md
├── LICENSE
├── README.md
├── SECURITY.md
└── VERSION
```
<!-- LIGHTR:TREE:END -->

---

## Branch & Version Model

Production installations pull exclusively from official signed releases on **`light`**. All active work lands on **`dev`** first.

| Branch | Role | Versioning |
| --- | --- | --- |
| `dev` | Active development and CI checks. Never used for production installs. | Automatic (`<base>-dev.<run>.<sha>`) |
| `light` | Production release branch updated only by merging from `dev`. | File-based, synced across `VERSION`, `engine/VERSION`, `panel/VERSION`, and `README.md` |

Release version increments follow `MAJOR.MINOR.PATCH`:

| Segment | When it changes |
| --- | --- |
| `x.x.N` | Minor tweaks, fixes, or documentation updates |
| `x.N.x` | Major change affecting a single side (`engine` **or** `panel`) |
| `N.x.x` | Major change affecting both sides (`engine` **and** `panel`) |

When `dev` merges into `light`, release automation synchronizes the same version into all three `VERSION` files, refreshes the version and tree blocks in this README, builds signed `amd64` and `arm64` static binaries, and publishes the release.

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

| Document | Contents |
| --- | --- |
| [Overview](docs/engine/overview.md) | Engine architecture and subsystems |
| [API](docs/engine/api.md) | REST endpoints, pagination, and response contracts |
| [Schema](docs/engine/schema.md) | 38-table normalized SQLite schema and relationships |
| [Security](docs/engine/security.md) | Encryption, auth hardening, firewall, and SSRF defenses |
| [Operations](docs/engine/operations.md) | Backups, recovery, upgrades, migration, and runtime safety |
| [Updates](docs/engine/updates.md) | Signed paired manifests, pre-build gate, and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, telemetry, event bus, and interactive WebSockets |
| [License](docs/engine/license.md) | Open-core free vs commercial enterprise capabilities |
| [Changelog](docs/engine/changelog.md) | Structured release history |
| [Versioning](docs/version.md) | Branch roles and version synchronization rules |
| [Panel Status](docs/panel/status.md) | Current status of the decoupled frontend workspace |

---

## License

Dual-licensed under an open-core model. The core engine is free and open-source under **Apache 2.0**. Isolated commercial enterprise extensions require an active signed license key. See [LICENSE](LICENSE) and [docs/engine/license.md](docs/engine/license.md).
