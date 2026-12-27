# Overview

The backend control engine is written in Go and compiled as a single static Linux binary with zero CGo dependencies. All packages live directly inside the engine module using single-word lowercase names.

## Subsystems

- **Core & Data**: SQLite WAL initializer, embedded forward-compatible migration runner starting from a single consolidated baseline covering 38 normalized relational tables with strict foreign keys and check constraints, environment interpolation, and dependency sorting.
- **Cryptography & Auth**: Domain-separated HKDF subkeys, fail-closed AES-256-GCM authenticated encryption with row/column AAD, chunked streaming backup encryption, live secret redaction, Argon2id with bounded concurrency, TOTP with replay protection, recovery codes, WebAuthn passkeys, BYOK OAuth/OIDC with JWKS verification, organization-scoped invites, bridge secrets, and single-prompt login URLs.
- **Runtime & Routing**: Container lifecycle, canonical bind allowlist, dropped capabilities, zero-IP permanent internal service codes, multi-engine builders, zero-data-loss major database upgrades, reverse proxy compilation and drift checks, DNS/CAA/TLS verification, and protected previews.
- **Safety & Recovery**: Host firewall policy and ruleset compiler, deadman auto-rollback, dual-layer repeated-attempt brute-force protection with progressive cooldowns and subnet bans, pinned-fingerprint 1:1 live migration, passphrase-wrapped full-system backup with timeline and verify-before-prune FIFO retention, same-server emergency rollback, fresh-server disaster recovery, and platform-owner BYOK security scanning.
- **Control Plane & Streams**: Strict response DTOs, organization-scoped authorization, uniform pagination, immutable audit log, real-time workspace event bus, live job/container/domain/telemetry/host logs streams, and interactive terminal and database console WebSockets.
- **Open-Core Licensing**: Isolated commercial enterprise module enforcing offline signature verification, encrypted key storage, 14-day grace-period degradation, optional fail-open revocation checking, and server-side entitlement gates across cluster, identity, role, compliance, branding, and quota endpoints while keeping core single-server operations unrestricted.
