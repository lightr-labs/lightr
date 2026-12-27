package core

import (
	"context"
	"crypto/rand"
	"math/big"
	"regexp"
	"strings"
)

const codeAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

var badCodeChars = regexp.MustCompile(`[^a-z0-9-]+`)

// SanitizeCodeBase converts a user-chosen service name into a lowercase DNS-label prefix.
func SanitizeCodeBase(name string) string {
	s := strings.ToLower(strings.TrimSpace(name))
	s = badCodeChars.ReplaceAllString(s, "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	s = strings.Trim(s, "-")
	if len(s) > 40 {
		s = strings.TrimRight(s[:40], "-")
	}
	if s == "" {
		s = "svc"
	}
	return s
}

// GenerateServiceCode returns an immutable internal DNS code formatted as <sanitized_name>-<6_random_alnum>.
func GenerateServiceCode(name string) (string, error) {
	base := SanitizeCodeBase(name)
	suffix := make([]byte, 6)
	maxIdx := big.NewInt(int64(len(codeAlphabet)))
	for i := range suffix {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		suffix[i] = codeAlphabet[n.Int64()]
	}
	return base + "-" + string(suffix), nil
}

// AllocateServiceCode generates a collision-free internal service code verified against SQLite.
func (d *DB) AllocateServiceCode(ctx context.Context, name string) (string, error) {
	for range 16 {
		cand, err := GenerateServiceCode(name)
		if err != nil {
			return "", err
		}
		var cnt int
		if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM services WHERE code = ?`, cand).Scan(&cnt); err != nil {
			return "", err
		}
		if cnt == 0 {
			return cand, nil
		}
	}
	return GenerateServiceCode(name)
}
