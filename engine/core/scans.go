package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Scan struct {
	ID            string `json:"id"`
	Mode          string `json:"mode"` // local | ai
	Provider      string `json:"provider,omitempty"`
	Model         string `json:"model,omitempty"`
	Status        string `json:"status"` // running | completed | failed
	Summary       string `json:"summary,omitempty"`
	FindingCount  int    `json:"finding_count"`
	CriticalCount int    `json:"critical_count"`
	HighCount     int    `json:"high_count"`
	MediumCount   int    `json:"medium_count"`
	LowCount      int    `json:"low_count"`
	Error         string `json:"error,omitempty"`
	CreatedAt     string `json:"created_at"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

type Warning struct {
	ID          string `json:"id"`
	ScanID      string `json:"scan_id"`
	ServiceID   string `json:"service_id,omitempty"`
	Severity    string `json:"severity"` // critical | high | medium | low
	Category    string `json:"category"`
	Title       string `json:"title"`
	Impact      string `json:"impact,omitempty"`
	Remediation string `json:"remediation,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Source      string `json:"source"` // local | ai
	Status      string `json:"status"` // active | acknowledged | dismissed
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func (d *DB) CreateScan(ctx context.Context, s *Scan) error {
	if s.CreatedAt == "" {
		s.CreatedAt = NowUTC()
	}
	if s.Mode == "" {
		s.Mode = "local"
	}
	if s.Status == "" {
		s.Status = "running"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO scans (id, mode, provider, model, status, summary, finding_count, critical_count, high_count, medium_count, low_count, error, created_at, finished_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.Mode, s.Provider, s.Model, s.Status, s.Summary,
		s.FindingCount, s.CriticalCount, s.HighCount, s.MediumCount, s.LowCount,
		s.Error, s.CreatedAt, s.FinishedAt,
	)
	if err != nil {
		return fmt.Errorf("create scan: %w", err)
	}
	return nil
}

func (d *DB) UpdateScan(ctx context.Context, s *Scan) error {
	res, err := d.sql.ExecContext(ctx, `
		UPDATE scans SET mode=?, provider=?, model=?, status=?, summary=?, finding_count=?, critical_count=?, high_count=?, medium_count=?, low_count=?, error=?, finished_at=?
		WHERE id=?`,
		s.Mode, s.Provider, s.Model, s.Status, s.Summary,
		s.FindingCount, s.CriticalCount, s.HighCount, s.MediumCount, s.LowCount,
		s.Error, s.FinishedAt, s.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update scan")
}

func (d *DB) GetScan(ctx context.Context, id string) (*Scan, error) {
	var s Scan
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, mode, provider, model, status, summary, finding_count, critical_count, high_count, medium_count, low_count, error, created_at, finished_at
		FROM scans WHERE id = ?`, id,
	).Scan(&s.ID, &s.Mode, &s.Provider, &s.Model, &s.Status, &s.Summary, &s.FindingCount, &s.CriticalCount, &s.HighCount, &s.MediumCount, &s.LowCount, &s.Error, &s.CreatedAt, &s.FinishedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func (d *DB) ListScans(ctx context.Context, limit int) ([]Scan, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, mode, provider, model, status, summary, finding_count, critical_count, high_count, medium_count, low_count, error, created_at, finished_at
		FROM scans ORDER BY created_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Scan{}
	for rows.Next() {
		var s Scan
		if err := rows.Scan(&s.ID, &s.Mode, &s.Provider, &s.Model, &s.Status, &s.Summary, &s.FindingCount, &s.CriticalCount, &s.HighCount, &s.MediumCount, &s.LowCount, &s.Error, &s.CreatedAt, &s.FinishedAt); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (d *DB) CreateWarning(ctx context.Context, w *Warning) error {
	now := NowUTC()
	if w.CreatedAt == "" {
		w.CreatedAt = now
	}
	if w.UpdatedAt == "" {
		w.UpdatedAt = now
	}
	if w.Source == "" {
		w.Source = "local"
	}
	if w.Status == "" {
		w.Status = "active"
	}
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO warnings (id, scan_id, service_id, severity, category, title, impact, remediation, fingerprint, source, status, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.ID, w.ScanID, sql.NullString{String: w.ServiceID, Valid: w.ServiceID != ""}, w.Severity, w.Category, w.Title,
		w.Impact, w.Remediation, w.Fingerprint, w.Source, w.Status, w.CreatedAt, w.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create warning: %w", err)
	}
	return nil
}

func (d *DB) GetWarning(ctx context.Context, id string) (*Warning, error) {
	var w Warning
	var svcID sql.NullString
	err := d.sql.QueryRowContext(ctx, `
		SELECT id, scan_id, service_id, severity, category, title, impact, remediation, fingerprint, source, status, created_at, updated_at
		FROM warnings WHERE id = ?`, id,
	).Scan(&w.ID, &w.ScanID, &svcID, &w.Severity, &w.Category, &w.Title, &w.Impact, &w.Remediation, &w.Fingerprint, &w.Source, &w.Status, &w.CreatedAt, &w.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	w.ServiceID = svcID.String
	return &w, nil
}

func (d *DB) ListWarnings(ctx context.Context, status, severity string, limit int) ([]Warning, error) {
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id, scan_id, service_id, severity, category, title, impact, remediation, fingerprint, source, status, created_at, updated_at
		FROM warnings
		WHERE (? = '' OR status = ?) AND (? = '' OR severity = ?)
		ORDER BY CASE severity WHEN 'critical' THEN 1 WHEN 'high' THEN 2 WHEN 'medium' THEN 3 ELSE 4 END, created_at DESC
		LIMIT ?`, status, status, severity, severity, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Warning{}
	for rows.Next() {
		var w Warning
		var svcID sql.NullString
		if err := rows.Scan(&w.ID, &w.ScanID, &svcID, &w.Severity, &w.Category, &w.Title, &w.Impact, &w.Remediation, &w.Fingerprint, &w.Source, &w.Status, &w.CreatedAt, &w.UpdatedAt); err != nil {
			return nil, err
		}
		w.ServiceID = svcID.String
		out = append(out, w)
	}
	return out, rows.Err()
}

func (d *DB) UpdateWarningStatus(ctx context.Context, id, status string) error {
	if status != "active" && status != "acknowledged" && status != "dismissed" {
		return fmt.Errorf("invalid warning status %q", status)
	}
	res, err := d.sql.ExecContext(ctx, `UPDATE warnings SET status = ?, updated_at = ? WHERE id = ?`, status, NowUTC(), id)
	if err != nil {
		return err
	}
	return checkAffected(res, "update warning status")
}
