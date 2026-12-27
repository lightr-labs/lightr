# Schema

`engine/core/migrations/001.sql`, `002_avatars.sql`, `003_email.sql`, and `004_org_scoped_resources.sql` define **40 normalized application tables** in SQLite with WAL mode, `busy_timeout=5000`, `synchronous=NORMAL`, and `foreign_keys=ON` enabled on every connection (`engine/core/db.go`).

Migrations are embedded via `//go:embed migrations/*.sql` and executed through `engine/core/migrate.go`, which temporarily disables FK checks around schema table rebuilds and records version state in `goose_db_version`. Baseline `001.sql` creates 38 core tables (including security scan tables), `002_avatars.sql` adds `orgs.logo_url` and `users.avatar_url`, `003_email.sql` adds 3 normalized transactional email tables (`email_configs`, `email_preferences`, `email_logs`), and `004_org_scoped_resources.sql` migrates `services` and `envs` directly onto `org_id` and drops the obsolete `projects` folder table, bringing the schema to **40 application tables**.

`core.DB.WithImmediateTx` provides explicit `BEGIN IMMEDIATE` transactions on pinned connections for race-sensitive writes. Polymorphic `scope_type`/`scope_id` columns are not used; all ownership uses explicit foreign keys.

## Entity Relationships

```mermaid
erDiagram
    orgs ||--o{ members : "org_id (CASCADE)"
    users ||--o{ members : "user_id (CASCADE)"
    orgs ||--o{ projects : "org_id (CASCADE)"
    orgs ||--o{ providers : "org_id (CASCADE)"
    orgs ||--o{ keys : "org_id (CASCADE)"
    orgs ||--o{ envs : "org_id (CASCADE)"
    orgs ||--o{ auth_tokens : "org_id (CASCADE)"
    orgs ||--o{ audits : "org_id (SET NULL)"
    orgs ||--o{ sessions : "org_id (SET NULL)"
    users ||--o{ sessions : "user_id (CASCADE)"
    users ||--o{ user_recovery_codes : "user_id (CASCADE)"
    users ||--o{ passkeys : "user_id (CASCADE)"
    passkeys ||--o{ passkey_transports : "passkey_id (CASCADE)"
    users ||--o{ identities : "user_id (CASCADE)"
    auth_providers ||--o{ identities : "auth_provider_id (CASCADE)"
    users ||--o{ auth_tokens : "user_id (CASCADE)"
    users ||--o{ keys : "user_id (CASCADE)"
    users ||--o{ audits : "user_id (SET NULL)"
    nodes ||--o{ services : "node_id (RESTRICT)"
    nodes ||--o{ metrics : "node_id (CASCADE)"
    providers ||--o{ provider_events : "provider_id (CASCADE)"
    orgs ||--o{ services : "org_id (CASCADE)"
    services ||--o{ services : "parent_id (CASCADE)"
    services ||--o| service_apps : "service_id (CASCADE)"
    services ||--o| service_databases : "service_id (CASCADE)"
    services ||--o| service_composes : "service_id (CASCADE)"
    services ||--o| service_previews : "service_id (CASCADE)"
    services ||--o| service_thresholds : "service_id (CASCADE)"
    services ||--o{ service_replicas : "service_id (CASCADE)"
    services ||--o{ service_dependencies : "service_id / depends_on_id (CASCADE)"
    services ||--o{ service_labels : "service_id (CASCADE)"
    services ||--o{ service_list_items : "service_id (CASCADE)"
    providers ||--o{ services : "provider_id / registry_id (SET NULL)"
    orgs ||--o{ envs : "org_id (CASCADE)"
    services ||--o{ envs : "service_id (CASCADE)"
    services ||--o{ domains : "service_id (CASCADE)"
    providers ||--o{ domains : "dns_provider_id (SET NULL)"
    domains ||--o| domain_dns_checks : "domain_id (CASCADE)"
    domain_dns_checks ||--o{ domain_dns_records : "domain_id (CASCADE)"
    domains ||--o{ rules : "domain_id (CASCADE)"
    services ||--o{ mounts : "service_id (CASCADE)"
    services ||--o{ schedules : "service_id (CASCADE)"
    providers ||--o{ schedules : "provider_id (SET NULL)"
    services ||--o{ jobs : "service_id (SET NULL)"
    schedules ||--o{ jobs : "schedule_id (SET NULL)"
    providers ||--o{ jobs : "provider_id (SET NULL)"
    services ||--o{ metrics : "service_id (CASCADE)"
    keys ||--o{ audits : "key_id (SET NULL)"
```

## Tables (36 Total)

### Tenancy, Identity & Auth (11)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `orgs` | `id` | none | `name`, `slug` (UNIQUE NOCASE), `logo_url` |
| `users` | `id` | none | `email` (UNIQUE), `username` (UNIQUE NOCASE), `name`, `avatar_url`, `password_hash`, `role`, `totp_enc`, `totp_enabled`, `totp_last_step`, `password_enabled`, `disabled` |
| `user_recovery_codes` | `id` | `user_id` CASCADE | `code_hash` (UNIQUE), `used_at`, `created_at` |
| `members` | `id` | `org_id` CASCADE, `user_id` CASCADE | `role` (`owner`, `admin`, `developer`, `viewer`), UNIQUE(`org_id`, `user_id`) |
| `sessions` | `id` | `user_id` CASCADE, `org_id` SET NULL | `token_hash` (UNIQUE SHA-256), `ip`, `user_agent`, `expires_at` |
| `keys` | `id` | `user_id` CASCADE, `org_id` CASCADE | `name`, `hash` (UNIQUE SHA-256), `scope`, `used_at` |
| `auth_providers` | `id` | none | `kind` (UNIQUE: `google`, `github`, `oidc`), `name`, endpoints, `client_id`, `client_secret_enc`, `enabled` |
| `identities` | `id` | `user_id` CASCADE, `auth_provider_id` CASCADE | `provider`, `subject`, `email`, UNIQUE(`provider`, `subject`) |
| `passkeys` | `id` | `user_id` CASCADE | `name`, `credential_id` (UNIQUE), `public_key`, `alg`, `sign_count`, `last_used_at` |
| `passkey_transports` | (`passkey_id`, `transport`) | `passkey_id` CASCADE | `transport` |
| `auth_tokens` | `token_hash` | `org_id` CASCADE, `user_id` CASCADE, `created_by` SET NULL | `kind` (`invite`, `login`), `email`, `role`, `expires_at`, `consumed_at` |

### Infrastructure & Providers (4)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `nodes` | `id` | none | `name` (UNIQUE), `hostname` (UNIQUE), `local`, `token_enc`, `status`, capacity fields |
| `providers` | `id` | `org_id` CASCADE | `kind`, `driver`, `name`, `config_enc`, `config_plain`, `encrypted`, `enabled` |
| `provider_events` | (`provider_id`, `event_type`) | `provider_id` CASCADE | `event_type` |
| `projects` | `id` | `org_id` CASCADE | `name` (UNIQUE), `network` (UNIQUE) |

### Services & Normalized Specs (10)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `services` | `id` | `org_id` CASCADE, `node_id` RESTRICT, `parent_id` CASCADE, `provider_id` SET NULL, `registry_id` SET NULL | `kind`, `engine`, `name`, `code` (UNIQUE DNS alias), `environment`, `state`, `container_id`, `container_ip`, `port`, `auto_port`, `image` (`UNIQUE(org_id, name)`) |
| `service_apps` | `service_id` | `service_id` CASCADE | git/build/command/limit/preview/runtime, `hook_hash`, `image_retention`, `desired_replicas`, `shm_size_mb`, `stop_grace_sec`, `public_status`, proxy tuning |
| `service_databases` | `service_id` | `service_id` CASCADE | `version`, `db_name`, `username`, `password_enc`, `password_plain`, `encrypted`, `expose_external`, `external_port`, `tls_enabled`, `shm_size_mb`, `volume_path`, limits, `public_status` |
| `service_composes` | `service_id` | `service_id` CASCADE | `source_type`, `repo_url`, `branch`, `compose_path`, `compose_yaml` |
| `service_previews` | `service_id` | `service_id` CASCADE | `pr_number`, `branch`, `commit_sha`, `hostname` |
| `service_thresholds` | `id` | `service_id` CASCADE (UNIQUE nullable; NULL = global default) | warn pcts, `breach_window`, `cooldown_sec`, `restart_loop_limit`, `down_threshold` |
| `service_replicas` | `id` | `service_id` CASCADE | `container_id` (UNIQUE), `ip`, `port`, `state` |
| `service_dependencies` | (`service_id`, `depends_on_id`) | both CASCADE | `CHECK(service_id != depends_on_id)` |
| `service_labels` | (`service_id`, `key`) | `service_id` CASCADE | `value` |
| `service_list_items` | (`service_id`, `kind`, `value`) | `service_id` CASCADE | `kind` (`watch_path`, `extra_network`) |

### Config, Domains, Routing & Storage (6)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `envs` | `id` | `org_id` CASCADE, `service_id` CASCADE | `CHECK(service_id IS NOT NULL OR org_id IS NOT NULL)`, `environment`, `key`, `value_enc`, `value_plain`, `encrypted`, `build_arg` |
| `domains` | `id` | `service_id` CASCADE, `dns_provider_id` SET NULL | `hostname` (UNIQUE), `kind`, `port`, `https`, `tls_mode`, `cert_enc`, `key_enc`, `dns_status`, `ssl_status`, `ssl_expiry` (`UpdateDomain` preserves existing certs when blank) |
| `domain_dns_checks` | `domain_id` | `domain_id` CASCADE | `status`, `expected_ipv4`, `expected_ipv6`, `cname`, `cloudflare_proxied`, `ssl_status`, `ssl_issuer`, `ssl_expiry`, `error`, `checked_at` |
| `domain_dns_records` | (`domain_id`, `kind`, `value`) | `domain_id` CASCADE | `kind` (`ip`, `caa`), `value` |
| `rules` | `id` | `domain_id` CASCADE | `kind` (incl. owner-only `custom_proxy`), `name`, `config_enc`, `config_plain`, `encrypted`, `priority`, `enabled` |
| `mounts` | `id` | `service_id` CASCADE | `kind`, `host_path`, `target_path`, `readonly`, `content_enc`, `content_plain`, `encrypted`, `mode` |

### Operations, Telemetry & System Settings (5)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `schedules` | `id` | `service_id` CASCADE, `provider_id` SET NULL | `kind`, `name`, `cron`, `timezone`, `command`, `retention`, `encrypt`, `timeout`, `enabled`, run status |
| `jobs` | `id` | `service_id` SET NULL, `schedule_id` SET NULL, `provider_id` SET NULL | `kind`, `status`, `commit_sha`, `image_tag`, `artifact_key`, `size_bytes`, `sha256`, `exit_code`, `log_path` |
| `metrics` | `id` | `node_id` CASCADE, `service_id` CASCADE | `resolution`, resource/network/latency/restart/health fields, `recorded_at` |
| `audits` | `id` | `key_id` SET NULL, `user_id` SET NULL, `org_id` SET NULL | `method`, `path`, `resource`, `target_id`, `status`, `ip`, `created_at` |
| `settings` | `key` | none | `value`, `secret` (`1` excluded from general reads/exports), `updated_at` |

## Security Audit Tables (38 Cumulative Tables)

- `scans` (`id` PK, `mode` [`local`|`ai`], `provider`, `model`, `status`, `summary`, severity counts, `error`, `created_at`, `finished_at`).
- `warnings` (`id` PK, `scan_id` FK -> `scans(id)` ON DELETE CASCADE, nullable `service_id` FK -> `services(id)` ON DELETE CASCADE, `severity`, `category`, `title`, `impact`, `remediation`, `fingerprint`, `source` [`local`|`ai`], `status` [`active`|`acknowledged`|`dismissed`], `created_at`, `updated_at`).

## Transactional Email & Outbox Tables (`003_email.sql` & `004_org_scoped_resources.sql` — 40 Total Tables)

| Table | Primary Key | Foreign Keys & Delete Behavior | Key Columns |
| --- | --- | --- | --- |
| `email_configs` | `id` | `org_id` CASCADE (UNIQUE nullable; NULL = platform default) | `provider` (`resend`), `api_key_enc` (AES-256-GCM + AAD), `from_name`, `from_email`, `reply_to`, `endpoint`, `enabled`, `created_at`, `updated_at` |
| `email_preferences` | `id` | `config_id` CASCADE | `event_type`, `enabled`, `updated_at`, UNIQUE(`config_id`, `event_type`) |
| `email_logs` | `id` | `org_id` SET NULL | `event_type`, `recipient`, `subject`, `body_text`, `body_html`, `idempotency_key` (UNIQUE), `status` (`queued`/`sent`/`failed`/`skipped`), `provider_message_id`, `attempts`, `last_error`, `next_attempt_at`, `created_at`, `sent_at` |

Indexes: `idx_email_logs_status_next (status, next_attempt_at)` and `idx_email_logs_org_created (org_id, created_at DESC)`.
