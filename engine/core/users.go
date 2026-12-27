package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

type User struct {
	ID              string `json:"id"`
	Email           string `json:"email"`
	Username        string `json:"username"`
	Name            string `json:"name"`
	AvatarURL       string `json:"avatar_url,omitempty"`
	PasswordHash    string `json:"-"`
	Role            string `json:"role"` // owner | admin | member
	TOTPEnc         string `json:"-"`
	TOTPEnabled     bool   `json:"totp_enabled"`
	TOTPLastStep    int64  `json:"-"`
	PasswordEnabled bool   `json:"password_enabled"`
	Disabled        bool   `json:"disabled"`
	CreatedAt       string `json:"created_at"`
	UpdatedAt       string `json:"updated_at"`
}

const userCols = `id, email, username, name, avatar_url, password_hash, role, totp_enc, totp_enabled, totp_last_step, password_enabled, disabled, created_at, updated_at`

func scanUser(sc interface{ Scan(...any) error }) (*User, error) {
	var u User
	var totpEn, pwEn, dis int
	if err := sc.Scan(
		&u.ID, &u.Email, &u.Username, &u.Name, &u.AvatarURL, &u.PasswordHash, &u.Role,
		&u.TOTPEnc, &totpEn, &u.TOTPLastStep, &pwEn, &dis, &u.CreatedAt, &u.UpdatedAt,
	); err != nil {
		return nil, err
	}
	u.TOTPEnabled = totpEn != 0
	u.PasswordEnabled = pwEn != 0
	u.Disabled = dis != 0
	return &u, nil
}

func (d *DB) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (d *DB) CreateUser(ctx context.Context, u *User) error {
	now := NowUTC()
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))
	if u.Username == "" && u.Email != "" {
		u.Username = strings.SplitN(u.Email, "@", 2)[0]
	}
	if u.CreatedAt == "" {
		u.CreatedAt = now
	}
	if u.UpdatedAt == "" {
		u.UpdatedAt = now
	}
	// Persist PasswordEnabled accurately (never hardcoded to 1).
	_, err := d.sql.ExecContext(ctx, `INSERT INTO users (`+userCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.Email, u.Username, u.Name, strings.TrimSpace(u.AvatarURL), u.PasswordHash, u.Role,
		u.TOTPEnc, boolToInt(u.TOTPEnabled), u.TOTPLastStep, boolToInt(u.PasswordEnabled), boolToInt(u.Disabled),
		u.CreatedAt, u.UpdatedAt,
	)
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

func (d *DB) GetUser(ctx context.Context, id string) (*User, error) {
	u, err := scanUser(d.sql.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (d *DB) GetUserByEmail(ctx context.Context, email string) (*User, error) {
	u, err := scanUser(d.sql.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE lower(email) = ?`, strings.ToLower(strings.TrimSpace(email))))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (d *DB) GetUserByLogin(ctx context.Context, login string) (*User, error) {
	k := strings.ToLower(strings.TrimSpace(login))
	u, err := scanUser(d.sql.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE lower(email) = ? OR (username != '' AND lower(username) = ?)`, k, k))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return u, err
}

func (d *DB) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+userCols+` FROM users ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (d *DB) UpdateUser(ctx context.Context, u *User) error {
	u.UpdatedAt = NowUTC()
	u.Email = strings.ToLower(strings.TrimSpace(u.Email))
	u.Username = strings.ToLower(strings.TrimSpace(u.Username))
	res, err := d.sql.ExecContext(ctx, `
		UPDATE users SET email = ?, username = ?, name = ?, avatar_url = ?, password_hash = ?, role = ?,
		       totp_enc = ?, totp_enabled = ?, totp_last_step = ?, password_enabled = ?, disabled = ?, updated_at = ?
		WHERE id = ?`,
		u.Email, u.Username, u.Name, strings.TrimSpace(u.AvatarURL), u.PasswordHash, u.Role,
		u.TOTPEnc, boolToInt(u.TOTPEnabled), u.TOTPLastStep, boolToInt(u.PasswordEnabled), boolToInt(u.Disabled),
		u.UpdatedAt, u.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update user")
}

// TryAdvanceTOTPStep atomically prevents TOTP code replay within the validity window.
func (d *DB) TryAdvanceTOTPStep(ctx context.Context, userID string, step int64) (bool, error) {
	res, err := d.sql.ExecContext(ctx, `UPDATE users SET totp_last_step = ?, updated_at = ? WHERE id = ? AND totp_last_step < ?`,
		step, NowUTC(), userID, step)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// ReplaceRecoveryCodes atomically replaces a user's recovery code hashes in user_recovery_codes.
func (d *DB) ReplaceRecoveryCodes(ctx context.Context, userID string, hashes []string) error {
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `DELETE FROM user_recovery_codes WHERE user_id = ?`, userID); err != nil {
			return err
		}
		now := NowUTC()
		for _, h := range hashes {
			if _, err := conn.ExecContext(ctx, `INSERT INTO user_recovery_codes (id, user_id, code_hash, used_at, created_at) VALUES (?, ?, ?, '', ?)`,
				migID(), userID, h, now); err != nil {
				return err
			}
		}
		return nil
	})
}

// ConsumeRecoveryCodeHash atomically marks a single-use recovery code hash as used.
func (d *DB) ConsumeRecoveryCodeHash(ctx context.Context, userID, codeHash string) (bool, error) {
	res, err := d.sql.ExecContext(ctx, `UPDATE user_recovery_codes SET used_at = ? WHERE user_id = ? AND code_hash = ? AND used_at = ''`,
		NowUTC(), userID, codeHash)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

// CountUnusedRecoveryCodes returns the number of remaining unused recovery codes for userID.
func (d *DB) CountUnusedRecoveryCodes(ctx context.Context, userID string) (int, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM user_recovery_codes WHERE user_id = ? AND used_at = ''`, userID).Scan(&n)
	return n, err
}

func (d *DB) DeleteUser(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete user")
}
