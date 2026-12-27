# Versioning

This repository keeps three synchronized version files (`VERSION`, `engine/VERSION`, and `panel/VERSION`) as the single source of truth across rolling `dev` pre-releases and immutable `light` production releases.

## Automatic Bump Policy on `dev` (`MAJOR.MINOR.PATCH`)

Every push to `dev` automatically updates all three `VERSION` files in lockstep. Patch bumps include `[skip ci]`, while minor and major bumps omit `[skip ci]` (infinite loops are prevented by checking `github.actor != 'github-actions[bot]'`). If a push already updated `VERSION` manually, CI keeps that version instead of double-bumping.

- **Patch (`X.Y.Z+1`)**: Minor tweaks, fixes, refactors, docs, or routine pushes.
- **Minor (`X.Y+1.0`)**: Major changes (`feat:`, `feat(scope):`, `type!:`, or `BREAKING CHANGE`) touching a **single side** (`engine/` or `panel/` only).
- **Major (`X+1.0.0`)**: Major changes touching **both sides** (`engine/` and `panel/` together).

No bot commits ever touch `light`. On pull requests targeting `light`, CI verifies exact parity across all three files, checks the bump scope against the latest stable tag (`^v[0-9]+\.[0-9]+\.[0-9]+$`), and prints: `Merging dev into light will release light <VERSION> (tag v<VERSION>)`.

Unbuilt local Go runs default safely to `0.0.0-dev`.

## Branch Roles

- **`dev` (Rolling Pre-Releases)**: Auto-bumps `VERSION`, `engine/VERSION`, and `panel/VERSION`, injects `<VERSION>-dev` plus the short commit SHA via Go linker flags, emits a manifest declaring `"channel": "dev"` and `"version": "<VERSION>-dev"`, and publishes `v<VERSION>-dev` (title `dev <VERSION>`, `prerelease: true`, `make_latest: false`) with structured release notes (Breaking Changes, Features, Fixes, Improvements & Refactors, CI/Docs/Maintenance, Areas, Compare link, and Contributors). All previous `vX.Y.Z-dev` releases are preserved for history (only the legacy `dev-latest` tag is removed if present).
- **`light` (Production Releases)**: Verifies exact parity across `VERSION`, `engine/VERSION`, and `panel/VERSION`, reads confirmed `<VERSION>`, injects clean `<VERSION>` plus commit metadata via linker flags, builds signed static Linux `amd64` and `arm64` binaries, emits a signed manifest declaring `"channel": "light"` and `"version": "<VERSION>"`, and creates immutable tag `v<VERSION>` (title `light <VERSION>`, `prerelease: false`, `make_latest: true`) with the same structured release notes and contributors summary. Previous releases remain intact for history.

## Triple-Lock Production Install Contract

Production installers (including `install.sh`) and the engine self-updater must enforce all three checks before accepting any release artifact:

1. Query only GitHub `/releases/latest` (natively excluding all `prerelease: true` dev builds).
2. Reject any resolved tag that does not strictly match `^v[0-9]+\.[0-9]+\.[0-9]+$` (blocking `-dev` and all hyphenated pre-release suffixes).
3. Reject any release manifest whose `"channel"` field is not explicitly `"light"`.
