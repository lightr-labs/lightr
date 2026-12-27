package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Setting struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	Secret    bool   `json:"secret,omitempty"`
	UpdatedAt string `json:"updated_at"`
}

func isSecretSettingKey(key string) bool {
	k := strings.ToLower(strings.TrimSpace(key))
	return k == "bridge_secret_hash" ||
		k == "ai_api_key_enc" ||
		strings.Contains(k, "_secret") ||
		strings.Contains(k, "_token") ||
		strings.Contains(k, "_key_enc") ||
		strings.HasPrefix(k, "gh_manifest_state:")
}

func (d *DB) GetSetting(ctx context.Context, key string) (*Setting, error) {
	var s Setting
	var sec int
	err := d.sql.QueryRowContext(ctx, `SELECT key, value, secret, updated_at FROM settings WHERE key = ?`, key).
		Scan(&s.Key, &s.Value, &sec, &s.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get setting %q: %w", key, err)
	}
	s.Secret = sec != 0
	return &s, nil
}

func (d *DB) SetSetting(ctx context.Context, key, value string) (*Setting, error) {
	now := NowUTC()
	sec := isSecretSettingKey(key)
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO settings (key, value, secret, updated_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, secret = excluded.secret, updated_at = excluded.updated_at`,
		key, value, boolToInt(sec), now,
	)
	if err != nil {
		return nil, fmt.Errorf("set setting %q: %w", key, err)
	}
	return &Setting{Key: key, Value: value, Secret: sec, UpdatedAt: now}, nil
}

func (d *DB) ListSettings(ctx context.Context) ([]Setting, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT key, value, secret, updated_at FROM settings ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Setting{}
	for rows.Next() {
		var s Setting
		var sec int
		if err := rows.Scan(&s.Key, &s.Value, &sec, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.Secret = sec != 0
		out = append(out, s)
	}
	return out, rows.Err()
}

// ListPublicSettings returns only non-secret scalar settings (secret=0).
func (d *DB) ListPublicSettings(ctx context.Context) ([]Setting, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT key, value, secret, updated_at FROM settings WHERE secret = 0 ORDER BY key ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Setting{}
	for rows.Next() {
		var s Setting
		var sec int
		if err := rows.Scan(&s.Key, &s.Value, &sec, &s.UpdatedAt); err != nil {
			return nil, err
		}
		s.Secret = false
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) DeleteSetting(ctx context.Context, key string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, key)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete setting")
}
