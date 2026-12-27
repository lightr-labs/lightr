package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type AuthProvider struct {
	ID              string `json:"id"`
	Kind            string `json:"kind"` // google | github | oidc
	Name            string `json:"name"`
	IssuerURL       string `json:"issuer_url,omitempty"`
	AuthURL         string `json:"auth_url,omitempty"`
	TokenURL        string `json:"token_url,omitempty"`
	UserinfoURL     string `json:"userinfo_url,omitempty"`
	EmailsURL       string `json:"emails_url,omitempty"`
	ClientID        string `json:"client_id"`
	ClientSecretEnc string `json:"-"`
	HasSecret       bool   `json:"has_secret"`
	Enabled         bool   `json:"enabled"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

// AuthToken represents a single-use invite or magic login token row in auth_tokens.
type AuthToken struct {
	TokenHash  string
	Kind       string // invite | login
	OrgID      string
	UserID     string
	Email      string
	Role       string
	CreatedBy  string
	ExpiresAt  string
	ConsumedAt string
	CreatedAt  string
}

const authCols = `id, kind, name, issuer_url, auth_url, token_url, userinfo_url, emails_url, client_id, client_secret_enc, enabled, created_at, updated_at`

func scanAuth(sc interface{ Scan(...any) error }) (*AuthProvider, error) {
	var a AuthProvider
	var en int
	if err := sc.Scan(
		&a.ID, &a.Kind, &a.Name, &a.IssuerURL, &a.AuthURL, &a.TokenURL,
		&a.UserinfoURL, &a.EmailsURL, &a.ClientID, &a.ClientSecretEnc,
		&en, &a.CreatedAt, &a.UpdatedAt,
	); err != nil {
		return nil, err
	}
	a.Enabled = en != 0
	a.HasSecret = a.ClientSecretEnc != ""
	return &a, nil
}

func (d *DB) UpsertAuth(ctx context.Context, a *AuthProvider) error {
	now := NowUTC()
	a.Kind = strings.ToLower(strings.TrimSpace(a.Kind))
	if a.CreatedAt == "" {
		a.CreatedAt = now
	}
	a.UpdatedAt = now
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO auth_providers (`+authCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(kind) DO UPDATE SET
			name = excluded.name,
			issuer_url = excluded.issuer_url,
			auth_url = excluded.auth_url,
			token_url = excluded.token_url,
			userinfo_url = excluded.userinfo_url,
			emails_url = excluded.emails_url,
			client_id = excluded.client_id,
			client_secret_enc = CASE WHEN excluded.client_secret_enc != '' THEN excluded.client_secret_enc ELSE auth_providers.client_secret_enc END,
			enabled = excluded.enabled,
			updated_at = excluded.updated_at`,
		a.ID, a.Kind, a.Name, a.IssuerURL, a.AuthURL, a.TokenURL,
		a.UserinfoURL, a.EmailsURL, a.ClientID, a.ClientSecretEnc,
		boolToInt(a.Enabled), a.CreatedAt, a.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("upsert auth provider: %w", err)
	}
	return nil
}

func (d *DB) GetAuthByKind(ctx context.Context, kind string) (*AuthProvider, error) {
	a, err := scanAuth(d.sql.QueryRowContext(ctx, `SELECT `+authCols+` FROM auth_providers WHERE kind = ?`, strings.ToLower(strings.TrimSpace(kind))))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return a, err
}

func (d *DB) ListAuths(ctx context.Context) ([]AuthProvider, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+authCols+` FROM auth_providers ORDER BY kind ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuthProvider{}
	for rows.Next() {
		a, err := scanAuth(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *a)
	}
	return out, rows.Err()
}

func (d *DB) DeleteAuthByKind(ctx context.Context, kind string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM auth_providers WHERE kind = ?`, strings.ToLower(strings.TrimSpace(kind)))
	if err != nil {
		return err
	}
	return checkAffected(res, "delete auth provider")
}

// CreateAuthToken inserts an invite or login token row into auth_tokens.
func (d *DB) CreateAuthToken(ctx context.Context, t *AuthToken) error {
	if t.CreatedAt == "" {
		t.CreatedAt = NowUTC()
	}
	t.Email = strings.ToLower(strings.TrimSpace(t.Email))
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO auth_tokens (token_hash, kind, org_id, user_id, email, role, created_by, expires_at, consumed_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, (SELECT id FROM users WHERE id = ?), ?, '', ?)`,
		t.TokenHash, t.Kind, nullString(t.OrgID), nullString(t.UserID), t.Email, t.Role, nullString(t.CreatedBy), t.ExpiresAt, t.CreatedAt,
	)
	return err
}

const authTokCols = `token_hash, kind, org_id, user_id, email, role, created_by, expires_at, consumed_at, created_at`

func scanAuthToken(sc interface{ Scan(...any) error }) (*AuthToken, error) {
	var t AuthToken
	var oid, uid, cb sql.NullString
	if err := sc.Scan(&t.TokenHash, &t.Kind, &oid, &uid, &t.Email, &t.Role, &cb, &t.ExpiresAt, &t.ConsumedAt, &t.CreatedAt); err != nil {
		return nil, err
	}
	t.OrgID, t.UserID, t.CreatedBy = oid.String, uid.String, cb.String
	return &t, nil
}

func (d *DB) GetAuthToken(ctx context.Context, hash, kind string) (*AuthToken, error) {
	t, err := scanAuthToken(d.sql.QueryRowContext(ctx, `SELECT `+authTokCols+` FROM auth_tokens WHERE token_hash = ? AND kind = ?`, hash, kind))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return t, err
}

func (d *DB) ListOrgAuthInvites(ctx context.Context, orgID string) ([]AuthToken, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+authTokCols+` FROM auth_tokens WHERE kind = 'invite' AND org_id = ? AND consumed_at = '' ORDER BY created_at DESC`, orgID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AuthToken{}
	for rows.Next() {
		t, err := scanAuthToken(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *t)
	}
	return out, rows.Err()
}

func (d *DB) DeleteOrgAuthInvite(ctx context.Context, orgID, hash string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM auth_tokens WHERE token_hash = ? AND kind = 'invite' AND org_id = ? AND consumed_at = ''`, hash, orgID)
	if err != nil {
		return err
	}
	return checkAffected(res, "revoke invite")
}
