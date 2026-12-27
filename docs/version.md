# Versioning

This repository uses a strict two-branch release model where `dev` automatically advances to the latest version and `light` adopts that exact version upon merge.

## Branch Roles

- **`dev` (Latest Automatic Version)**: Active development branch. Every push automatically bumps the version (or preserves a manually chosen version), syncs `VERSION`, `engine/VERSION`, `panel/VERSION`, and the `README.md` version and tree blocks. Never used for production server installs.
- **`light` (Production Release Branch)**: Stays on its previous released version until `dev` is merged into `light`. On merge, `light` adopts the **exact same version** from `dev` with no extra bump, updates `README.md` and version files identically, tags `v<VERSION>`, and publishes the official signed GitHub Release.

## Version Increment Rules (`MAJOR.MINOR.PATCH`)

- **Patch (`x.x.N`)**: Minor tweaks, small improvements, bug fixes, or documentation updates.
- **Minor (`x.N.x`)**: Major changes or significant new features affecting a **single side** (`engine` or `panel`).
- **Major (`N.x.x`)**: Major breaking or coordinated changes affecting **both sides** (`engine` and `panel` together).

## Synchronized Version Records

- Root `VERSION`, `engine/VERSION`, `panel/VERSION`, and `README.md` always hold the identical active version for their branch.
