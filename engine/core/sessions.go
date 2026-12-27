package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

type Session struct {
	ID        string `json:"id"`
	UserID    string `json:"user_id"`
	OrgID     string `json:"org_id,omitempty"`
	TokenHash string `json:"-"`
	IP        string `json:"ip,omitempty"`
	UserAgent string `json:"user_agent,omitempty"`
	ExpiresAt string `json:"expires_at"`
	CreatedAt string `json:"created_at"`
}

const sessionCols = `id, user_id, org_id, token_hash, ip, user_agent, expires_at, created_at`

func scanSession(sc interface{ Scan(...any) error }) (*Session, error) {
	var s Session
	var orgID sql.NullString
	if err := sc.Scan(&s.ID, &s.UserID, &orgID, &s.TokenHash, &s.IP, &s.UserAgent, &s.ExpiresAt, &s.CreatedAt); err != nil {
		return nil, err
	}
	s.OrgID = orgID.String
	return &s, nil
}

func (d *DB) CreateSession(ctx context.Context, s *Session) error {
	if s.CreatedAt == "" {
		s.CreatedAt = NowUTC()
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO sessions (`+sessionCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		s.ID, s.UserID, nullString(s.OrgID), s.TokenHash, s.IP, s.UserAgent, s.ExpiresAt, s.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

func (d *DB) GetSession(ctx context.Context, id string) (*Session, error) {
	s, err := scanSession(d.sql.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

func (d *DB) GetSessionByHash(ctx context.Context, hash string) (*Session, error) {
	s, err := scanSession(d.sql.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE token_hash = ?`, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return s, err
}

func (d *DB) ListSessions(ctx context.Context, userID string) ([]Session, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+sessionCols+` FROM sessions WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Session{}
	for rows.Next() {
		s, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *s)
	}
	return out, rows.Err()
}

func (d *DB) UpdateSessionOrg(ctx context.Context, sessionID, orgID string) error {
	res, err := d.sql.ExecContext(ctx, `UPDATE sessions SET org_id = ? WHERE id = ?`, nullString(orgID), sessionID)
	if err != nil {
		return err
	}
	return checkAffected(res, "update session org")
}

func (d *DB) DeleteSession(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM sessions WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete session")
}

func (d *DB) DeleteUserSessionsExcept(ctx context.Context, userID, keepID string) error {
	_, err := d.sql.ExecContext(ctx, `DELETE FROM sessions WHERE user_id = ? AND id != ?`, userID, keepID)
	return err
}
