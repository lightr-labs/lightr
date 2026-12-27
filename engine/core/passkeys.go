package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// ErrSignCountReplay is returned when monotonic sign_count update fails.
var ErrSignCountReplay = errors.New("passkey sign count did not advance")

type Passkey struct {
	ID           string `json:"id"`
	UserID       string `json:"user_id"`
	Name         string `json:"name"`
	CredentialID string `json:"credential_id"`
	PublicKey    string `json:"-"` // base64url SPKI DER bytes
	Alg          string `json:"alg"`
	SignCount    uint32 `json:"sign_count"`
	Transports   string `json:"transports,omitempty"` // hydrated from passkey_transports
	CreatedAt    string `json:"created_at"`
	LastUsedAt   string `json:"last_used_at,omitempty"`
}

const pkCols = `id, user_id, name, credential_id, public_key, alg, sign_count, created_at, last_used_at`

func scanPasskey(sc interface{ Scan(...any) error }) (*Passkey, error) {
	var p Passkey
	var cnt int64
	if err := sc.Scan(&p.ID, &p.UserID, &p.Name, &p.CredentialID, &p.PublicKey, &p.Alg, &cnt, &p.CreatedAt, &p.LastUsedAt); err != nil {
		return nil, err
	}
	p.SignCount = uint32(cnt)
	return &p, nil
}

func (d *DB) hydratePasskeyTransports(ctx context.Context, p *Passkey) {
	rows, err := d.sql.QueryContext(ctx, `SELECT transport FROM passkey_transports WHERE passkey_id = ? ORDER BY transport ASC`, p.ID)
	if err != nil {
		p.Transports = "[]"
		return
	}
	defer rows.Close()
	var list []string
	for rows.Next() {
		var tr string
		if rows.Scan(&tr) == nil && tr != "" {
			list = append(list, tr)
		}
	}
	if len(list) == 0 {
		p.Transports = "[]"
		return
	}
	b, _ := json.Marshal(list)
	p.Transports = string(b)
}

func (d *DB) CreatePasskey(ctx context.Context, p *Passkey) error {
	if p.CreatedAt == "" {
		p.CreatedAt = NowUTC()
	}
	if p.Alg == "" {
		p.Alg = "ES256"
	}
	var trs []string
	if p.Transports != "" && p.Transports != "[]" {
		_ = json.Unmarshal([]byte(p.Transports), &trs)
	}
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `INSERT INTO passkeys (`+pkCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			p.ID, p.UserID, p.Name, p.CredentialID, p.PublicKey, p.Alg, int64(p.SignCount), p.CreatedAt, p.LastUsedAt,
		); err != nil {
			return fmt.Errorf("create passkey: %w", err)
		}
		for _, t := range trs {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			if _, err := conn.ExecContext(ctx, `INSERT OR IGNORE INTO passkey_transports (passkey_id, transport) VALUES (?, ?)`, p.ID, t); err != nil {
				return err
			}
		}
		return nil
	})
}

func (d *DB) GetPasskey(ctx context.Context, id string) (*Passkey, error) {
	p, err := scanPasskey(d.sql.QueryRowContext(ctx, `SELECT `+pkCols+` FROM passkeys WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydratePasskeyTransports(ctx, p)
	return p, nil
}

func (d *DB) GetPasskeyByCredID(ctx context.Context, credID string) (*Passkey, error) {
	p, err := scanPasskey(d.sql.QueryRowContext(ctx, `SELECT `+pkCols+` FROM passkeys WHERE credential_id = ?`, credID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydratePasskeyTransports(ctx, p)
	return p, nil
}

func (d *DB) ListPasskeys(ctx context.Context, userID string) ([]Passkey, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+pkCols+` FROM passkeys WHERE user_id = ? ORDER BY created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Passkey{}
	for rows.Next() {
		p, err := scanPasskey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydratePasskeyTransports(ctx, &out[i])
	}
	return out, nil
}

// TouchPasskey enforces monotonic sign_count atomically in SQL.
func (d *DB) TouchPasskey(ctx context.Context, id string, signCount uint32) error {
	res, err := d.sql.ExecContext(ctx, `
		UPDATE passkeys SET sign_count = ?, last_used_at = ?
		WHERE id = ? AND ((sign_count = 0 AND ? = 0) OR sign_count < ?)`,
		int64(signCount), NowUTC(), id, int64(signCount), int64(signCount))
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrSignCountReplay
	}
	return nil
}

func (d *DB) DeletePasskey(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM passkeys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete passkey")
}
