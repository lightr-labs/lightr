package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

const DefaultOrgID = "0000000000000001"

type Org struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Slug      string `json:"slug"`
	LogoURL   string `json:"logo_url,omitempty"`
	Role      string `json:"role,omitempty"` // Populated by ListUserOrgs
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (d *DB) CreateOrg(ctx context.Context, o *Org) error {
	now := NowUTC()
	o.Slug = strings.ToLower(strings.TrimSpace(o.Slug))
	if o.Slug == "" {
		o.Slug = SanitizeCodeBase(o.Name)
	}
	if o.CreatedAt == "" {
		o.CreatedAt = now
	}
	if o.UpdatedAt == "" {
		o.UpdatedAt = now
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO orgs (id, name, slug, logo_url, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		o.ID, strings.TrimSpace(o.Name), o.Slug, strings.TrimSpace(o.LogoURL), o.CreatedAt, o.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create org: %w", err)
	}
	return nil
}

func (d *DB) GetOrg(ctx context.Context, id string) (*Org, error) {
	var o Org
	err := d.sql.QueryRowContext(ctx, `SELECT id, name, slug, logo_url, created_at, updated_at FROM orgs WHERE id = ?`, id).
		Scan(&o.ID, &o.Name, &o.Slug, &o.LogoURL, &o.CreatedAt, &o.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return &o, err
}

func (d *DB) ListOrgs(ctx context.Context) ([]Org, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT id, name, slug, logo_url, created_at, updated_at FROM orgs ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Org{}
	for rows.Next() {
		var o Org
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.LogoURL, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (d *DB) ListUserOrgs(ctx context.Context, userID string) ([]Org, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT o.id, o.name, o.slug, o.logo_url, m.role, o.created_at, o.updated_at
		FROM orgs o
		INNER JOIN members m ON m.org_id = o.id
		WHERE m.user_id = ?
		ORDER BY o.created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Org{}
	for rows.Next() {
		var o Org
		if err := rows.Scan(&o.ID, &o.Name, &o.Slug, &o.LogoURL, &o.Role, &o.CreatedAt, &o.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (d *DB) UpdateOrg(ctx context.Context, o *Org) error {
	o.UpdatedAt = NowUTC()
	o.Slug = strings.ToLower(strings.TrimSpace(o.Slug))
	res, err := d.sql.ExecContext(ctx, `UPDATE orgs SET name = ?, slug = ?, logo_url = ?, updated_at = ? WHERE id = ?`,
		strings.TrimSpace(o.Name), o.Slug, strings.TrimSpace(o.LogoURL), o.UpdatedAt, o.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update org")
}

func (d *DB) DeleteOrg(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM orgs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete org")
}

func (d *DB) CountOrgServices(ctx context.Context, orgID string) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `
		SELECT COUNT(*) FROM services s
		INNER JOIN projects p ON p.id = s.project_id
		WHERE p.org_id = ?`, orgID).Scan(&n)
	return n, err
}

func (d *DB) CountProjectServices(ctx context.Context, projectID string) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM services WHERE project_id = ?`, projectID).Scan(&n)
	return n, err
}
