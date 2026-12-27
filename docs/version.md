# Versioning

This repository uses three human-controlled version files (`VERSION`, `engine/VERSION`, and `panel/VERSION`) as the single source of truth, paired with zero-bot-commit dual-channel releases separating rolling `dev` pre-releases from immutable `light` production releases.

## Predefined Bump Policy (`MAJOR.MINOR.PATCH`)

All three files (`VERSION`, `engine/VERSION`, and `panel/VERSION`) must always contain the exact same valid `X.Y.Z` SemVer string. No automated bot commits modify either branch.

- **Patch (`X.Y.Z+1`)**: Minor tweaks, small improvements, bug fixes, or routine code changes.
- **Minor (`X.Y+1.0`)**: Major tweaks or significant new features affecting a **single side** (`engine/` or `panel/` only).
- **Major (`X+1.0.0`)**: Major tweaks affecting **both sides** (`engine/` and `panel/` together).

On pull requests targeting `light`, CI compares changed paths against the latest stable tag (`^v[0-9]+\.[0-9]+\.[0-9]+$`) and verifies:

- When code under `engine/` or `panel/` changed since the latest stable tag, `VERSION` must be strictly greater than that tag.
- Major commit markers (`feat:`, `feat(scope):`, `type!:`, or `BREAKING CHANGE`) touching both `engine/` and `panel/` require a **MAJOR** bump (`X+1.0.0`).
- Major commit markers touching a single side (`engine/` or `panel/`) require at least a **MINOR** bump (`X.Y+1.0`).
- The PR summary displays: `Merging dev into light will release light <VERSION> (tag v<VERSION>)`.

Unbuilt local Go runs default safely to `0.0.0-dev`.

## Branch Roles

- **`dev` (Rolling Pre-Releases)**: Reads exact `<VERSION>` from root `VERSION`, injects `<VERSION>-dev` plus the short commit SHA via Go linker flags, emits a manifest declaring `"channel": "dev"` and `"version": "<VERSION>-dev"`, publishes or updates rolling pre-release `v<VERSION>-dev` (title `dev <VERSION>`, `prerelease: true`, `make_latest: false`), and removes older superseded `*-dev` pre-releases and tags.
- **`light` (Production Releases)**: Verifies exact parity across `VERSION`, `engine/VERSION`, and `panel/VERSION`, reads confirmed `<VERSION>`, injects clean `<VERSION>` plus commit metadata via linker flags, builds signed static Linux `amd64` and `arm64` binaries, emits a signed manifest declaring `"channel": "light"` and `"version": "<VERSION>"`, creates immutable tag `v<VERSION>` (title `light <VERSION>`, `prerelease: false`, `make_latest: true`), and removes the superseded `v<VERSION>-dev` pre-release and tag.

## Triple-Lock Production Install Contract

Production installers (including `install.sh`) and the engine self-updater must enforce all three checks before accepting any release artifact:

1. Query only GitHub `/releases/latest` (natively excluding all `prerelease: true` dev builds).
2. Reject any resolved tag that does not strictly match `^v[0-9]+\.[0-9]+\.[0-9]+$` (blocking `-dev` and all hyphenated pre-release suffixes).
3. Reject any release manifest whose `"channel"` field is not explicitly `"light"`.
