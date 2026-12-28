package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Key struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id,omitempty"`
	OrgID     string `json:"org_id,omitempty"`
	Name      string `json:"name"`
	Prefix    string `json:"prefix,omitempty"`
	Hash      string `json:"-"`
	Scope     string `json:"scope"`
	ExpiresAt string `json:"expires_at,omitempty"`
	UsedAt    string `json:"used_at,omitempty"`
	CreatedAt string `json:"created_at"`
}

func (d *DB) CreateKey(ctx context.Context, k *Key) error {
	if k.CreatedAt == "" {
		k.CreatedAt = NowUTC()
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO keys (id, user_id, org_id, name, prefix, hash, scope, expires_at, used_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		k.ID, nullString(k.UserID), nullString(k.OrgID), k.Name, k.Prefix, k.Hash, k.Scope, nullString(k.ExpiresAt), nullString(k.UsedAt), k.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create key: %w", err)
	}
	return nil
}

func (d *DB) GetKey(ctx context.Context, id string) (*Key, error) {
	var k Key
	var uid, oid, exp, used sql.NullString
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, user_id, org_id, name, prefix, hash, scope, expires_at, used_at, created_at
		FROM keys WHERE id = ?`, id).
		Scan(&k.ID, &uid, &oid, &k.Name, &k.Prefix, &k.Hash, &k.Scope, &exp, &used, &k.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	k.UserID = uid.String
	k.OrgID = oid.String
	k.ExpiresAt = exp.String
	k.UsedAt = used.String
	return &k, nil
}

func (d *DB) ListKeys(ctx context.Context) ([]Key, error) {
	return d.ListOrgKeys(ctx, "")
}

func (d *DB) ListOrgKeys(ctx context.Context, orgID string) ([]Key, error) {
	q := `SELECT id, user_id, org_id, name, prefix, hash, scope, expires_at, used_at, created_at FROM keys`
	var args []any
	if orgID != "" {
		q += ` WHERE org_id = ?`
		args = append(args, orgID)
	}
	q += ` ORDER BY created_at DESC, id ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Key{}
	for rows.Next() {
		var k Key
		var uid, oid, exp, used sql.NullString
		if err := rows.Scan(&k.ID, &uid, &oid, &k.Name, &k.Prefix, &k.Hash, &k.Scope, &exp, &used, &k.CreatedAt); err != nil {
			return nil, err
		}
		k.UserID = uid.String
		k.OrgID = oid.String
		k.ExpiresAt = exp.String
		k.UsedAt = used.String
		out = append(out, k)
	}
	return out, rows.Err()
}

func (d *DB) TouchKey(ctx context.Context, id string) error {
	_, err := d.sql.ExecContext(ctx, `UPDATE keys SET used_at = ? WHERE id = ?`, NowUTC(), id)
	return err
}

func (d *DB) DeleteKey(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM keys WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete key")
}
