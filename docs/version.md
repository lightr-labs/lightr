# Versioning

This repository uses a strict zero-bot-commit, two-branch release model separating rolling development pre-releases from confirmed production releases.

## Branch Roles

- **`dev` (Rolling Pre-Releases)**: Active development branch. Every push verifies version parity, runs static checks and tests, embeds `<VERSION>-dev.<run>.<sha>` via linker flags, and updates a GitHub pre-release marked non-latest. Never used for production installs.
- **`light` (Confirmed Production Releases)**: Protected release branch updated strictly via reviewed pull requests from `dev`. Pull requests with code changes under `engine` or `panel` must bump version files and include a matching structured entry in the changelog. Merges embed the confirmed `v<VERSION>`, sign static Linux `amd64` and `arm64` binaries plus paired manifests, and publish the official latest release.

## Human-Controlled Version Files

Root `VERSION`, `engine/VERSION`, and `panel/VERSION` are human-controlled and verified for exact parity on every push and pull request. No automated bot commits modify either branch.

## Increment Rules (`MAJOR.MINOR.PATCH`)

- **Patch (`x.x.N`)**: Minor tweaks, small improvements, bug fixes, or documentation updates.
- **Minor (`x.N.x`)**: Major changes or significant new features affecting a **single side** (`engine` or `panel`).
- **Major (`N.x.x`)**: Major breaking or coordinated changes affecting **both sides** (`engine` and `panel` together).
