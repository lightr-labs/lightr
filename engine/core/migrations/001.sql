-- +goose Up
CREATE TABLE settings (
    key        TEXT PRIMARY KEY,
    value      TEXT NOT NULL,
    secret     INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL
);

CREATE TABLE orgs (
    id         TEXT PRIMARY KEY,
    name       TEXT NOT NULL,
    slug       TEXT NOT NULL UNIQUE COLLATE NOCASE,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE users (
    id               TEXT PRIMARY KEY,
    email            TEXT NOT NULL UNIQUE,
    username         TEXT NOT NULL DEFAULT '',
    name             TEXT NOT NULL,
    password_hash    TEXT NOT NULL,
    role             TEXT NOT NULL CHECK (role IN ('owner','admin','member')),
    totp_enc         TEXT NOT NULL DEFAULT '',
    totp_enabled     INTEGER NOT NULL DEFAULT 0,
    totp_last_step   INTEGER NOT NULL DEFAULT 0,
    password_enabled INTEGER NOT NULL DEFAULT 1,
    disabled         INTEGER NOT NULL DEFAULT 0,
    created_at       TEXT NOT NULL,
    updated_at       TEXT NOT NULL
);

CREATE TABLE user_recovery_codes (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash  TEXT NOT NULL UNIQUE,
    used_at    TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL
);

CREATE TABLE members (
    id         TEXT PRIMARY KEY,
    org_id     TEXT NOT NULL REFERENCES orgs(id) ON DELETE CASCADE,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    role       TEXT NOT NULL CHECK (role IN ('owner','admin','developer','viewer')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    UNIQUE(org_id, user_id)
);

CREATE TABLE sessions (
    id         TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    org_id     TEXT REFERENCES orgs(id) ON DELETE SET NULL,
    token_hash TEXT NOT NULL UNIQUE,
    ip         TEXT NOT NULL DEFAULT '',
    user_agent TEXT NOT NULL DEFAULT '',
    expires_at TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE keys (
    id         TEXT PRIMARY KEY,
    user_id    TEXT REFERENCES users(id) ON DELETE CASCADE,
    org_id     TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    name       TEXT NOT NULL,
    hash       TEXT NOT NULL UNIQUE,
    scope      TEXT NOT NULL,
    used_at    TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE auth_providers (
    id                TEXT PRIMARY KEY,
    kind              TEXT NOT NULL UNIQUE CHECK (kind IN ('google','github','oidc')),
    name              TEXT NOT NULL,
    issuer_url        TEXT NOT NULL DEFAULT '',
    auth_url          TEXT NOT NULL DEFAULT '',
    token_url         TEXT NOT NULL DEFAULT '',
    userinfo_url      TEXT NOT NULL DEFAULT '',
    emails_url        TEXT NOT NULL DEFAULT '',
    client_id         TEXT NOT NULL DEFAULT '',
    client_secret_enc TEXT NOT NULL DEFAULT '',
    enabled           INTEGER NOT NULL DEFAULT 1,
    created_at        TEXT NOT NULL,
    updated_at        TEXT NOT NULL
);

CREATE TABLE identities (
    id               TEXT PRIMARY KEY,
    user_id          TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    auth_provider_id TEXT REFERENCES auth_providers(id) ON DELETE CASCADE,
    provider         TEXT NOT NULL CHECK (provider IN ('google','github','oidc')),
    subject          TEXT NOT NULL,
    email            TEXT NOT NULL,
    created_at       TEXT NOT NULL,
    UNIQUE(provider, subject)
);

CREATE TABLE passkeys (
    id            TEXT PRIMARY KEY,
    user_id       TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name          TEXT NOT NULL,
    credential_id TEXT NOT NULL UNIQUE,
    public_key    TEXT NOT NULL,
    alg           TEXT NOT NULL DEFAULT 'ES256',
    sign_count    INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL,
    last_used_at  TEXT NOT NULL DEFAULT ''
);

CREATE TABLE passkey_transports (
    passkey_id TEXT NOT NULL REFERENCES passkeys(id) ON DELETE CASCADE,
    transport  TEXT NOT NULL,
    PRIMARY KEY (passkey_id, transport)
);

CREATE TABLE auth_tokens (
    token_hash  TEXT PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('invite','login')),
    org_id      TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    user_id     TEXT REFERENCES users(id) ON DELETE CASCADE,
    email       TEXT NOT NULL DEFAULT '',
    role        TEXT NOT NULL DEFAULT 'viewer',
    created_by  TEXT REFERENCES users(id) ON DELETE SET NULL,
    expires_at  TEXT NOT NULL,
    consumed_at TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL,
    CHECK ((kind = 'invite') OR (kind = 'login'))
);

CREATE TABLE nodes (
    id           TEXT PRIMARY KEY,
    name         TEXT NOT NULL UNIQUE,
    hostname     TEXT NOT NULL UNIQUE,
    local        INTEGER NOT NULL DEFAULT 0,
    token_enc    TEXT NOT NULL DEFAULT '',
    status       TEXT NOT NULL DEFAULT 'online' CHECK (status IN ('online','offline','provisioning','error')),
    version      TEXT NOT NULL DEFAULT '',
    os_info      TEXT NOT NULL DEFAULT '',
    cpu_cores    INTEGER NOT NULL DEFAULT 0,
    mem_total    INTEGER NOT NULL DEFAULT 0,
    disk_total   INTEGER NOT NULL DEFAULT 0,
    last_seen_at TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

INSERT INTO nodes (id, name, hostname, local, status, created_at, updated_at)
VALUES ('0000000000000001', 'local', 'localhost', 1, 'online', strftime('%Y-%m-%dT%H:%M:%fZ','now'), strftime('%Y-%m-%dT%H:%M:%fZ','now'));

CREATE TABLE providers (
    id           TEXT PRIMARY KEY,
    org_id       TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('git','registry','storage','notify','dns')),
    driver       TEXT NOT NULL CHECK (driver IN (
        'github_app','github_pat','gitlab','bitbucket','ssh',
        'docker','r2','s3','minio','b2',
        'discord','slack','telegram','email','webhook',
        'cloudflare'
    )),
    name         TEXT NOT NULL,
    config_enc   TEXT,
    config_plain TEXT,
    encrypted    INTEGER NOT NULL DEFAULT 1,
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

CREATE TABLE provider_events (
    provider_id TEXT NOT NULL REFERENCES providers(id) ON DELETE CASCADE,
    event_type  TEXT NOT NULL,
    PRIMARY KEY (provider_id, event_type)
);

CREATE TABLE projects (
    id         TEXT PRIMARY KEY,
    org_id     TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    name       TEXT NOT NULL UNIQUE,
    network    TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE services (
    id           TEXT PRIMARY KEY,
    project_id   TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
    node_id      TEXT NOT NULL DEFAULT '0000000000000001' REFERENCES nodes(id) ON DELETE RESTRICT,
    parent_id    TEXT REFERENCES services(id) ON DELETE CASCADE,
    provider_id  TEXT REFERENCES providers(id) ON DELETE SET NULL,
    registry_id  TEXT REFERENCES providers(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('app','database','compose','preview')),
    engine       TEXT NOT NULL CHECK (engine IN (
        'auto','dockerfile','railpack','nixpacks','buildpacks','static','image',
        'compose','postgres','mysql','mariadb','redis','mongo','valkey','clickhouse','pgvector'
    )),
    name         TEXT NOT NULL,
    code         TEXT NOT NULL DEFAULT '',
    environment  TEXT NOT NULL DEFAULT 'prod',
    state        TEXT NOT NULL DEFAULT 'stopped',
    container_id TEXT,
    container_ip TEXT,
    port         INTEGER NOT NULL DEFAULT 0,
    auto_port    INTEGER NOT NULL DEFAULT 1,
    image        TEXT,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    UNIQUE(project_id, name)
);

CREATE TABLE service_apps (
    service_id              TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    repo_url                TEXT NOT NULL DEFAULT '',
    branch                  TEXT NOT NULL DEFAULT '',
    dockerfile              TEXT NOT NULL DEFAULT '',
    context                 TEXT NOT NULL DEFAULT '',
    publish_dir             TEXT NOT NULL DEFAULT '',
    build_cmd               TEXT NOT NULL DEFAULT '',
    start_cmd               TEXT NOT NULL DEFAULT '',
    pre_deploy_cmd          TEXT NOT NULL DEFAULT '',
    post_deploy_cmd         TEXT NOT NULL DEFAULT '',
    custom_cmd              TEXT NOT NULL DEFAULT '',
    healthcheck_path        TEXT NOT NULL DEFAULT '',
    memory_mb               INTEGER NOT NULL DEFAULT 0,
    cpu_limit               REAL NOT NULL DEFAULT 0,
    pids_limit              INTEGER NOT NULL DEFAULT 0,
    restart_policy          TEXT NOT NULL DEFAULT '',
    auto_deploy             INTEGER NOT NULL DEFAULT 0,
    preview_enabled         INTEGER NOT NULL DEFAULT 0,
    preview_template        TEXT NOT NULL DEFAULT '',
    runtime                 TEXT NOT NULL DEFAULT '',
    root_dir                TEXT NOT NULL DEFAULT '',
    detected_engine         TEXT NOT NULL DEFAULT '',
    hook_hash               TEXT NOT NULL DEFAULT '',
    image_retention         INTEGER NOT NULL DEFAULT 0,
    desired_replicas        INTEGER NOT NULL DEFAULT 1,
    shm_size_mb             INTEGER NOT NULL DEFAULT 0,
    stop_grace_sec          INTEGER NOT NULL DEFAULT 0,
    public_status           INTEGER NOT NULL DEFAULT 0,
    proxy_flush_interval    INTEGER NOT NULL DEFAULT 0,
    proxy_ws_keepalive      INTEGER NOT NULL DEFAULT 0,
    proxy_h2c               INTEGER NOT NULL DEFAULT 0,
    proxy_dial_timeout_sec  INTEGER NOT NULL DEFAULT 0,
    proxy_read_timeout_sec  INTEGER NOT NULL DEFAULT 0,
    proxy_write_timeout_sec INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE service_databases (
    service_id      TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    version         TEXT NOT NULL DEFAULT '',
    db_name         TEXT NOT NULL DEFAULT '',
    username        TEXT NOT NULL DEFAULT '',
    password_enc    TEXT NOT NULL DEFAULT '',
    password_plain  TEXT NOT NULL DEFAULT '',
    encrypted       INTEGER NOT NULL DEFAULT 1,
    expose_external INTEGER NOT NULL DEFAULT 0,
    external_port   INTEGER NOT NULL DEFAULT 0,
    tls_enabled     INTEGER NOT NULL DEFAULT 0,
    shm_size_mb     INTEGER NOT NULL DEFAULT 0,
    volume_path     TEXT NOT NULL DEFAULT '',
    memory_mb       INTEGER NOT NULL DEFAULT 0,
    cpu_limit       REAL NOT NULL DEFAULT 0,
    public_status   INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE service_composes (
    service_id   TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    source_type  TEXT NOT NULL DEFAULT '',
    repo_url     TEXT NOT NULL DEFAULT '',
    branch       TEXT NOT NULL DEFAULT '',
    compose_path TEXT NOT NULL DEFAULT '',
    compose_yaml TEXT NOT NULL DEFAULT ''
);

CREATE TABLE service_previews (
    service_id TEXT PRIMARY KEY REFERENCES services(id) ON DELETE CASCADE,
    pr_number  INTEGER NOT NULL DEFAULT 0,
    branch     TEXT NOT NULL DEFAULT '',
    commit_sha TEXT NOT NULL DEFAULT '',
    hostname   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE service_thresholds (
    id                 TEXT PRIMARY KEY,
    service_id         TEXT UNIQUE REFERENCES services(id) ON DELETE CASCADE,
    cpu_warn_pct       REAL NOT NULL DEFAULT 0,
    ram_warn_pct       REAL NOT NULL DEFAULT 0,
    disk_warn_pct      REAL NOT NULL DEFAULT 0,
    pids_warn_pct      REAL NOT NULL DEFAULT 0,
    breach_window      INTEGER NOT NULL DEFAULT 0,
    cooldown_sec       INTEGER NOT NULL DEFAULT 0,
    restart_loop_limit INTEGER NOT NULL DEFAULT 0,
    down_threshold     INTEGER NOT NULL DEFAULT 0,
    updated_at         TEXT NOT NULL
);

CREATE TABLE service_replicas (
    id           TEXT PRIMARY KEY,
    service_id   TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    container_id TEXT NOT NULL UNIQUE,
    ip           TEXT NOT NULL DEFAULT '',
    port         INTEGER NOT NULL DEFAULT 0,
    state        TEXT NOT NULL DEFAULT 'running',
    created_at   TEXT NOT NULL
);

CREATE TABLE service_dependencies (
    service_id    TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    depends_on_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    CHECK (service_id != depends_on_id),
    PRIMARY KEY (service_id, depends_on_id)
);

CREATE TABLE service_labels (
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    key        TEXT NOT NULL,
    value      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (service_id, key)
);

CREATE TABLE service_list_items (
    service_id TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    kind       TEXT NOT NULL CHECK (kind IN ('watch_path','extra_network')),
    value      TEXT NOT NULL,
    PRIMARY KEY (service_id, kind, value)
);

CREATE TABLE envs (
    id          TEXT PRIMARY KEY,
    org_id      TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    project_id  TEXT REFERENCES projects(id) ON DELETE CASCADE,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    environment TEXT NOT NULL DEFAULT '',
    key         TEXT NOT NULL,
    value_enc   TEXT,
    value_plain TEXT,
    encrypted   INTEGER NOT NULL DEFAULT 1,
    build_arg   INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    CHECK (service_id IS NOT NULL OR project_id IS NOT NULL)
);

CREATE TABLE domains (
    id              TEXT PRIMARY KEY,
    service_id      TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    dns_provider_id TEXT REFERENCES providers(id) ON DELETE SET NULL,
    hostname        TEXT NOT NULL UNIQUE,
    kind            TEXT NOT NULL DEFAULT 'prod',
    port            INTEGER NOT NULL DEFAULT 0,
    https           INTEGER NOT NULL DEFAULT 1,
    tls_mode        TEXT NOT NULL DEFAULT 'auto',
    cert_enc        TEXT NOT NULL DEFAULT '',
    key_enc         TEXT NOT NULL DEFAULT '',
    dns_status      TEXT NOT NULL DEFAULT 'pending',
    ssl_status      TEXT NOT NULL DEFAULT 'pending',
    ssl_expiry      TEXT NOT NULL DEFAULT '',
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL
);

CREATE TABLE domain_dns_checks (
    domain_id          TEXT PRIMARY KEY REFERENCES domains(id) ON DELETE CASCADE,
    status             TEXT NOT NULL DEFAULT 'pending',
    expected_ipv4      TEXT NOT NULL DEFAULT '',
    expected_ipv6      TEXT NOT NULL DEFAULT '',
    cname              TEXT NOT NULL DEFAULT '',
    cloudflare_proxied INTEGER NOT NULL DEFAULT 0,
    ssl_status         TEXT NOT NULL DEFAULT 'pending',
    ssl_issuer         TEXT NOT NULL DEFAULT '',
    ssl_expiry         TEXT NOT NULL DEFAULT '',
    error              TEXT NOT NULL DEFAULT '',
    checked_at         TEXT NOT NULL DEFAULT ''
);

CREATE TABLE domain_dns_records (
    domain_id TEXT NOT NULL REFERENCES domain_dns_checks(domain_id) ON DELETE CASCADE,
    kind      TEXT NOT NULL CHECK (kind IN ('ip','caa')),
    value     TEXT NOT NULL,
    PRIMARY KEY (domain_id, kind, value)
);

CREATE TABLE rules (
    id           TEXT PRIMARY KEY,
    domain_id    TEXT REFERENCES domains(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN (
        'basic_auth','ip_filter','path_block','redirect','header','htaccess',
        'cors','rate_limit','compress','security','strip_prefix','add_prefix',
        'forward_auth','body_limit','maintenance','custom_proxy'
    )),
    name         TEXT NOT NULL,
    config_enc   TEXT,
    config_plain TEXT,
    encrypted    INTEGER NOT NULL DEFAULT 1,
    priority     INTEGER NOT NULL DEFAULT 100,
    enabled      INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL
);

CREATE TABLE mounts (
    id            TEXT PRIMARY KEY,
    service_id    TEXT NOT NULL REFERENCES services(id) ON DELETE CASCADE,
    kind          TEXT NOT NULL CHECK (kind IN ('file','volume','bind')),
    host_path     TEXT,
    target_path   TEXT NOT NULL,
    readonly      INTEGER NOT NULL DEFAULT 0,
    content_enc   TEXT,
    content_plain TEXT,
    encrypted     INTEGER NOT NULL DEFAULT 0,
    mode          TEXT NOT NULL DEFAULT '0644',
    created_at    TEXT NOT NULL,
    updated_at    TEXT NOT NULL
);

CREATE TABLE schedules (
    id          TEXT PRIMARY KEY,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    provider_id TEXT REFERENCES providers(id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('backup','exec','oneoff','state')),
    name        TEXT NOT NULL,
    cron        TEXT NOT NULL,
    timezone    TEXT NOT NULL DEFAULT 'UTC',
    command     TEXT NOT NULL DEFAULT '',
    retention   INTEGER NOT NULL DEFAULT 7,
    encrypt     INTEGER NOT NULL DEFAULT 1,
    timeout     INTEGER NOT NULL DEFAULT 300,
    enabled     INTEGER NOT NULL DEFAULT 1,
    last_run_at TEXT,
    last_status TEXT,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE jobs (
    id           TEXT PRIMARY KEY,
    service_id   TEXT REFERENCES services(id) ON DELETE SET NULL,
    schedule_id  TEXT REFERENCES schedules(id) ON DELETE SET NULL,
    provider_id  TEXT REFERENCES providers(id) ON DELETE SET NULL,
    kind         TEXT NOT NULL CHECK (kind IN ('deploy','rollback','backup','restore','cron','prune','install','system_backup','system_restore')),
    status       TEXT NOT NULL,
    commit_sha   TEXT,
    image_tag    TEXT,
    artifact_key TEXT,
    size_bytes   INTEGER NOT NULL DEFAULT 0,
    sha256       TEXT,
    exit_code    INTEGER,
    log_path     TEXT NOT NULL,
    created_at   TEXT NOT NULL,
    started_at   TEXT,
    finished_at  TEXT
);

CREATE TABLE metrics (
    id          TEXT PRIMARY KEY,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    node_id     TEXT REFERENCES nodes(id) ON DELETE CASCADE,
    cpu         REAL NOT NULL DEFAULT 0,
    mem_used    INTEGER NOT NULL DEFAULT 0,
    mem_limit   INTEGER NOT NULL DEFAULT 0,
    disk_used   INTEGER NOT NULL DEFAULT 0,
    disk_total  INTEGER NOT NULL DEFAULT 0,
    net_rx      INTEGER NOT NULL DEFAULT 0,
    net_tx      INTEGER NOT NULL DEFAULT 0,
    resolution  TEXT NOT NULL DEFAULT 'raw',
    pids        INTEGER NOT NULL DEFAULT 0,
    blk_read    INTEGER NOT NULL DEFAULT 0,
    blk_write   INTEGER NOT NULL DEFAULT 0,
    net_rx_rate REAL NOT NULL DEFAULT 0,
    net_tx_rate REAL NOT NULL DEFAULT 0,
    restarts    INTEGER NOT NULL DEFAULT 0,
    latency_ms  REAL NOT NULL DEFAULT 0,
    healthy     INTEGER NOT NULL DEFAULT 1,
    recorded_at TEXT NOT NULL
);

CREATE TABLE audits (
    id         TEXT PRIMARY KEY,
    key_id     TEXT REFERENCES keys(id) ON DELETE SET NULL,
    user_id    TEXT REFERENCES users(id) ON DELETE SET NULL,
    org_id     TEXT REFERENCES orgs(id) ON DELETE SET NULL,
    method     TEXT NOT NULL,
    path       TEXT NOT NULL,
    resource   TEXT,
    target_id  TEXT,
    status     INTEGER NOT NULL,
    ip         TEXT,
    created_at TEXT NOT NULL
);

CREATE TABLE scans (
    id             TEXT PRIMARY KEY,
    mode           TEXT NOT NULL DEFAULT 'local' CHECK (mode IN ('local','ai')),
    provider       TEXT NOT NULL DEFAULT '',
    model          TEXT NOT NULL DEFAULT '',
    status         TEXT NOT NULL DEFAULT 'running' CHECK (status IN ('running','completed','failed')),
    summary        TEXT NOT NULL DEFAULT '',
    finding_count  INTEGER NOT NULL DEFAULT 0,
    critical_count INTEGER NOT NULL DEFAULT 0,
    high_count     INTEGER NOT NULL DEFAULT 0,
    medium_count   INTEGER NOT NULL DEFAULT 0,
    low_count      INTEGER NOT NULL DEFAULT 0,
    error          TEXT NOT NULL DEFAULT '',
    created_at     TEXT NOT NULL,
    finished_at    TEXT NOT NULL DEFAULT ''
);

CREATE TABLE warnings (
    id          TEXT PRIMARY KEY,
    scan_id     TEXT NOT NULL REFERENCES scans(id) ON DELETE CASCADE,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    severity    TEXT NOT NULL CHECK (severity IN ('critical','high','medium','low')),
    category    TEXT NOT NULL,
    title       TEXT NOT NULL,
    impact      TEXT NOT NULL DEFAULT '',
    remediation TEXT NOT NULL DEFAULT '',
    fingerprint TEXT NOT NULL DEFAULT '',
    source      TEXT NOT NULL DEFAULT 'local' CHECK (source IN ('local','ai')),
    status      TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active','acknowledged','dismissed')),
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE INDEX idx_audits_created ON audits(created_at);
CREATE INDEX idx_audits_org ON audits(org_id);
CREATE INDEX idx_auth_tokens_org ON auth_tokens(org_id);
CREATE INDEX idx_auth_tokens_user ON auth_tokens(user_id);
CREATE INDEX idx_domains_dns ON domains(dns_status);
CREATE INDEX idx_domains_kind ON domains(kind);
CREATE INDEX idx_domains_service ON domains(service_id);
CREATE INDEX idx_envs_org ON envs(org_id);
CREATE INDEX idx_envs_project ON envs(project_id, environment);
CREATE UNIQUE INDEX idx_envs_project_env_key ON envs(project_id, environment, key) WHERE service_id IS NULL;
CREATE INDEX idx_envs_service ON envs(service_id);
CREATE UNIQUE INDEX idx_envs_service_key ON envs(service_id, key) WHERE service_id IS NOT NULL;
CREATE INDEX idx_identities_user ON identities(user_id);
CREATE INDEX idx_jobs_kind_status ON jobs(kind, status);
CREATE INDEX idx_jobs_schedule ON jobs(schedule_id);
CREATE INDEX idx_jobs_service ON jobs(service_id);
CREATE INDEX idx_keys_org ON keys(org_id);
CREATE INDEX idx_keys_user ON keys(user_id);
CREATE INDEX idx_members_org ON members(org_id);
CREATE INDEX idx_members_user ON members(user_id);
CREATE INDEX idx_metrics_node ON metrics(node_id);
CREATE INDEX idx_metrics_res_time ON metrics(resolution, recorded_at);
CREATE INDEX idx_metrics_service_time ON metrics(service_id, recorded_at);
CREATE INDEX idx_mounts_service ON mounts(service_id);
CREATE INDEX idx_passkeys_user ON passkeys(user_id);
CREATE INDEX idx_projects_org ON projects(org_id);
CREATE INDEX idx_providers_kind ON providers(kind);
CREATE INDEX idx_providers_org ON providers(org_id);
CREATE INDEX idx_recovery_user ON user_recovery_codes(user_id);
CREATE INDEX idx_replicas_service ON service_replicas(service_id);
CREATE INDEX idx_rules_domain ON rules(domain_id, priority);
CREATE INDEX idx_schedules_service ON schedules(service_id);
CREATE UNIQUE INDEX idx_services_code ON services(code) WHERE code != '';
CREATE INDEX idx_services_env ON services(project_id, environment);
CREATE INDEX idx_services_node ON services(node_id);
CREATE INDEX idx_services_parent ON services(parent_id);
CREATE INDEX idx_services_project ON services(project_id);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE UNIQUE INDEX idx_users_username ON users(lower(username)) WHERE username != '';
CREATE INDEX idx_warnings_scan ON warnings(scan_id);
CREATE INDEX idx_warnings_service ON warnings(service_id);
CREATE INDEX idx_warnings_status_sev ON warnings(status, severity);

-- +goose Down
DROP TABLE IF EXISTS warnings;
DROP TABLE IF EXISTS scans;
DROP TABLE IF EXISTS audits;
DROP TABLE IF EXISTS metrics;
DROP TABLE IF EXISTS jobs;
DROP TABLE IF EXISTS schedules;
DROP TABLE IF EXISTS mounts;
DROP TABLE IF EXISTS rules;
DROP TABLE IF EXISTS domain_dns_records;
DROP TABLE IF EXISTS domain_dns_checks;
DROP TABLE IF EXISTS domains;
DROP TABLE IF EXISTS envs;
DROP TABLE IF EXISTS service_list_items;
DROP TABLE IF EXISTS service_labels;
DROP TABLE IF EXISTS service_dependencies;
DROP TABLE IF EXISTS service_replicas;
DROP TABLE IF EXISTS service_thresholds;
DROP TABLE IF EXISTS service_previews;
DROP TABLE IF EXISTS service_composes;
DROP TABLE IF EXISTS service_databases;
DROP TABLE IF EXISTS service_apps;
DROP TABLE IF EXISTS services;
DROP TABLE IF EXISTS projects;
DROP TABLE IF EXISTS provider_events;
DROP TABLE IF EXISTS providers;
DROP TABLE IF EXISTS nodes;
DROP TABLE IF EXISTS auth_tokens;
DROP TABLE IF EXISTS passkey_transports;
DROP TABLE IF EXISTS passkeys;
DROP TABLE IF EXISTS identities;
DROP TABLE IF EXISTS auth_providers;
DROP TABLE IF EXISTS keys;
DROP TABLE IF EXISTS sessions;
DROP TABLE IF EXISTS members;
DROP TABLE IF EXISTS user_recovery_codes;
DROP TABLE IF EXISTS users;
DROP TABLE IF EXISTS orgs;
DROP TABLE IF EXISTS settings;
