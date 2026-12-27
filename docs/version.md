# Versioning

This repository uses a strict two-branch release model separating automatic development tracking from file-based production releases.

## Branch Roles

- **`dev` (Development Only)**: Active working branch for daily changes and testing. Never installed on production servers. Development version identifiers advance automatically per commit and workflow run.
- **`light` (Main Production Release Branch)**: Official release branch updated strictly through reviewed merges from `dev`. Production server installations and signed update downloads fetch exclusively from official releases published from `light`.

## File-Based Version Control (`light` Branch)

Production releases use `MAJOR.MINOR.PATCH` starting at `0.1.1`:

- **Patch (`x.x.N`)**: Minor tweaks, small improvements, bug fixes, or documentation updates.
- **Minor (`x.N.x`)**: Major changes or significant new capabilities affecting a **single side** only (either the backend control engine alone or the frontend workspace alone).
- **Major (`N.x.x`)**: Major breaking or coordinated changes affecting **both sides** together (backend control engine and frontend workspace together).

## Synchronized Version Records

- Root paired version file records the active combined release version for `light`.
- Backend engine and frontend workspace version files mirror the active paired release version.
- Every official release published from `light` reads the version record, extracts the matching structured changelog section, embeds it inside the signed paired manifest, and publishes synchronized release assets.
