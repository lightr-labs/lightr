package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type Identity struct {
	ID         string `json:"id"`
	UserID     string `json:"user_id"`
	Provider   string `json:"provider"` // google | github | oidc
	ProviderID string `json:"auth_provider_id,omitempty"`
	Subject    string `json:"subject"`
	Email      string `json:"email"`
	CreatedAt  string `json:"created_at"`
}

const idCols = `id, user_id, provider, auth_provider_id, subject, email, created_at`

func scanIdentity(sc interface{ Scan(...any) error }) (*Identity, error) {
	var it Identity
	var pid sql.NullString
	if err := sc.Scan(&it.ID, &it.UserID, &it.Provider, &pid, &it.Subject, &it.Email, &it.CreatedAt); err != nil {
		return nil, err
	}
	it.ProviderID = pid.String
	return &it, nil
}

func (d *DB) CreateIdentity(ctx context.Context, it *Identity) error {
	if it.CreatedAt == "" {
		it.CreatedAt = NowUTC()
	}
	it.Provider = strings.ToLower(strings.TrimSpace(it.Provider))
	it.Email = strings.ToLower(strings.TrimSpace(it.Email))
	_, err := d.sql.ExecContext(ctx, `INSERT INTO identities (`+idCols+`) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		it.ID, it.UserID, it.Provider, nullString(it.ProviderID), it.Subject, it.Email, it.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("create identity: %w", err)
	}
	return nil
}

func (d *DB) GetIdentity(ctx context.Context, id string) (*Identity, error) {
	it, err := scanIdentity(d.sql.QueryRowContext(ctx, `SELECT `+idCols+` FROM identities WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return it, err
}

func (d *DB) GetIdentityBySubject(ctx context.Context, provider, subject string) (*Identity, error) {
	it, err := scanIdentity(d.sql.QueryRowContext(ctx, `SELECT `+idCols+` FROM identities WHERE provider = ? AND subject = ?`,
		strings.ToLower(strings.TrimSpace(provider)), subject))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return it, err
}

func (d *DB) ListIdentities(ctx context.Context, userID string) ([]Identity, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+idCols+` FROM identities WHERE user_id = ? ORDER BY created_at ASC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Identity{}
	for rows.Next() {
		it, err := scanIdentity(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *it)
	}
	return out, rows.Err()
}

func (d *DB) DeleteIdentity(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM identities WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete identity")
}
