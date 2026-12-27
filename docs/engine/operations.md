# Operations

## Backups & S3 Storage (`engine/backup/`)

- Supports **Cloudflare R2**, **Amazon S3 / S3-compatible** (including MinIO and B2), and **Local** disk targets stored in `providers` (`kind="storage"`). Cloudflare R2 defaults `region="auto"`; MinIO forces path-style addressing (`s3.go`).
- `GET /v1/backups/runs/{id}/download` allows `admin`+ download of local backup archives with path traversal confinement and `Cache-Control: no-store`.
- PostgreSQL and pgvector volume mounts (`engine/docker/dbs.go`, `DBVolumePath`) automatically use `/var/lib/postgresql` for major version **>= 18** (`postgres:18`, `postgres:19`, `pgvector:pg18`, `pgvector:pg19`) and `/var/lib/postgresql/data` for major version **<= 17**.
- Database containers keep `CapDrop: ["ALL"]` and add strictly `DBMinimalCaps` (`CHOWN`, `DAC_OVERRIDE`, `FOWNER`, `SETGID`, `SETUID`) so official `postgres`/`mariadb`/`mysql`/`mongo` entrypoints can initialize `/run/postgresql` and data directories before dropping privileges, while keeping `NET_RAW`, `SYS_ADMIN`, and `SYS_PTRACE` dropped.
- Reconciler (`engine/system/reconcile.go`) maps Docker inspect fields through `docker.MapContainerState` to report honest `running`, `restarting`, `crashloop` (exit code != 0 with >= 3 restarts or OOMKilled), `failed`, or `stopped` states rather than marking crash-looping containers as `running`.
- Caddy persists certificate storage on disk, keeps `automatic_https.disable=false` with `:80` and `:443` listeners, and exposes loopback admin API (`127.0.0.1:2019`). Port `80`/`443` conflicts and missing Cloudflare DNS-01 plugins are surfaced directly through `POST /v1/domains/{id}/tls/retry` and sync errors.
- Live database version catalog (`engine/docker/dbtags.go`) caches official Docker Hub non-Alpine tags for `18h` and falls back cleanly to late-2026 defaults when offline or rate-limited.
- `TestStorage` verifies credentials using `HeadBucket` plus a temporary `PutObject`/`DeleteObject` probe.
- `SnapshotState` uses SQLite `VACUUM INTO` for a hot, crash-consistent copy of `state.db` packaged with `config.yaml` (excluding `master.key` unless explicitly requested).
- `DumpDB` supports `postgres`/`pgvector` (`pg_dump`), `mysql` (`mysqldump`), `mariadb` (`mariadb-dump`), `mongo` (`mongodump --archive`), `redis` (`redis-cli --rdb`), `valkey` (`valkey-cli --rdb`), and `clickhouse` (`clickhouse-client`).
- Database specs (`docker/dbs.go`) cover `postgres`, `pgvector`, `mysql`, `mariadb`, `redis`, `valkey`, `mongo`, and `clickhouse`, with optional self-signed ECDSA TLS certs generated when `expose_external` and `tls_enabled` are true (`docker/tls.go`).
- Native deterministic connection strings (`docker.BuildDBConnections` driven by the unified `dbEngines` registry) emit both internal private-network URIs (never forcing `?sslmode=require` or TLS schemes on plaintext private Docker links) and external public-access URIs (attached custom domain + allocated external port, or detected public IPv4 + allocated external port; TLS params/schemes added only when `tls_enabled` is true):
  - **PostgreSQL / pgvector**: `postgresql://<user>:<pass>@<host>:<port>/<db>` (external TLS appends `?sslmode=require`; fallback env `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`; default port `5432`; CLI `psql`; dump `pg_dump`)
  - **MySQL**: `mysql://<user>:<pass>@<host>:<port>/<db>` (external TLS appends `?tls=true`; fallback env `MYSQL_USER`, `MYSQL_PASSWORD`, `MYSQL_ROOT_PASSWORD`, `MYSQL_DATABASE`; default port `3306`; CLI `mysql`; dump `mysqldump`)
  - **MariaDB**: `mysql://<user>:<pass>@<host>:<port>/<db>` (external TLS appends `?tls=true`; fallback env `MARIADB_USER`, `MARIADB_PASSWORD`, `MARIADB_ROOT_PASSWORD`, `MARIADB_DATABASE`; default port `3306`; CLI `mariadb`; dump `mariadb-dump`)
  - **ClickHouse**: native `clickhouse://<user>:<pass>@<host>:9000/<db>` and HTTP `http://<user>:<pass>@<host>:8123/<db>` (external TLS uses `https://`; fallback env `CLICKHOUSE_USER`, `CLICKHOUSE_PASSWORD`, `CLICKHOUSE_DB`; CLI/dump `clickhouse-client`)
  - **Redis / Valkey**: `redis://:<pass>@<host>:<port>/0` or `redis://<host>:<port>/0` when passwordless (external TLS uses `rediss://`; fallback env `REDIS_PASSWORD` / `REDISCLI_AUTH` / `VALKEY_PASSWORD`; default port `6379`; CLI `redis-cli` / `valkey-cli`)
  - **MongoDB**: `mongodb://<user>:<pass>@<host>:<port>/<db>?authSource=admin` (external TLS appends `&tls=true`; fallback env `MONGO_INITDB_ROOT_USERNAME`, `MONGO_INITDB_ROOT_PASSWORD`, `MONGO_INITDB_DATABASE`; default port `27017`; CLI `mongosh`; dump `mongodump`)
- SQL Query Workbench (`POST /v1/services/{id}/query`) uses `buildDBConnection` (including container env fallback for legacy containers) and supports tabular column/row TSV output across **PostgreSQL, pgvector, MySQL, MariaDB, and ClickHouse**, plus raw command execution for **Redis, Valkey, and MongoDB**.
- Optional archive encryption uses AES-256-GCM (`EncryptFile`/`DecryptFile`) bound to `jobs:artifact_key:<job-id>`, and records `size_bytes` and `sha256` on the `jobs` row.
- `Restore` downloads from object storage or local disk, verifies SHA-256 strictly, decrypts if `.enc`, and restores into the target database container.
- `Prune` retains the newest `retention` succeeded backup jobs per schedule and removes older remote/local artifacts and DB rows.

## Cron Schedules (`engine/cron/`)

- Powered by `gocron/v2` with `WithSingletonMode(gocron.LimitModeReschedule)` so overlapping runs never stack (`engine.go`).
- `Validate` enforces 5-field cron expressions.
- Supports `backup`, `state`, `exec` (inside active container), and `oneoff` (`AutoRemove: true` ephemeral container with `256 MiB` RAM, `0.5` CPU, `128` PIDs) (`runner.go`).
- Fires `cron.failed` notifications on failure or non-zero exit.

## Notifications & Transactional Email (`engine/notify/`, `engine/email/`)

- Non-blocking bounded async queue (`256` events, `2` workers) with 3-attempt quadratic backoff retry (`dispatch.go`).
- Supports `discord`, `slack`, `telegram`, `email` (dedicated Resend HTTP API subsystem with encrypted `email_configs`, per-event `email_preferences`, and durable `email_logs` retry outbox; SMTP fallback via notify), and HMAC-SHA256 signed `webhook` (`X-Lightr-Event`, `X-Lightr-Signature-256`) (`channels.go`).
- Event constants: `deploy.success`, `deploy.failed`, `backup.success`, `backup.failed`, `container.crashed`, `container.oom`, `disk.high`, `system.boot`, `cron.failed`, plus email workflow events (`team.invite`, `team.role_updated`, `team.member_removed`, `auth.password_reset`, `auth.verification`, `auth.mfa_changed`, `auth.bruteforce`, `deploy.succeeded`, `database.lifecycle`, `tls.failed`, `tls.expiring`, `dns.mismatch`, `host.resource_high`, `firewall.rollback`, `migration.status`).

## Monitoring (`engine/monitor/`)

- Active HTTP/TCP probing checks running services and verified domains (HTTPS status, latency ms, TLS expiry days remaining).
- Tracks sustained threshold breaches (`breach_window`), hysteresis recovery margin, cooldown deduplication, consecutive probe failures (`service.down` / `service.recovered`), and SSL expiry milestones (`14`, `7`, and `3` days).
- Retains `raw` 60s metrics for `24h`, rolls older raw rows hourly into 15-minute `rollup` rows retained for `7d`, and prunes expired rows automatically.

## Metrics & Reconciler (`engine/system/`)

- `Collector` samples host metrics every `60s` into `metrics`, prunes samples older than `24h` hourly, and emits `disk.high` (30-minute cooldown) when root or `data_dir` disk usage exceeds `85%`.
- `Reconciler` runs an initial non-blocking `caddy.Sync`, waits asynchronously for Docker to respond, starts stopped containers with `state="running"`, and repeats every `5m`.
- Docker event watcher (`docker/events.go`) monitors `die` and `oom` events, skipping intentional stops recorded by `lightr`.

## Systemd Unit (`engine/deploy/lightr.service`)

- `ExecStart=/usr/local/bin/lightr serve --config /etc/lightr/config.yaml`
- `Type=notify`, `WatchdogSec=30s`
- `After=network-online.target`, `Wants=network-online.target docker.service caddy.service`
- `Restart=always`, `RestartSec=1s`, `StartLimitIntervalSec=0`, `OOMScoreAdjust=-900`, `LimitNOFILE=65536`

## Installer & Bundle (`setup/`)

- `install.sh`: Hardened Bash script (`set -euo pipefail`) checking root, Linux (`amd64`/`arm64`), and systemd; waits for Ubuntu/Debian `apt`/`dpkg` locks; installs Docker + Compose plugin, `railpack`, and native Caddy (bootstrapped with loopback admin API on port `2019`); prompts via `/dev/tty` (with `LIGHTR_HOST`, `LIGHTR_EMAIL`, `LIGHTR_UI_ORIGIN`, `LIGHTR_SKIP_DNS_CHECK` overrides) with zero Git config prompts; installs binary and unit, runs `lightr init`, starts services, and checks `/healthz`.
- `bundle.sh`: Cross-compiles `CGO_ENABLED=0 GOOS=linux GOARCH=<arch> go build -trimpath -ldflags="-s -w -X main.Version=<version>" ./cmd` and packs `lightr`, `lightr.service`, and `install.sh` into a self-extracting Bash script (`install/dist/lightr-linux-<arch>.run`) using a single-quoted base64 `tar.gz` heredoc.

## Tests (`engine/tests/`)

All Go tests live exclusively inside `engine/tests/` and run via `go test -race -timeout 150s ./tests/...`. Verified coverage spans the **40-table** normalized schema, flat org-scoped projects/apps and databases, FK cascades, transactional Resend email outbox and retry logic, official Docker Hub DB tag resolver and PG 18+ mount paths, unified 8-engine URI/env-fallback/query command generation, bounded query TSV parsing across SQL engines, strict DTO redaction, HKDF subkeys and streaming AES-256-GCM backup encryption, Argon2id/TOTP/WebAuthn/OIDC/BYOK auth flows, multi-org teams and atomic moves, canonical bind allowlists, gzip bomb caps, sandbox `O_NOFOLLOW`/mode guards, WebSocket origin locking, live secret redaction, expanded SSRF/SMTP/CAA/cluster proxy hardening, CSRF Origin enforcement, fail-closed `rate_limit`, and concurrent job streaming.

## Operational Reliability Guards

- **Janitor & Logs**: `system.Janitor` queries all active (`running`/`queued`) jobs without a fixed row cap and applies a 1-hour grace period before deleting orphaned build directories. `system.StreamAccessLogs` seeks to a bounded tail window on large files and detects log rotation/truncation automatically.
- **Cron & Queues**: `cron.Engine` validates timezones with `time.LoadLocation`, prevents overlapping manual triggers per schedule, applies `timeout` to backup schedules, and propagates daemon shutdown context. `jobs.Queue` validates job IDs, detaches queued work from request contexts, releases its mutex before disk/DB cancellation updates, and confines streamed log paths inside the logs directory.
- **CLI Safety**: `lightr reset-password` uses `--password-stdin` or generates a one-time random temporary password instead of accepting a plaintext `--password` flag. `lightr doctor` fails loudly if the master key cannot be loaded.

## Zero-Data-Loss Upgrades & Build Cache Cleanup

- **Upgrade Engine**: `POST /v1/services/{id}/upgrade/preflight` classifies target upgrades (`major_db`, `minor_db`, `app`, `compose`). Major database upgrades run a 5-step pipeline (`docker.RunMajorDBUpgrade`): verified logical dump, fresh isolated target volume + candidate container without live internal alias, readiness wait, real `backup.BuildRestoreCommand` restore + verification, and atomic `SwapAlias` cutover with timed old-volume quarantine (`quarantine_hours`, default `24h`). Any pre-cutover failure deletes only the candidate container/volume and leaves the source database untouched.
- **Cache & Disk Watermark Policy**: `GET`/`PUT`/`POST /v1/system/cleanup` manages global retention settings (`build_cache_max_mb`, `build_cache_max_age_hours`, `build_image_retention`, `build_dir_max_age_hours`, `disk_watermark_pct`, `quarantine_hours`, `log_retention_days`, `log_max_mb`) and inspects reclaimable disk usage. Automated pruning skips BuildKit cache and build dirs while `build.Semaphore.IsActive()` reports active concurrent builds.

## Release Gate, Manual Updates, and Build Retention

- **Manual-Only Updates**: Binary update checks, downloads, rollbacks, and restarts execute strictly on explicit manual action. Automatic background fetching and self-updating are disabled. Status inspection reports whether a retained previous binary is available for atomic rollback.
- **Backend-Gated Frontend Releases**: The backend defaults to allowlist mode and denies unapproved or newer-than-backend frontend releases until explicitly permitted by a platform owner. An authenticated handshake reports backend version, capability contract, and permission state. Normal data endpoints, deploy triggers, and push webhooks block unpermitted releases with an explicit upgrade-required lock state before any mutation occurs. Continuous integration workflows verify the backend release gate prior to promotion.
- **Inside-App Build Retention**: Each application keeps a versioned history of completed builds indicating which build is active and which builds are pinned. When automatic pruning is disabled, historical build records and image artifacts are retained so earlier builds can be activated on demand. When automatic pruning is enabled, the active build, configured retention window, and all pinned builds are preserved.
- **Full-Instance Live Migration**: Source servers export a consistent checkpointed snapshot including relational state, encryption material, configuration, mounts, volumes, and custom certificates, then expose a temporary single-use direct transport listener bound to an ephemeral certificate whose exact fingerprint is encoded in a one-time Migration Key. Destination servers must be completely fresh with zero users and zero workloads; preflight checks verify architecture compatibility and disk safety margins before transfer, every extracted entry is checksum-verified in staging before atomic placement, and the source listener closes upon acknowledgment.
- **Structured Backup Discovery and Safe Restore**: Archives follow a deterministic scope, entity, engine, UTC timestamp, and encryption indicator layout accompanied by integrity manifests. Discovery scans both local and remote storage and classifies malformed, incomplete, orphaned, unencrypted, and external items without failing. Pre-restore analysis separates hard blocking conditions (empty archive, checksum mismatch, missing encryption key, insufficient disk space) from non-blocking warnings (engine mismatch, major version mismatch, destructive overwrite, flagged status) that require explicit operator confirmation.
- **Host Firewall, Brute-Force Jail, and Deadman Recovery**: Host firewall policy defaults to deny inbound while preserving loopback, established connections, management ingress, web ingress, and container bridge forwarding. Updates check for accidental critical-port closure and arm an automatic timed rollback timer until explicitly confirmed. Failed authentication attempts feed an escalating brute-force jail honoring permanent allowlist immunity, paired with local emergency console commands for status inspection, denylist removal, and safe policy reset.
- **Dual-Layer Repeated-Attempt Protection**: Failed attempts are tracked simultaneously by source network (grouping IPv6 clients by configurable subnet prefix) and by normalized target account across password login, two-factor verification, recovery code redemption, invite redemption, key validation, migration key verification, and host shell login failures. Accounts enter temporary progressive cooldowns rather than permanent lockouts, abusive sources escalate to expiring firewall ban entries while exempting allowlisted hosts and verified edge proxies, active state stays bounded and persists across daemon restarts, verified sign-in clears consecutive account failures, and local emergency recovery and single-prompt login clear active account cooldowns.
- **Full-System Backup, Timeline, and Retention**: Full-system backups capture consistent online database snapshots, managed workloads, mounts, volumes, custom certificates, settings, and firewall state inside one self-describing streaming authenticated archive whose embedded key material is wrapped via memory-hard key derivation from a recovery passphrase. Cron-based and manual triggers update a chronological timeline summary. Retention applies strict verify-before-prune oldest-first deletion only after a new backup verifies, always protects pinned snapshots and the last remaining verified backup, and keeps index metadata when remote deletion fails.
- **Same-Server and Fresh-Server Full-System Restore**: Same-server restore runs a dry-run analyzer checking integrity, passphrase unwrapping, free space, and compatibility warnings, creates a mandatory local emergency safety snapshot before touching live state, performs atomic extraction with database integrity and foreign-key verification, and rolls back automatically on any mid-restore failure. Fresh-server disaster recovery is restricted strictly to uninitialized hosts with zero users and zero workloads, accepts either a direct archive upload or temporary remote storage credentials with auto-discovery, refreshes local node metadata, and returns a list of domains requiring DNS updates.
- **Lockstep Paired Release Orchestration**: Updates never run automatically in the background. Manual checks verify a signed paired release manifest binding one backend version, protocol revision, binary integrity metadata, and one exact frontend release identifier. Single-action lockstep updates execute strictly in order: manifest verification, pre-update safety snapshot, signed backend binary upgrade, post-update integrity and health check, release gate unlock for the exact paired frontend identifier, and optional guarded deployment trigger hook execution. During the brief transition window, active sessions using the previous paired frontend release remain permitted under a syncing status. If verification fails or rollback is requested, both the previous backend binary and the previous paired frontend release gate are restored cleanly.
