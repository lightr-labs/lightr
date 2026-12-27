package core

import (
	"context"
	"database/sql"
	"errors"
	"strings"
)

const GlobalEmailConfigID = "global"

type EmailConfig struct {
	ID        string `json:"id"`
	OrgID     string `json:"org_id,omitempty"`
	Provider  string `json:"provider"`
	APIKeyEnc string `json:"-"`
	FromName  string `json:"from_name"`
	FromEmail string `json:"from_email"`
	ReplyTo   string `json:"reply_to,omitempty"`
	Endpoint  string `json:"-"`
	Enabled   bool   `json:"enabled"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type EmailPreference struct {
	ID        string `json:"id"`
	ConfigID  string `json:"config_id"`
	EventType string `json:"event_type"`
	Enabled   bool   `json:"enabled"`
	UpdatedAt string `json:"updated_at"`
}

type EmailLog struct {
	ID                string `json:"id"`
	OrgID             string `json:"org_id,omitempty"`
	EventType         string `json:"event_type"`
	Recipient         string `json:"recipient"`
	Subject           string `json:"subject"`
	BodyText          string `json:"-"`
	BodyHTML          string `json:"-"`
	IdempotencyKey    string `json:"-"`
	Status            string `json:"status"` // queued | sent | failed | skipped
	ProviderMessageID string `json:"provider_message_id,omitempty"`
	Attempts          int    `json:"attempts"`
	LastError         string `json:"last_error,omitempty"`
	NextAttemptAt     string `json:"next_attempt_at,omitempty"`
	CreatedAt         string `json:"created_at"`
	SentAt            string `json:"sent_at,omitempty"`
}

func EmailConfigIDForOrg(orgID string) string {
	o := strings.TrimSpace(orgID)
	if o == "" {
		return GlobalEmailConfigID
	}
	return o
}

func (db *DB) GetEmailConfigExact(ctx context.Context, configID string) (*EmailConfig, error) {
	var c EmailConfig
	var orgID sql.NullString
	var en int
	err := db.SQL().QueryRowContext(ctx, `
		SELECT id, org_id, provider, api_key_enc, from_name, from_email, reply_to, endpoint, enabled, created_at, updated_at
		FROM email_configs WHERE id = ?`, configID).
		Scan(&c.ID, &orgID, &c.Provider, &c.APIKeyEnc, &c.FromName, &c.FromEmail, &c.ReplyTo, &c.Endpoint, &en, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.OrgID = orgID.String
	c.Enabled = en == 1
	return &c, nil
}

// GetEmailConfig returns the org-specific config if present, otherwise falls back to global.
func (db *DB) GetEmailConfig(ctx context.Context, orgID string) (*EmailConfig, error) {
	if id := strings.TrimSpace(orgID); id != "" {
		c, err := db.GetEmailConfigExact(ctx, id)
		if err == nil {
			return c, nil
		}
		if !errors.Is(err, ErrNotFound) {
			return nil, err
		}
	}
	return db.GetEmailConfigExact(ctx, GlobalEmailConfigID)
}

func (db *DB) UpsertEmailConfig(ctx context.Context, c *EmailConfig) error {
	now := NowUTC()
	if c.ID == "" {
		c.ID = EmailConfigIDForOrg(c.OrgID)
	}
	if c.Provider == "" {
		c.Provider = "resend"
	}
	if c.CreatedAt == "" {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	var orgArg any
	if strings.TrimSpace(c.OrgID) != "" && c.ID != GlobalEmailConfigID {
		orgArg = strings.TrimSpace(c.OrgID)
	}
	en := 0
	if c.Enabled {
		en = 1
	}
	_, err := db.SQL().ExecContext(ctx, `
		INSERT INTO email_configs (id, org_id, provider, api_key_enc, from_name, from_email, reply_to, endpoint, enabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			provider = excluded.provider,
			api_key_enc = excluded.api_key_enc,
			from_name = excluded.from_name,
			from_email = excluded.from_email,
			reply_to = excluded.reply_to,
			endpoint = excluded.endpoint,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		c.ID, orgArg, c.Provider, c.APIKeyEnc, c.FromName, c.FromEmail, c.ReplyTo, c.Endpoint, en, c.CreatedAt, c.UpdatedAt,
	)
	return err
}

func (db *DB) ListEmailPreferences(ctx context.Context, configID string) ([]EmailPreference, error) {
	rows, err := db.SQL().QueryContext(ctx, `
		SELECT id, config_id, event_type, enabled, updated_at
		FROM email_preferences WHERE config_id = ? ORDER BY event_type ASC`, configID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmailPreference
	for rows.Next() {
		var p EmailPreference
		var en int
		if err := rows.Scan(&p.ID, &p.ConfigID, &p.EventType, &en, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Enabled = en == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

func (db *DB) UpsertEmailPreferences(ctx context.Context, configID string, prefs map[string]bool) error {
	now := NowUTC()
	return db.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		for evt, enabled := range prefs {
			en := 0
			if enabled {
				en = 1
			}
			id := configID + ":" + evt
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO email_preferences (id, config_id, event_type, enabled, updated_at)
				VALUES (?, ?, ?, ?, ?)
				ON CONFLICT(config_id, event_type) DO UPDATE SET
					enabled = excluded.enabled,
					updated_at = excluded.updated_at`,
				id, configID, evt, en, now,
			); err != nil {
				return err
			}
		}
		return nil
	})
}

func (db *DB) CreateEmailLog(ctx context.Context, l *EmailLog) error {
	if l.CreatedAt == "" {
		l.CreatedAt = NowUTC()
	}
	var orgArg any
	if strings.TrimSpace(l.OrgID) != "" {
		orgArg = strings.TrimSpace(l.OrgID)
	}
	_, err := db.SQL().ExecContext(ctx, `
		INSERT INTO email_logs (
			id, org_id, event_type, recipient, subject, body_text, body_html,
			idempotency_key, status, provider_message_id, attempts, last_error,
			next_attempt_at, created_at, sent_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ID, orgArg, l.EventType, l.Recipient, l.Subject, l.BodyText, l.BodyHTML,
		l.IdempotencyKey, l.Status, l.ProviderMessageID, l.Attempts, l.LastError,
		l.NextAttemptAt, l.CreatedAt, l.SentAt,
	)
	return err
}

func (db *DB) GetEmailLog(ctx context.Context, id string) (*EmailLog, error) {
	var l EmailLog
	var orgID sql.NullString
	err := db.SQL().QueryRowContext(ctx, `
		SELECT id, org_id, event_type, recipient, subject, body_text, body_html,
			idempotency_key, status, provider_message_id, attempts, last_error,
			next_attempt_at, created_at, sent_at
		FROM email_logs WHERE id = ?`, id).
		Scan(&l.ID, &orgID, &l.EventType, &l.Recipient, &l.Subject, &l.BodyText, &l.BodyHTML,
			&l.IdempotencyKey, &l.Status, &l.ProviderMessageID, &l.Attempts, &l.LastError,
			&l.NextAttemptAt, &l.CreatedAt, &l.SentAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l.OrgID = orgID.String
	return &l, nil
}

func (db *DB) UpdateEmailLogDelivery(ctx context.Context, id, status, msgID string, attempts int, lastErr, nextAttemptAt, sentAt string) error {
	_, err := db.SQL().ExecContext(ctx, `
		UPDATE email_logs
		SET status = ?, provider_message_id = ?, attempts = ?, last_error = ?, next_attempt_at = ?, sent_at = ?
		WHERE id = ?`,
		status, msgID, attempts, lastErr, nextAttemptAt, sentAt, id,
	)
	return err
}

func (db *DB) ListEmailLogs(ctx context.Context, orgID, status, q string, limit, offset int) ([]EmailLog, int, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	if offset < 0 {
		offset = 0
	}
	var conds []string
	var args []any
	if o := strings.TrimSpace(orgID); o != "" {
		conds = append(conds, `(org_id = ? OR org_id IS NULL)`)
		args = append(args, o)
	}
	if st := strings.TrimSpace(strings.ToLower(status)); st != "" {
		conds = append(conds, `status = ?`)
		args = append(args, st)
	}
	if qq := strings.TrimSpace(strings.ToLower(q)); qq != "" {
		like := "%" + qq + "%"
		conds = append(conds, `(LOWER(recipient) LIKE ? OR LOWER(subject) LIKE ? OR LOWER(event_type) LIKE ? OR LOWER(provider_message_id) LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = " WHERE " + strings.Join(conds, " AND ")
	}
	var total int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM email_logs`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	listArgs := append(append([]any{}, args...), limit, offset)
	rows, err := db.SQL().QueryContext(ctx, `
		SELECT id, org_id, event_type, recipient, subject,
			status, provider_message_id, attempts, last_error,
			next_attempt_at, created_at, sent_at
		FROM email_logs`+where+` ORDER BY created_at DESC LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []EmailLog
	for rows.Next() {
		var l EmailLog
		var oid sql.NullString
		if err := rows.Scan(&l.ID, &oid, &l.EventType, &l.Recipient, &l.Subject,
			&l.Status, &l.ProviderMessageID, &l.Attempts, &l.LastError,
			&l.NextAttemptAt, &l.CreatedAt, &l.SentAt); err != nil {
			return nil, 0, err
		}
		l.OrgID = oid.String
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func (db *DB) ListRetryableEmailLogs(ctx context.Context, nowISO string, limit int) ([]EmailLog, error) {
	if limit <= 0 {
		limit = 20
	}
	rows, err := db.SQL().QueryContext(ctx, `
		SELECT id, org_id, event_type, recipient, subject, body_text, body_html,
			idempotency_key, status, provider_message_id, attempts, last_error,
			next_attempt_at, created_at, sent_at
		FROM email_logs
		WHERE status = 'queued' AND (next_attempt_at = '' OR next_attempt_at <= ?)
		ORDER BY created_at ASC LIMIT ?`, nowISO, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []EmailLog
	for rows.Next() {
		var l EmailLog
		var oid sql.NullString
		if err := rows.Scan(&l.ID, &oid, &l.EventType, &l.Recipient, &l.Subject, &l.BodyText, &l.BodyHTML,
			&l.IdempotencyKey, &l.Status, &l.ProviderMessageID, &l.Attempts, &l.LastError,
			&l.NextAttemptAt, &l.CreatedAt, &l.SentAt); err != nil {
			return nil, err
		}
		l.OrgID = oid.String
		out = append(out, l)
	}
	return out, rows.Err()
}
