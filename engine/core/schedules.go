package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Schedule struct {
	ID         string `json:"id"`
	ServiceID  string `json:"service_id,omitempty"`
	ProviderID string `json:"provider_id,omitempty"`
	Kind       string `json:"kind"` // backup, exec, oneoff, state
	Name       string `json:"name"`
	Cron       string `json:"cron"`
	Timezone   string `json:"timezone"`
	Command    string `json:"command"`
	Retention  int    `json:"retention"`
	Encrypt    bool   `json:"encrypt"`
	Timeout    int    `json:"timeout"`
	Enabled    bool   `json:"enabled"`
	LastRunAt  string `json:"last_run_at,omitempty"`
	LastStatus string `json:"last_status,omitempty"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`
}

const scheduleCols = `id, service_id, provider_id, kind, name, cron, timezone, command, retention, encrypt, timeout, enabled, last_run_at, last_status, created_at, updated_at`

func scanSchedule(sc interface{ Scan(...any) error }) (*Schedule, error) {
	var s Schedule
	var svcID, provID, lastRun, lastStatus sql.NullString
	var enc, en int
	if err := sc.Scan(&s.ID, &svcID, &provID, &s.Kind, &s.Name, &s.Cron, &s.Timezone, &s.Command, &s.Retention, &enc, &s.Timeout, &en, &lastRun, &lastStatus, &s.CreatedAt, &s.UpdatedAt); err != nil {
		return nil, err
	}
	s.ServiceID = svcID.String
	s.ProviderID = provID.String
	s.Encrypt = enc != 0
	s.Enabled = en != 0
	s.LastRunAt = lastRun.String
	s.LastStatus = lastStatus.String
	return &s, nil
}

func (d *DB) CreateSchedule(ctx context.Context, s *Schedule) error {
	now := NowUTC()
	if s.CreatedAt == "" {
		s.CreatedAt = now
	}
	if s.UpdatedAt == "" {
		s.UpdatedAt = now
	}
	if s.Timezone == "" {
		s.Timezone = "UTC"
	}
	if s.Retention <= 0 {
		s.Retention = 7
	}
	if s.Timeout <= 0 {
		s.Timeout = 300
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO schedules (`+scheduleCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, nullString(s.ServiceID), nullString(s.ProviderID), s.Kind, s.Name, s.Cron, s.Timezone,
		s.Command, s.Retention, boolToInt(s.Encrypt), s.Timeout, boolToInt(s.Enabled),
		nullString(s.LastRunAt), nullString(s.LastStatus), s.CreatedAt, s.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create schedule: %w", err)
	}
	return nil
}

func (d *DB) GetSchedule(ctx context.Context, id string) (*Schedule, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+scheduleCols+` FROM schedules WHERE id = ?`, id)
	s, err := scanSchedule(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

func (d *DB) ListSchedules(ctx context.Context, serviceID, kind string) ([]Schedule, error) {
	q := `SELECT ` + scheduleCols + ` FROM schedules WHERE 1=1`
	var args []any
	if serviceID != "" {
		q += ` AND service_id = ?`
		args = append(args, serviceID)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, id ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Schedule{}
	for rows.Next() {
		s, err := scanSchedule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) UpdateSchedule(ctx context.Context, s *Schedule) error {
	s.UpdatedAt = NowUTC()
	res, err := d.sql.ExecContext(ctx, `
		UPDATE schedules SET service_id = ?, provider_id = ?, kind = ?, name = ?, cron = ?, timezone = ?,
		       command = ?, retention = ?, encrypt = ?, timeout = ?, enabled = ?, last_run_at = ?, last_status = ?, updated_at = ?
		WHERE id = ?`,
		nullString(s.ServiceID), nullString(s.ProviderID), s.Kind, s.Name, s.Cron, s.Timezone,
		s.Command, s.Retention, boolToInt(s.Encrypt), s.Timeout, boolToInt(s.Enabled),
		nullString(s.LastRunAt), nullString(s.LastStatus), s.UpdatedAt, s.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update schedule")
}

func (d *DB) DeleteSchedule(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM schedules WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete schedule")
}
