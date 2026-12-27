-- +goose Up
CREATE TABLE email_configs (
    id          TEXT PRIMARY KEY,
    org_id      TEXT UNIQUE REFERENCES orgs(id) ON DELETE CASCADE,
    provider    TEXT NOT NULL DEFAULT 'resend' CHECK (provider IN ('resend')),
    api_key_enc TEXT NOT NULL DEFAULT '',
    from_name   TEXT NOT NULL DEFAULT 'lightr',
    from_email  TEXT NOT NULL DEFAULT '',
    reply_to    TEXT NOT NULL DEFAULT '',
    endpoint    TEXT NOT NULL DEFAULT '',
    enabled     INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL,
    updated_at  TEXT NOT NULL
);

CREATE TABLE email_preferences (
    id         TEXT PRIMARY KEY,
    config_id  TEXT NOT NULL REFERENCES email_configs(id) ON DELETE CASCADE,
    event_type TEXT NOT NULL,
    enabled    INTEGER NOT NULL DEFAULT 0,
    updated_at TEXT NOT NULL,
    UNIQUE(config_id, event_type)
);

CREATE TABLE email_logs (
    id                  TEXT PRIMARY KEY,
    org_id              TEXT REFERENCES orgs(id) ON DELETE SET NULL,
    event_type          TEXT NOT NULL,
    recipient           TEXT NOT NULL,
    subject             TEXT NOT NULL,
    body_text           TEXT NOT NULL DEFAULT '',
    body_html           TEXT NOT NULL DEFAULT '',
    idempotency_key     TEXT NOT NULL UNIQUE,
    status              TEXT NOT NULL CHECK (status IN ('queued','sent','failed','skipped')),
    provider_message_id TEXT NOT NULL DEFAULT '',
    attempts            INTEGER NOT NULL DEFAULT 0,
    last_error          TEXT NOT NULL DEFAULT '',
    next_attempt_at     TEXT NOT NULL DEFAULT '',
    created_at          TEXT NOT NULL,
    sent_at             TEXT NOT NULL DEFAULT ''
);

CREATE INDEX idx_email_logs_status_next ON email_logs(status, next_attempt_at);
CREATE INDEX idx_email_logs_org_created ON email_logs(org_id, created_at DESC);

-- +goose Down
DROP INDEX IF EXISTS idx_email_logs_org_created;
DROP INDEX IF EXISTS idx_email_logs_status_next;
DROP TABLE IF EXISTS email_logs;
DROP TABLE IF EXISTS email_preferences;
DROP TABLE IF EXISTS email_configs;
