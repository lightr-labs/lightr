-- +goose Up
-- Extend API keys with display prefix and optional expiry; expand schedule kinds for full Jobs engine.

ALTER TABLE keys ADD COLUMN prefix TEXT NOT NULL DEFAULT '';
ALTER TABLE keys ADD COLUMN expires_at TEXT;

CREATE TABLE schedules_new (
    id          TEXT PRIMARY KEY,
    service_id  TEXT REFERENCES services(id) ON DELETE CASCADE,
    provider_id TEXT REFERENCES providers(id) ON DELETE SET NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('backup','exec','oneoff','state','http','prune','reconcile')),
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

INSERT INTO schedules_new (
    id, service_id, provider_id, kind, name, cron, timezone, command,
    retention, encrypt, timeout, enabled, last_run_at, last_status, created_at, updated_at
)
SELECT
    id, service_id, provider_id, kind, name, cron, timezone, command,
    retention, encrypt, timeout, enabled, last_run_at, last_status, created_at, updated_at
FROM schedules;

DROP TABLE schedules;
ALTER TABLE schedules_new RENAME TO schedules;

-- +goose Down
-- Non-destructive down migration placeholder.
SELECT 1;
