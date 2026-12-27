package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Project struct {
	ID        string `json:"id"`
	OrgID     string `json:"org_id,omitempty"`
	Name      string `json:"name"`
	Network   string `json:"network"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

func (d *DB) CreateProject(ctx context.Context, p *Project) error {
	now := NowUTC()
	if p.CreatedAt == "" {
		p.CreatedAt = now
	}
	if p.UpdatedAt == "" {
		p.UpdatedAt = now
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO projects (id, org_id, name, network, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		p.ID, nullString(p.OrgID), p.Name, p.Network, p.CreatedAt, p.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create project: %w", err)
	}
	return nil
}

func (d *DB) GetProject(ctx context.Context, id string) (*Project, error) {
	var p Project
	var orgID sql.NullString
	err := d.sql.QueryRowContext(ctx, `SELECT id, org_id, name, network, created_at, updated_at FROM projects WHERE id = ?`, id).
		Scan(&p.ID, &orgID, &p.Name, &p.Network, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	p.OrgID = orgID.String
	return &p, err
}

func (d *DB) ListProjects(ctx context.Context) ([]Project, error) {
	return d.ListOrgProjects(ctx, "")
}

func (d *DB) ListOrgProjects(ctx context.Context, orgID string) ([]Project, error) {
	q := `SELECT id, org_id, name, network, created_at, updated_at FROM projects`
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
	out := []Project{}
	for rows.Next() {
		var p Project
		var oid sql.NullString
		if err := rows.Scan(&p.ID, &oid, &p.Name, &p.Network, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.OrgID = oid.String
		out = append(out, p)
	}
	return out, rows.Err()
}

func (d *DB) UpdateProject(ctx context.Context, p *Project) error {
	p.UpdatedAt = NowUTC()
	res, err := d.sql.ExecContext(ctx, `UPDATE projects SET org_id = ?, name = ?, network = ?, updated_at = ? WHERE id = ?`,
		nullString(p.OrgID), p.Name, p.Network, p.UpdatedAt, p.ID)
	if err != nil {
		return err
	}
	return checkAffected(res, "update project")
}

func (d *DB) DeleteProject(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete project")
}
