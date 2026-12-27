package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Mount struct {
	ID           string `json:"id"`
	ServiceID    string `json:"service_id"`
	Kind         string `json:"kind"` // file, volume, bind
	HostPath     string `json:"host_path,omitempty"`
	TargetPath   string `json:"target_path"`
	Readonly     bool   `json:"readonly"`
	ContentEnc   string `json:"-"`
	ContentPlain string `json:"-"`
	Encrypted    bool   `json:"encrypted"`
	Mode         string `json:"mode"`
	CreatedAt    string `json:"created_at"`
	UpdatedAt    string `json:"updated_at"`
}

const mountCols = `id, service_id, kind, host_path, target_path, readonly, content_enc, content_plain, encrypted, mode, created_at, updated_at`

func scanMount(sc interface{ Scan(...any) error }) (*Mount, error) {
	var m Mount
	var hp, cEnc, cPlain sql.NullString
	var ro, enc int
	if err := sc.Scan(&m.ID, &m.ServiceID, &m.Kind, &hp, &m.TargetPath, &ro, &cEnc, &cPlain, &enc, &m.Mode, &m.CreatedAt, &m.UpdatedAt); err != nil {
		return nil, err
	}
	m.HostPath = hp.String
	m.Readonly = ro != 0
	m.ContentEnc = cEnc.String
	m.ContentPlain = cPlain.String
	m.Encrypted = enc != 0
	return &m, nil
}

func (d *DB) CreateMount(ctx context.Context, m *Mount) error {
	now := NowUTC()
	if m.CreatedAt == "" {
		m.CreatedAt = now
	}
	if m.UpdatedAt == "" {
		m.UpdatedAt = now
	}
	if m.Mode == "" {
		m.Mode = "0644"
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO mounts (`+mountCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ID, m.ServiceID, m.Kind, nullString(m.HostPath), m.TargetPath, boolToInt(m.Readonly),
		nullString(m.ContentEnc), nullString(m.ContentPlain), boolToInt(m.Encrypted), m.Mode, m.CreatedAt, m.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create mount: %w", err)
	}
	return nil
}

func (d *DB) GetMount(ctx context.Context, id string) (*Mount, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+mountCols+` FROM mounts WHERE id = ?`, id)
	m, err := scanMount(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return m, err
}

func (d *DB) ListMounts(ctx context.Context, serviceID string) ([]Mount, error) {
	q := `SELECT ` + mountCols + ` FROM mounts`
	var args []any
	if serviceID != "" {
		q += ` WHERE service_id = ?`
		args = append(args, serviceID)
	}
	q += ` ORDER BY created_at ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Mount{}
	for rows.Next() {
		m, err := scanMount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (d *DB) DeleteMount(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM mounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete mount")
}
