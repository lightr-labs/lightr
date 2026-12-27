package core

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

type Audit struct {
	ID        string `json:"id"`
	KeyID     string `json:"key_id,omitempty"`
	UserID    string `json:"user_id,omitempty"`
	OrgID     string `json:"org_id,omitempty"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Resource  string `json:"resource,omitempty"`
	TargetID  string `json:"target_id,omitempty"`
	Status    int    `json:"status"`
	IP        string `json:"ip,omitempty"`
	CreatedAt string `json:"created_at"`
}

func (d *DB) CreateAudit(ctx context.Context, a *Audit) error {
	if a.CreatedAt == "" {
		a.CreatedAt = NowUTC()
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO audits (id, key_id, user_id, org_id, method, path, resource, target_id, status, ip, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.ID, nullString(a.KeyID), nullString(a.UserID), nullString(a.OrgID), a.Method, a.Path, nullString(a.Resource), nullString(a.TargetID), a.Status, nullString(a.IP), a.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create audit: %w", err)
	}
	return nil
}

type AuditFilter struct {
	OrgID    string
	Method   string
	Resource string
	TargetID string
	Limit    int
}

func (d *DB) ListAudits(ctx context.Context, f AuditFilter) ([]Audit, error) {
	limit := f.Limit
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var where []string
	var args []any
	if f.OrgID != "" {
		where = append(where, "org_id = ?")
		args = append(args, f.OrgID)
	}
	if f.Method != "" {
		where = append(where, "method = ?")
		args = append(args, strings.ToUpper(f.Method))
	}
	if f.Resource != "" {
		where = append(where, "resource = ?")
		args = append(args, f.Resource)
	}
	if f.TargetID != "" {
		where = append(where, "target_id = ?")
		args = append(args, f.TargetID)
	}
	q := `SELECT id, key_id, user_id, org_id, method, path, resource, target_id, status, ip, created_at FROM audits`
	if len(where) > 0 {
		q += ` WHERE ` + strings.Join(where, " AND ")
	}
	q += ` ORDER BY created_at DESC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Audit{}
	for rows.Next() {
		var a Audit
		var keyID, uid, oid, res, tid, ip sql.NullString
		if err := rows.Scan(&a.ID, &keyID, &uid, &oid, &a.Method, &a.Path, &res, &tid, &a.Status, &ip, &a.CreatedAt); err != nil {
			return nil, err
		}
		a.KeyID = keyID.String
		a.UserID = uid.String
		a.OrgID = oid.String
		a.Resource = res.String
		a.TargetID = tid.String
		a.IP = ip.String
		out = append(out, a)
	}
	return out, rows.Err()
}
