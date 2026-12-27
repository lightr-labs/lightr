package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"engine/crypto"
)

var b32 = base32.StdEncoding.WithPadding(base32.NoPadding)

// GenerateTOTPSecret creates a random 20-byte base32-encoded secret for RFC 6238 TOTP.
func GenerateTOTPSecret() (string, error) {
	raw := make([]byte, 20)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return b32.EncodeToString(raw), nil
}

// ProvisionURI formats an otpauth:// URI compatible with standard authenticator apps.
func ProvisionURI(issuer, account, secret string) string {
	label := url.PathEscape(issuer + ":" + account)
	q := url.Values{}
	q.Set("secret", secret)
	q.Set("issuer", issuer)
	q.Set("algorithm", "SHA1")
	q.Set("digits", "6")
	q.Set("period", "30")
	return "otpauth://totp/" + label + "?" + q.Encode()
}

// CodeAt computes the 6-digit RFC 6238 HMAC-SHA1 code for a given time.
func CodeAt(secret string, ts time.Time) (string, error) {
	key, err := b32.DecodeString(strings.ToUpper(strings.TrimSpace(secret)))
	if err != nil {
		return "", fmt.Errorf("invalid totp secret: %w", err)
	}
	if len(key) == 0 {
		return "", errors.New("empty totp secret")
	}
	counter := uint64(ts.Unix() / 30)
	var buf [8]byte
	binary.BigEndian.PutUint64(buf[:], counter)
	mac := hmac.New(sha1.New, key)
	mac.Write(buf[:])
	sum := mac.Sum(nil)
	off := sum[len(sum)-1] & 0x0f
	bin := (uint32(sum[off]&0x7f) << 24) |
		(uint32(sum[off+1]) << 16) |
		(uint32(sum[off+2]) << 8) |
		uint32(sum[off+3])
	return fmt.Sprintf("%06d", bin%1_000_000), nil
}

// VerifyTOTP checks a 6-digit TOTP code allowing ±1 time step (30s skew) without early return,
// returning the matched 30-second step index so callers can enforce monotonic replay locking.
func VerifyTOTP(secret, code string, now time.Time) (matchedStep int64, ok bool) {
	c := strings.TrimSpace(code)
	if len(c) != 6 {
		return 0, false
	}
	baseStep := now.Unix() / 30
	for _, skew := range []int64{-1, 0, 1} {
		step := baseStep + skew
		exp, err := CodeAt(secret, time.Unix(step*30, 0))
		if err != nil {
			return 0, false
		}
		if subtle.ConstantTimeCompare([]byte(exp), []byte(c)) == 1 {
			matchedStep = step
			ok = true
		}
	}
	return matchedStep, ok
}

// GenerateRecoveryCodes returns 8 single-use codes with 80 bits of CSPRNG entropy each
// alongside their normalized SHA-256 hashes for storage in user_recovery_codes.
func GenerateRecoveryCodes() (plain []string, hashes []string, err error) {
	plain = make([]string, 8)
	hashes = make([]string, 8)
	for i := range 8 {
		buf := make([]byte, 10) // 80 bits entropy
		if _, err := rand.Read(buf); err != nil {
			return nil, nil, err
		}
		code := strings.ToUpper(hex.EncodeToString(buf)) // 20 hex chars
		plain[i] = code[:4] + "-" + code[4:8] + "-" + code[8:12] + "-" + code[12:16] + "-" + code[16:]
		hashes[i] = HashRecoveryCode(plain[i])
	}
	return plain, hashes, nil
}

// HashRecoveryCode normalizes and hashes a recovery code for storage/lookup.
func HashRecoveryCode(code string) string {
	return crypto.HashToken(strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(code), "-", "")))
}
