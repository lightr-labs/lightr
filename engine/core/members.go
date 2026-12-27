package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Member struct {
	ID        string `json:"id"`
	OrgID     string `json:"org_id"`
	UserID    string `json:"user_id"`
	Role      string `json:"role"` // owner | admin | developer | viewer
	Email     string `json:"email,omitempty"`
	Username  string `json:"username,omitempty"`
	Name      string `json:"name,omitempty"`
	AvatarURL string `json:"avatar_url,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (d *DB) CreateMember(ctx context.Context, m *Member) error {
	now := NowUTC()
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	if m.UpdatedAt == "" {
		m.UpdatedAt = now
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO members (id, org_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		m.ID, m.OrgID, m.UserID, m.Role, m.CreatedAt, m.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create member: %w", err)
	}
	return nil
}

func (d *DB) GetMember(ctx context.Context, orgID, userID string) (*Member, error) {
	var m Member
	err := d.sql.QueryRowContext(ctx, `
		SELECT m.id, m.org_id, m.user_id, m.role, u.email, u.username, u.name, u.avatar_url, m.created_at, m.updated_at
		FROM members m INNER JOIN users u ON u.id = m.user_id
		WHERE m.org_id = ? AND m.user_id = ?`, orgID, userID).
		Scan(&m.ID, &m.OrgID, &m.UserID, &m.Role, &m.Email, &m.Username, &m.Name, &m.AvatarURL, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &m, err
}

func (d *DB) ListMembers(ctx context.Context, orgID string) ([]Member, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT m.id, m.org_id, m.user_id, m.role, u.email, u.username, u.name, u.avatar_url, m.created_at, m.updated_at
		FROM members m INNER JOIN users u ON u.id = m.user_id
		WHERE m.org_id = ?
		ORDER BY m.created_at ASC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Member{}
	for rows.Next() {
		var m Member
		if err := rows.Scan(&m.ID, &m.OrgID, &m.UserID, &m.Role, &m.Email, &m.Username, &m.Name, &m.AvatarURL, &m.CreatedAt, &m.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (d *DB) CountOrgOwners(ctx context.Context, orgID string) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM members WHERE org_id = ? AND role = 'owner'`, orgID).Scan(&n)
	return n, err
}

func (d *DB) UpdateMemberRole(ctx context.Context, orgID, userID, role string) error {
	res, err := d.sql.ExecContext(ctx, `UPDATE members SET role = ?, updated_at = ? WHERE org_id = ? AND user_id = ?`,
		role, NowUTC(), orgID, userID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update member role")
}

func (d *DB) DeleteMember(ctx context.Context, orgID, userID string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM members WHERE org_id = ? AND user_id = ?`, orgID, userID)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete member")
}
