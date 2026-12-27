-- +goose Up
-- Eliminate intermediate project-folder layer; attach services and shared envs directly to org_id.

CREATE TABLE services_new (
    id           TEXT PRIMARY KEY,
    org_id       TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    node_id      TEXT NOT NULL DEFAULT '0000000000000001' REFERENCES nodes(id) ON DELETE RESTRICT,
    parent_id    TEXT REFERENCES services_new(id) ON DELETE CASCADE,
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
    UNIQUE(org_id, name)
);

INSERT INTO services_new (
    id, org_id, node_id, parent_id, provider_id, registry_id, kind, engine,
    name, code, environment, state, container_id, container_ip, port, auto_port,
    image, created_at, updated_at
)
SELECT
    s.id,
    COALESCE(
        (SELECT p.org_id FROM projects p WHERE p.id = s.project_id),
        (SELECT o.id FROM orgs o ORDER BY o.created_at ASC LIMIT 1)
    ),
    s.node_id, s.parent_id, s.provider_id, s.registry_id, s.kind, s.engine,
    s.name, s.code, s.environment, s.state, s.container_id, s.container_ip, s.port, s.auto_port,
    s.image, s.created_at, s.updated_at
FROM services s;

DROP TABLE services;
ALTER TABLE services_new RENAME TO services;

CREATE UNIQUE INDEX idx_services_code ON services(code) WHERE code != '';
CREATE INDEX idx_services_org ON services(org_id);
CREATE INDEX idx_services_env ON services(org_id, environment);
CREATE INDEX idx_services_node ON services(node_id);
CREATE INDEX idx_services_parent ON services(parent_id);

CREATE TABLE envs_new (
    id          TEXT PRIMARY KEY,
    org_id      TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    environment TEXT NOT NULL DEFAULT '',
    key         TEXT NOT NULL,
    value_enc   TEXT,
    value_plain TEXT,
    encrypted   INTEGER NOT NULL DEFAULT 1,
    build_arg   INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL,
    CHECK (service_id IS NOT NULL OR org_id IS NOT NULL)
);

INSERT INTO envs_new (
    id, org_id, service_id, environment, key, value_enc, value_plain,
    encrypted, build_arg, created_at, updated_at
)
SELECT
    e.id,
    COALESCE(
        e.org_id,
        (SELECT p.org_id FROM projects p WHERE p.id = e.project_id),
        (SELECT o.id FROM orgs o ORDER BY o.created_at ASC LIMIT 1)
    ),
    e.service_id, e.environment, e.key, e.value_enc, e.value_plain,
    e.encrypted, e.build_arg, e.created_at, e.updated_at
FROM envs e;

DROP TABLE envs;
ALTER TABLE envs_new RENAME TO envs;

CREATE INDEX idx_envs_org ON envs(org_id);
CREATE INDEX idx_envs_service ON envs(service_id);

DROP INDEX IF EXISTS idx_projects_org;
DROP TABLE IF EXISTS projects;

-- +goose Down
CREATE TABLE projects (
    id         TEXT PRIMARY KEY,
    org_id     TEXT REFERENCES orgs(id) ON DELETE CASCADE,
    name       TEXT NOT NULL UNIQUE,
    network    TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE INDEX idx_projects_org ON projects(org_id);
