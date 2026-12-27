# Versioning

This repository keeps three synchronized version files (`VERSION`, `engine/VERSION`, and `panel/VERSION`) as the single source of truth across `dev` pre-releases and immutable `light` production releases.

## Deployment & Version Bump Policy (`MAJOR.MINOR.PATCH`)

Every deployment to `dev` bumps all three `VERSION` files in lockstep **before pushing** — zero bot commits and zero `[skip ci]` tags anywhere. Full CI runs on every push.

- **Patch (`X.Y.Z+1`)**: Minor tweaks, fixes, refactors, docs, or routine updates (e.g. `1.12.34 → 1.12.35`).
- **Minor (`X.Y+1.0`)**: Major changes (`feat:`, `feat(scope):`, `type!:`, or `BREAKING CHANGE`) touching a **single side** (`engine/` or `panel/` only). Resets `Z` to `0` (e.g. `1.12.34 → 1.13.0`).
- **Major (`X+1.0.0`)**: Major changes touching **both sides** (`engine/` and `panel/` together). Resets both `Y` and `Z` to `0` (e.g. `1.12.34 → 2.0.0`).

Each dot-separated segment (`X`, `Y`, `Z`) is an independent non-negative integer, never a decimal fraction (`1.9.9 → 1.9.10` for patch, `1.9.9 → 1.10.0` for minor). Bumping a higher segment always resets all lower segments to `0`.

On pull requests targeting `light`, CI verifies exact parity across all three files, checks the bump scope against the latest stable tag (`^v[0-9]+\.[0-9]+\.[0-9]+$`), and prints: `Merging dev into light will release light <VERSION> (tag v<VERSION>)`.

Unbuilt local Go runs default safely to `0.0.0-dev`.

## Branch Roles

- **`dev` (Pre-Releases)**: Verifies exact 3-file parity, runs full CI (`go vet`, `-race` tests, static builds), injects `<VERSION>-dev` plus the short commit SHA via Go linker flags, emits a manifest declaring `"channel": "dev"` and `"version": "<VERSION>-dev"`, and publishes `v<VERSION>-dev` (title `dev <VERSION>`, `prerelease: true`, `make_latest: false`) with structured Bash release notes and contributors. No release or tag is ever deleted.
- **`light` (Production Releases)**: Verifies exact parity across `VERSION`, `engine/VERSION`, and `panel/VERSION`, reads confirmed `<VERSION>`, injects clean `<VERSION>` plus commit metadata via linker flags, builds signed static Linux `amd64` and `arm64` binaries, emits a signed manifest declaring `"channel": "light"` and `"version": "<VERSION>"`, and creates immutable tag `v<VERSION>` (title `light <VERSION>`, `prerelease: false`, `make_latest: true`) with the same structured release notes and contributors summary. No release or tag is ever deleted.

## Triple-Lock Production Install Contract

Production installers (including `install.sh`) and the engine self-updater must enforce all three checks before accepting any release artifact:

1. Query only GitHub `/releases/latest` (natively excluding all `prerelease: true` dev builds).
2. Reject any resolved tag that does not strictly match `^v[0-9]+\.[0-9]+\.[0-9]+$` (blocking `-dev` and all hyphenated pre-release suffixes).
3. Reject any release manifest whose `"channel"` field is not explicitly `"light"`.
