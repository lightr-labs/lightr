package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Env struct {
	ID          string `json:"id"`
	OrgID       string `json:"org_id,omitempty"`
	ProjectID   string `json:"project_id,omitempty"`
	ServiceID   string `json:"service_id,omitempty"` // empty = project-level shared env
	Environment string `json:"environment,omitempty"`
	Key         string `json:"key"`
	ValueEnc    string `json:"-"`
	ValuePlain  string `json:"-"`
	Encrypted   bool   `json:"encrypted"`
	BuildArg    bool   `json:"build_arg"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

const envCols = `id, org_id, project_id, service_id, environment, key, value_enc, value_plain, encrypted, build_arg, created_at, updated_at`

func scanEnv(sc interface{ Scan(...any) error }) (*Env, error) {
	var e Env
	var orgID, projID, svcID, vEnc, vPlain sql.NullString
	var enc, barg int
	if err := sc.Scan(&e.ID, &orgID, &projID, &svcID, &e.Environment, &e.Key, &vEnc, &vPlain, &enc, &barg, &e.CreatedAt, &e.UpdatedAt); err != nil {
		return nil, err
	}
	e.OrgID = orgID.String
	e.ProjectID = projID.String
	e.ServiceID = svcID.String
	e.ValueEnc = vEnc.String
	e.ValuePlain = vPlain.String
	e.Encrypted = enc != 0
	e.BuildArg = barg != 0
	return &e, nil
}

func (d *DB) CreateEnv(ctx context.Context, e *Env) error {
	now := NowUTC()
	if e.CreatedAt == "" {
		e.CreatedAt = now
	}
	if e.UpdatedAt == "" {
		e.UpdatedAt = now
	}
	if e.ServiceID != "" && e.ProjectID == "" {
		if svc, err := d.GetService(ctx, e.ServiceID); err == nil {
			e.ProjectID = svc.ProjectID
			if e.Environment == "" {
				e.Environment = svc.Environment
			}
		}
	}
	if e.OrgID == "" && e.ProjectID != "" {
		if p, err := d.GetProject(ctx, e.ProjectID); err == nil {
			e.OrgID = p.OrgID
		}
	}
	if e.Environment == "" {
		e.Environment = "prod"
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO envs (`+envCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.ID, nullString(e.OrgID), nullString(e.ProjectID), nullString(e.ServiceID), e.Environment, e.Key,
		nullString(e.ValueEnc), nullString(e.ValuePlain),
		boolToInt(e.Encrypted), boolToInt(e.BuildArg), e.CreatedAt, e.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create env: %w", err)
	}
	return nil
}

func (d *DB) GetEnv(ctx context.Context, id string) (*Env, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+envCols+` FROM envs WHERE id = ?`, id)
	e, err := scanEnv(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

func (d *DB) GetEnvByKey(ctx context.Context, serviceID, key string) (*Env, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+envCols+` FROM envs WHERE service_id = ? AND key = ?`, serviceID, key)
	e, err := scanEnv(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

func (d *DB) GetProjectEnvByKey(ctx context.Context, projectID, environment, key string) (*Env, error) {
	if environment == "" {
		environment = "prod"
	}
	row := d.sql.QueryRowContext(ctx, `SELECT `+envCols+` FROM envs WHERE project_id = ? AND service_id IS NULL AND environment = ? AND key = ?`, projectID, environment, key)
	e, err := scanEnv(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return e, err
}

func (d *DB) ListEnvs(ctx context.Context, serviceID string) ([]Env, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+envCols+` FROM envs WHERE service_id = ? ORDER BY key ASC`, serviceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Env{}
	for rows.Next() {
		e, err := scanEnv(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

func (d *DB) ListProjectEnvs(ctx context.Context, projectID, environment string) ([]Env, error) {
	q := `SELECT ` + envCols + ` FROM envs WHERE project_id = ? AND service_id IS NULL`
	args := []any{projectID}
	if environment != "" {
		q += ` AND environment = ?`
		args = append(args, environment)
	}
	q += ` ORDER BY key ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Env{}
	for rows.Next() {
		e, err := scanEnv(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *e)
	}
	return out, rows.Err()
}

func (d *DB) UpdateEnv(ctx context.Context, e *Env) error {
	e.UpdatedAt = NowUTC()
	if e.Environment == "" {
		e.Environment = "prod"
	}
	res, err := d.sql.ExecContext(ctx, `
		UPDATE envs SET environment = ?, key = ?, value_enc = ?, value_plain = ?, encrypted = ?, build_arg = ?, updated_at = ? WHERE id = ?`,
		e.Environment, e.Key, nullString(e.ValueEnc), nullString(e.ValuePlain), boolToInt(e.Encrypted), boolToInt(e.BuildArg), e.UpdatedAt, e.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update env")
}

func (d *DB) DeleteEnv(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM envs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete env")
}
