# Versioning

This repository tracks synchronized versions across both the backend control engine and the frontend workspace starting from `0.1.1`.

## Version Format (`MAJOR.MINOR.PATCH`)

- **Patch (`x.x.N`)**: Minor tweaks, small improvements, bug fixes, or documentation updates that do not introduce major architectural changes.
- **Minor (`x.N.x`)**: Major changes or significant new capabilities affecting a **single side** only (either the backend control engine alone or the frontend workspace alone).
- **Major (`N.x.x`)**: Major breaking or coordinated changes affecting **both sides** together (backend control engine and frontend workspace together).

## Version Files

- Root paired version records the active combined release version.
- Each application folder maintains its own version file matching the current release pair.
- Automated release packaging reads the version directly from the version record unless explicitly overridden.
