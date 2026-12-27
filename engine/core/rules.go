package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Rule struct {
	ID          string `json:"id"`
	DomainID    string `json:"domain_id,omitempty"` // empty = reusable template rule
	Kind        string `json:"kind"`
	Name        string `json:"name"`
	ConfigEnc   string `json:"-"`
	ConfigPlain string `json:"-"`
	Encrypted   bool   `json:"encrypted"`
	Priority    int    `json:"priority"`
	Enabled     bool   `json:"enabled"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const ruleCols = `id, domain_id, kind, name, config_enc, config_plain, encrypted, priority, enabled, created_at, updated_at`

func scanRule(sc interface{ Scan(...any) error }) (*Rule, error) {
	var r Rule
	var domID, cEnc, cPlain sql.NullString
	var enc, en int
	if err := sc.Scan(&r.ID, &domID, &r.Kind, &r.Name, &cEnc, &cPlain, &enc, &r.Priority, &en, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	r.DomainID = domID.String
	r.ConfigEnc = cEnc.String
	r.ConfigPlain = cPlain.String
	r.Encrypted = enc != 0
	r.Enabled = en != 0
	return &r, nil
}

func (d *DB) CreateRule(ctx context.Context, r *Rule) error {
	now := NowUTC()
	if r.CreatedAt == "" {
		r.CreatedAt = now
	}
	if r.UpdatedAt == "" {
		r.UpdatedAt = now
	}
	if r.Priority == 0 {
		r.Priority = 100
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO rules (`+ruleCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, nullString(r.DomainID), r.Kind, r.Name, nullString(r.ConfigEnc), nullString(r.ConfigPlain),
		boolToInt(r.Encrypted), r.Priority, boolToInt(r.Enabled), r.CreatedAt, r.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create rule: %w", err)
	}
	return nil
}

func (d *DB) GetRule(ctx context.Context, id string) (*Rule, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+ruleCols+` FROM rules WHERE id = ?`, id)
	r, err := scanRule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return r, err
}

func (d *DB) ListRules(ctx context.Context, domainID string) ([]Rule, error) {
	q := `SELECT ` + ruleCols + ` FROM rules`
	var args []any
	if domainID != "" {
		q += ` WHERE domain_id = ?`
		args = append(args, domainID)
	}
	q += ` ORDER BY priority ASC, created_at ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Rule{}
	for rows.Next() {
		r, err := scanRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

func (d *DB) UpdateRule(ctx context.Context, r *Rule) error {
	r.UpdatedAt = NowUTC()
	res, err := d.sql.ExecContext(ctx, `
		UPDATE rules SET domain_id = ?, kind = ?, name = ?, config_enc = ?, config_plain = ?,
		       encrypted = ?, priority = ?, enabled = ?, updated_at = ? WHERE id = ?`,
		nullString(r.DomainID), r.Kind, r.Name, nullString(r.ConfigEnc), nullString(r.ConfigPlain),
		boolToInt(r.Encrypted), r.Priority, boolToInt(r.Enabled), r.UpdatedAt, r.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update rule")
}

func (d *DB) DeleteRule(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM rules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete rule")
}
