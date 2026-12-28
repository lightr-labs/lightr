# Updates

The update system enforces manual-only, cryptographically verified releases so backend and bundled frontend versions never drift or deploy silently.

## Zero-CI Appliance Release Bundles (`scripts/release.sh`, `install.sh`)

Unified single-host appliance releases package both the static Linux Go engine binary (`CGO_ENABLED=0`) and the Next.js standalone panel bundle into one archive under `dist/releases/<X.Y.Z>/`:

- `lightr-<X.Y.Z>-linux-amd64.tar.gz` (pure `^[0-9]+\.[0-9]+\.[0-9]+$` SemVer, zero pre-release suffix)
- `checksums.txt` (SHA-256)
- `manifest.json` (`version`, `channel`, `released_at`, `commit`, `min_upgrade_version`, `tarball_url`, `sha256`, `size_bytes`, `highlights`)
- `RELEASE_NOTES.md`

`install.sh` downloads into a temporary directory, strictly validates pure `X.Y.Z` SemVer and SHA-256 checksum **before** stopping or replacing `/opt/lightr`, atomically flips `/opt/lightr/current`, preserves `/etc/lightr/config.yaml` and `/var/lib/lightr`, configures a single `lightr.service` unit (`RuntimeDirectory=lightr` `0700`, zero PM2), and checks `http://127.0.0.1:9090/healthz`. Default channel is `stable`.

## Manual-Only Release Control

Silent background fetching, automatic self-updating, and unintended cloud auto-deploys are permanently disabled. Release inspection occurs strictly on explicit operator request. Status reporting clearly displays the active backend version, active paired frontend release identifier, target paired release versions, protocol compatibility revision, structured release notes, and current synchronization state (synced, update available, syncing, or mismatched).

## Signed Paired Release Manifest

Each official release is published as one atomic pair bound inside a cryptographically signed manifest containing:

- Release channel (`"light"` for stable production releases promoted from `rc`, and `"test"`, `"beta"`, or `"rc"` for pre-releases).
- Exact backend release version (`version` and `backend_version`) and short commit SHA.
- Protocol compatibility revision.
- Exact paired frontend release identifier.
- Target binary integrity digest and detached binary signature metadata.
- Structured release summary metadata covering title, date, protocol compatibility, new capabilities, improvements, security hardening, bug fixes, and upgrade notes.

The manifest signature covers every field above, including channel, commit metadata, and embedded release notes. Missing signing keys, missing pair identifiers, invalid digests, unsigned manifests, non-`light` channels, pre-release version suffixes, or any post-signing modification fail verification closed before any upgrade step runs.

## Triple-Lock Production Resolution

Both the engine self-updater and standalone installer enforce three independent checks so production hosts can never pull a `test`, `beta`, or `rc` pre-release:

1. **Latest-Only Resolution**: Query strictly `/releases/latest`, which excludes every `prerelease: true` build.
2. **Strict Stable Tag Check**: Require the resolved tag to match `^v[0-9]+\.[0-9]+\.[0-9]+$` and reject `-test`, `-beta`, `-rc`, `-dev`, or any pre-release or build metadata suffix.
3. **Manifest Channel Lock**: Require the signed manifest to declare `"channel": "light"` before accepting or applying any install or upgrade.

## Lockstep Upgrade Sequence

A single tracked lockstep update runs strictly in sequence and streams every stage live over the job stream and workspace event bus:

1. **Manifest Verification**: Verifies the signed paired manifest and confirms both backend and frontend identifiers form a valid non-downgrading release pair.
2. **Pre-Update Safety Snapshot**: Flushes and captures a local database safety snapshot before modifying any active binary or state.
3. **Backend-First Upgrade**: Downloads and verifies the binary checksum, detached signature, and architecture, retaining the previous verified binary for immediate rollback before performing an atomic swap.
4. **Post-Upgrade Health Verification**: Runs database integrity and readiness checks against the upgraded backend.
5. **Release Gate Unlock**: Records the previous paired pair and unlocks only the exact target paired frontend release identifier once health checks pass.
6. **Optional Encrypted Deploy Hook**: When a platform owner configures an outbound-guarded encrypted frontend deployment trigger hook, the orchestrator dispatches it securely and records the outcome and sync timestamp. Without a configured hook, the paired release stays unlocked with manual redeploy readiness reported clearly.
7. **Graceful Transition Window**: While a triggered frontend build completes, handshakes report syncing state and briefly permit active sessions on the previous paired frontend release so operators are not abruptly disconnected.

## Frontend Pre-Build Gate

Cloud frontend build pipelines run a lightweight pre-build check authenticated by the pairing secret and supplying the candidate frontend release identifier. The backend approves the build only when the candidate matches the currently permitted paired release exactly. Ordinary repository pushes receive an explicit skip decision so unapproved commits never trigger unintended builds or deployments. Any authentication error, unreachable backend, or malformed payload fails closed.

## Coordinated Rollback

If post-upgrade integrity checks fail during a lockstep update, or if an operator triggers rollback after a failed frontend deployment, the system restores the previous verified backend binary, reverts the release gate back to the previous paired frontend identifier, clears any active transition window, returns synchronization state to synced, and emits a rollback event.

## Inside-App Build Version Control

Each managed application retains a versioned history of completed builds showing which build is active and which builds are pinned. When automatic pruning is disabled, historical build records and image artifacts are preserved so operators can inspect and activate earlier builds on demand. When automatic pruning is enabled, the active build, configured retention count, and all pinned builds are protected from deletion.
