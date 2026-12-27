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

`lightr` deploys apps and databases on any Linux VPS with automatic HTTPS, backups, host firewall, and live 1:1 server migration. It ships as one static Go binary (`CGO_ENABLED=0`) with embedded SQLite (WAL), requiring no external database or runtime stack. The engine runs headless over HTTP and WebSockets while the UI lives in a separate decoupled panel.

> `engine/` and `panel/` are active in this workspace. Pre-releases flow through `test` → `beta` → `rc`. Production installs accept only immutable stable releases promoted from `rc`.

## Architecture

```text
Decoupled Panel (UI)
  |  HTTP / WebSockets
  v
lightr Engine  (Single Static Go Binary + SQLite WAL)
  +--> Containers · Reverse Proxy & TLS · Host Firewall · Backups
```

## What lightr Includes

| Area | Built-in capabilities |
| --- | --- |
| **Workloads & Builds** | Source builds (`dockerfile`, `railpack`, `nixpacks`, `buildpacks`, `static`, `image`), internal networking, dynamic port discovery, verified major DB upgrades. |
| **Proxy & TLS** | Automatic HTTPS routing, live DNS/CAA verification, authenticated preview URLs. |
| **Auth & Encryption** | Atomic first-run onboarding with permanent signup lock, passkeys, TOTP 2FA, BYOK OAuth/OIDC (JWKS), HKDF + AES-256-GCM (AAD), log secret redaction, immutable audit logs. |
| **Host Defense** | Automated firewall with critical-port lockout protection and timed deadman rollback, IP/account brute-force limits, outbound SSRF guards. |
| **Backups & Migration** | Scheduled S3/local backups, passphrase-wrapped full archives with verify-before-prune, same-server rollback, fresh-server restore, pinned-TLS 1:1 live migration. |
| **API & Realtime** | Strict-DTO REST API (OpenAPI 3.1), org event bus, live log/telemetry streams, browser terminal and DB console WebSockets. |
| **Storage** | Embedded SQLite (WAL) with 38 normalized tables and enforced foreign keys. |

## Quick Build & Verify

```bash
cd engine
go vet ./...
go test -race -timeout 150s ./tests/...
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags="-s -w" -o lightr ./cmd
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
| [API](docs/engine/api.md) | REST contracts, pagination, and DTOs |
| [Schema](docs/engine/schema.md) | Normalized 38-table SQLite schema |
| [Security](docs/engine/security.md) | Encryption, auth, firewall, SSRF guards |
| [Operations](docs/engine/operations.md) | Backups, recovery, upgrades, migration |
| [Updates](docs/engine/updates.md) | Signed manifests and lockstep upgrades |
| [Streams](docs/engine/streams.md) | Live logs, telemetry, and WebSockets |
| [License](docs/engine/license.md) | Open-core and enterprise scope |
| [Changelog](docs/engine/changelog.md) | Structured release history |
| [Versioning](docs/version.md) | Branch roles and SemVer policy |
| [Policy](docs/policy.md) | Documentation structure rules |
| [Panel Status](docs/panel/status.md) | Decoupled frontend workspace status |

## Dual License

Core deployment, databases, TLS, backups, recovery, migration, firewall, and single-server operations are free under **Apache License 2.0**. Isolated enterprise features (SSO/directory sync, custom RBAC, multi-node orchestration, compliance/SIEM exports, white-label branding, org quotas) require a **Commercial Enterprise License**. See [LICENSE](LICENSE) and [docs/engine/license.md](docs/engine/license.md).

## Contributors

<a href="https://github.com/lightr-labs/lightr/graphs/contributors">
  <img src="https://contrib.rocks/image?repo=lightr-labs/lightr" alt="Contributors" />
</a>

All pull requests target `test` first, then promote through `beta` and `rc`.
