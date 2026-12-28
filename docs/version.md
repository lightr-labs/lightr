# Versioning

This repository keeps three synchronized version files (`VERSION`, `engine/VERSION`, and `panel/VERSION`) as the single source of truth across the three-branch release pipeline (`test` → `beta` → `rc`) and immutable stable production releases (`channel: light`).

## Version Bump Policy (`MAJOR.MINOR.PATCH`)

All three `VERSION` files stay in exact SemVer parity with zero automated bot commits or pushes back to any branch:

- **Patch (`X.Y.Z+1`)**: Minor tweaks, fixes, refactors, docs, or routine updates (e.g. `1.12.34 → 1.12.35`).
- **Minor (`X.Y+1.0`)**: Major changes (`feat:`, `feat(scope):`, `type!:`, or `BREAKING CHANGE`) touching a **single side** (`engine/` or `panel/` only). Resets `Z` to `0` (e.g. `1.12.34 → 1.13.0`).
- **Major (`X+1.0.0`)**: Major changes touching **both sides** (`engine/` and `panel/` together). Resets both `Y` and `Z` to `0` (e.g. `1.12.34 → 2.0.0`).

Each dot-separated segment (`X`, `Y`, `Z`) is an independent non-negative integer, never a decimal fraction (`1.9.9 → 1.9.10` for patch, `1.9.9 → 1.10.0` for minor). Bumping a higher segment always resets all lower segments to `0`.

On pull requests targeting `rc` (and pushes to `rc`), CI verifies exact parity across all three files and enforces the bump scope against the latest stable tag (`^v[0-9]+\.[0-9]+\.[0-9]+$`).

Unbuilt local Go runs default safely to `0.0.0-dev`.

## Three-Branch Release Flow (`test` → `beta` → `rc`)

- **`test` (`.github/workflows/test.yml`)**: Unversioned CI verification only — runs on push to `test` and PRs targeting `test`, `beta`, or `rc`. Runs `go vet`, `-race` tests, and static Linux `amd64`/`arm64` build checks (`test-<short_sha>`) with **no versioned tags or GitHub Releases** on `test`. Version parity/scope checks run exclusively for `beta` and `rc` PRs and releases.
- **`beta` (`.github/workflows/beta.yml`)**: Runs on push to `beta`. Verifies 3-file parity, runs `go vet` and `-race` tests, builds static Linux `amd64`/`arm64` binaries injecting `<VERSION>-beta`, emits checksums and manifest (`"channel": "beta"`), and publishes/updates `v<VERSION>-beta` (`prerelease: true`, `make_latest: false`).
- **`rc` (`.github/workflows/rc.yml`)**:
  - **RC Pre-Release**: On push to `rc` (or manual dispatch with `promote_stable=false`), verifies parity and version progression, runs `go vet` and `-race` tests, builds static Linux `amd64`/`arm64` binaries injecting `<VERSION>-rc`, emits checksums and manifest (`"channel": "rc"`), and publishes/updates `v<VERSION>-rc` (`prerelease: true`, `make_latest: false`).
  - **Stable Promotion**: Exclusively from `rc` via manual workflow dispatch with `promote_stable=true`, verifies parity, refuses to overwrite any existing `v<VERSION>` tag, signs static Linux `amd64`/`arm64` binaries injecting clean `<VERSION>` (`Channel=light`), emits signed manifest (`"channel": "light"`), and publishes immutable `v<VERSION>` (`prerelease: false`, `make_latest: true`).

No existing release or tag is ever deleted.

## Automatic Build-to-Build Changelog

Every release across `test`, `beta`, `rc`, and stable promotion resolves the previous tag for that channel (falling back to the latest stable tag or initial commit) and runs `.github/actions/release-notes/generate.sh` to produce:

- Exact build transition (`<prev_tag> → <new_tag>` and channel/commit SHA).
- **Changes by Area** table (`Engine`, `Panel`, `Workflows & Infra`, `Docs`) with file counts and `+insertions / -deletions`.
- Grouped commit summary (`Breaking Changes`, `Features`, `Fixes`, `Improvements & Refactors`, `Workflows, Docs & Maintenance`).
- Direct GitHub compare link (`<prev_tag>...<new_tag>`) and deduplicated contributors list.

The generated changelog is attached directly to the GitHub Release body and written to `$GITHUB_STEP_SUMMARY`.

## Strict Production Install Guard

Production installers (`setup/install.sh`) and the engine self-updater enforce all three checks so production hosts can never pull `test`, `beta`, or `rc` artifacts:

1. Query only GitHub `/releases/latest` (natively excluding all `prerelease: true` builds).
2. Reject any tag or version that does not strictly match `^v[0-9]+\.[0-9]+\.[0-9]+$` (blocking `-test`, `-beta`, `-rc`, `-dev`, and all pre-release suffixes).
3. Reject any release manifest whose `"channel"` field is not explicitly `"light"`.
