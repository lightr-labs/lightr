package auth

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"net/url"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

const SettingBridgeHash = "bridge_secret_hash"

// LoginToken binds a single-use 10-minute passwordless login link backed by auth_tokens.
type LoginToken struct {
	UserID    string `json:"user_id,omitempty"`
	Email     string `json:"email,omitempty"`
	CreatedBy string `json:"created_by,omitempty"`
	ExpiresAt string `json:"expires_at"`
}

// RotateBridgeSecret generates a fresh 64-char hex Bridge Secret, stores ONLY its SHA-256 hash,
// and returns the raw secret once.
func RotateBridgeSecret(ctx context.Context, db *core.DB) (string, error) {
	raw, err := crypto.NewToken()
	if err != nil {
		return "", err
	}
	if _, err := db.SetSetting(ctx, SettingBridgeHash, crypto.HashToken(raw)); err != nil {
		return "", err
	}
	return raw, nil
}

// VerifyBridgeSecret compares the provided secret header against the stored SHA-256 digest in constant time.
func VerifyBridgeSecret(ctx context.Context, db *core.DB, raw string) bool {
	if strings.TrimSpace(raw) == "" {
		return false
	}
	st, err := db.GetSetting(ctx, SettingBridgeHash)
	if err != nil || len(st.Value) != 64 {
		return false
	}
	got := crypto.HashToken(strings.TrimSpace(raw))
	return subtle.ConstantTimeCompare([]byte(st.Value), []byte(got)) == 1
}

// ValidateFrontendRedirect enforces exact scheme+host+port match against the saved Frontend URL.
func ValidateFrontendRedirect(uiOrigin, rawRedirect string) error {
	if strings.ContainsAny(rawRedirect, "\\\r\n\t") {
		return errors.New("invalid redirect url characters")
	}
	base, err := url.Parse(strings.TrimRight(strings.TrimSpace(uiOrigin), "/"))
	if err != nil || (base.Scheme != "https" && base.Scheme != "http") || base.Host == "" {
		return errors.New("frontend ui_origin is not configured")
	}
	target, err := url.Parse(strings.TrimSpace(rawRedirect))
	if err != nil || (target.Scheme != "https" && target.Scheme != "http") || target.Host == "" {
		return errors.New("invalid redirect url")
	}
	if !strings.EqualFold(base.Scheme, target.Scheme) || !strings.EqualFold(base.Host, target.Host) {
		return errors.New("redirect origin does not match configured frontend URL")
	}
	return nil
}

// IssueLoginToken creates a single-use 64-char hex token (default 10m TTL), stores ONLY its
// SHA-256 hash in auth_tokens, and returns the raw token plus clickable Frontend Login URL.
func IssueLoginToken(ctx context.Context, db *core.DB, uiOrigin, userID, email, createdBy string, ttl time.Duration) (rawToken, loginURL string, err error) {
	if ttl == 0 {
		ttl = 10 * time.Minute
	}
	rawToken, err = crypto.NewToken()
	if err != nil {
		return "", "", err
	}
	exp := time.Now().UTC().Add(ttl).Format(time.RFC3339)
	if err := db.CreateAuthToken(ctx, &core.AuthToken{
		TokenHash: crypto.HashToken(rawToken),
		Kind:      "login",
		UserID:    userID,
		Email:     email,
		Role:      "viewer",
		CreatedBy: createdBy,
		ExpiresAt: exp,
	}); err != nil {
		return "", "", err
	}
	base := strings.TrimRight(strings.TrimSpace(uiOrigin), "/")
	if base != "" {
		loginURL = base + "/login?token=" + url.QueryEscape(rawToken)
	}
	return rawToken, loginURL, nil
}

// ConsumeLoginToken validates expiry and user state BEFORE atomically consuming the token
// inside a single BEGIN IMMEDIATE transaction.
func ConsumeLoginToken(ctx context.Context, db *core.DB, rawToken string) (LoginToken, error) {
	tok := strings.TrimSpace(rawToken)
	if len(tok) != 64 {
		return LoginToken{}, errors.New("invalid login token")
	}
	hash := crypto.HashToken(tok)
	var lt LoginToken
	err := db.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		var uid, cb sql.NullString
		var email, expStr, consumed string
		qErr := conn.QueryRowContext(ctx, `
			SELECT user_id, email, created_by, expires_at, consumed_at
			FROM auth_tokens WHERE token_hash = ? AND kind = 'login'`, hash).
			Scan(&uid, &email, &cb, &expStr, &consumed)
		if errors.Is(qErr, sql.ErrNoRows) || consumed != "" {
			return errors.New("invalid or already used login token")
		}
		if qErr != nil {
			return qErr
		}
		exp, pErr := time.Parse(time.RFC3339, expStr)
		if pErr != nil || time.Now().UTC().After(exp) {
			return errors.New("login token expired")
		}
		res, uErr := conn.ExecContext(ctx, `UPDATE auth_tokens SET consumed_at = ? WHERE token_hash = ? AND kind = 'login' AND consumed_at = ''`,
			core.NowUTC(), hash)
		if uErr != nil {
			return uErr
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return errors.New("login token already consumed")
		}
		lt = LoginToken{UserID: uid.String, Email: email, CreatedBy: cb.String, ExpiresAt: expStr}
		return nil
	})
	return lt, err
}
