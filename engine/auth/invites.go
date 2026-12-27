package auth

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

// Invite stores a single-use, time-bound, organization-scoped invite backed by auth_tokens.
type Invite struct {
	Hash      string `json:"hash,omitempty"`
	OrgID     string `json:"org_id"`
	Email     string `json:"email,omitempty"`
	Role      string `json:"role"` // owner | admin | developer | viewer
	CreatedBy string `json:"created_by"`
	ExpiresAt string `json:"expires_at"`
}

func validInviteRole(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "owner", "admin", "developer", "viewer":
		return strings.ToLower(strings.TrimSpace(role))
	case "member":
		return "developer"
	default:
		return "viewer"
	}
}

func CreateInvite(ctx context.Context, db *core.DB, role, createdBy string, ttl time.Duration) (rawToken string, inv Invite, err error) {
	return CreateOrgInvite(ctx, db, "", "", role, createdBy, ttl)
}

func CreateOrgInvite(ctx context.Context, db *core.DB, orgID, email, role, createdBy string, ttl time.Duration) (rawToken string, inv Invite, err error) {
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	rawToken, err = crypto.NewToken()
	if err != nil {
		return "", Invite{}, err
	}
	hash := crypto.HashToken(rawToken)
	inv = Invite{
		Hash:      hash,
		OrgID:     orgID,
		Email:     strings.ToLower(strings.TrimSpace(email)),
		Role:      validInviteRole(role),
		CreatedBy: createdBy,
		ExpiresAt: time.Now().UTC().Add(ttl).Format(time.RFC3339),
	}
	if err := db.CreateAuthToken(ctx, &core.AuthToken{
		TokenHash: hash,
		Kind:      "invite",
		OrgID:     inv.OrgID,
		Email:     inv.Email,
		Role:      inv.Role,
		CreatedBy: inv.CreatedBy,
		ExpiresAt: inv.ExpiresAt,
	}); err != nil {
		return "", Invite{}, err
	}
	return rawToken, inv, nil
}

func ListOrgInvites(ctx context.Context, db *core.DB, orgID string) ([]Invite, error) {
	rows, err := db.ListOrgAuthInvites(ctx, orgID)
	if err != nil {
		return nil, err
	}
	out := make([]Invite, 0, len(rows))
	now := time.Now().UTC()
	for _, r := range rows {
		if exp, err := time.Parse(time.RFC3339, r.ExpiresAt); err == nil && now.After(exp) {
			continue
		}
		out = append(out, Invite{
			Hash: r.TokenHash, OrgID: r.OrgID, Email: r.Email, Role: r.Role, CreatedBy: r.CreatedBy, ExpiresAt: r.ExpiresAt,
		})
	}
	return out, nil
}

func RevokeOrgInvite(ctx context.Context, db *core.DB, orgID, hash string) error {
	return db.DeleteOrgAuthInvite(ctx, orgID, hash)
}

// RedeemInvite validates expiry and exact email match inside a single BEGIN IMMEDIATE transaction
// BEFORE consuming the token in auth_tokens.
func RedeemInvite(ctx context.Context, db *core.DB, rawToken, expectedEmail string) (Invite, error) {
	if len(rawToken) < 32 {
		return Invite{}, errors.New("invalid invite token")
	}
	hash := crypto.HashToken(rawToken)
	var inv Invite
	err := db.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		var oid, cb sql.NullString
		var email, role, expStr, consumed string
		qErr := conn.QueryRowContext(ctx, `
			SELECT org_id, email, role, created_by, expires_at, consumed_at
			FROM auth_tokens WHERE token_hash = ? AND kind = 'invite'`, hash).
			Scan(&oid, &email, &role, &cb, &expStr, &consumed)
		if errors.Is(qErr, sql.ErrNoRows) || consumed != "" {
			return errors.New("invalid or already used invite token")
		}
		if qErr != nil {
			return qErr
		}
		exp, pErr := time.Parse(time.RFC3339, expStr)
		if pErr != nil || time.Now().UTC().After(exp) {
			return errors.New("invite token expired")
		}
		if email != "" && strings.ToLower(strings.TrimSpace(expectedEmail)) != strings.ToLower(strings.TrimSpace(email)) {
			return errors.New("invite email does not match")
		}
		res, uErr := conn.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at = ? WHERE token_hash = ? AND kind = 'invite' AND consumed_at = ''`,
			core.NowUTC(), hash)
		if uErr != nil {
			return uErr
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("invite token already consumed")
		}
		inv = Invite{Hash: hash, OrgID: oid.String, Email: email, Role: role, CreatedBy: cb.String, ExpiresAt: expStr}
		return nil
	})
	return inv, err
}
