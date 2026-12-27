package crypto

import (
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	KeySize        = 32
	EnvelopePrefix = "v1:"
)

// ErrDoubleEncrypt is returned when attempting to encrypt an already v1: wrapped value.
var ErrDoubleEncrypt = errors.New("refusing to double-encrypt already encrypted value")

// AAD formats the mandatory associated authenticated data as table:column:row_id.
// Returns an empty string if any component is empty or contains ':'.
func AAD(table, column, rowID string) string {
	if table == "" || column == "" || rowID == "" {
		return ""
	}
	if strings.ContainsRune(table, ':') || strings.ContainsRune(column, ':') || strings.ContainsRune(rowID, ':') {
		return ""
	}
	return table + ":" + column + ":" + rowID
}

// ValidateAAD strictly verifies table:column:row_id format without empty or ambiguous segments.
func ValidateAAD(aad string) error {
	parts := strings.Split(aad, ":")
	if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
		return errors.New("invalid aad: require non-empty table:column:row_id")
	}
	return nil
}

// Cipher provides AES-256-GCM authenticated encryption using HKDF-derived domain-separated subkeys.
type Cipher struct {
	master []byte
	aead   cipher.AEAD
}

func NewCipher(masterKey []byte) (*Cipher, error) {
	if len(masterKey) != KeySize {
		return nil, fmt.Errorf("invalid master key length: got %d, want %d", len(masterKey), KeySize)
	}
	mCopy := make([]byte, KeySize)
	copy(mCopy, masterKey)
	dbKey, err := DeriveSubkey(mCopy, PurposeDB)
	if err != nil {
		return nil, err
	}
	aead, err := newAEADFromKey(dbKey)
	if err != nil {
		return nil, err
	}
	return &Cipher{master: mCopy, aead: aead}, nil
}

func LoadCipher(path string) (*Cipher, error) {
	key, err := readKeyFileStrict(path)
	if err != nil {
		return nil, err
	}
	return NewCipher(key)
}

func readKeyFileStrict(path string) ([]byte, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, fmt.Errorf("open master key %q: %w", path, err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("stat master key %q: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("master key %q must be a regular file", path)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		return nil, fmt.Errorf("master key %q has insecure permissions %04o; require exactly 0600", path, perm)
	}
	key, err := io.ReadAll(io.LimitReader(f, KeySize+1))
	if err != nil {
		return nil, fmt.Errorf("read master key %q: %w", path, err)
	}
	if len(key) != KeySize {
		return nil, fmt.Errorf("invalid master key length: got %d, want %d", len(key), KeySize)
	}
	return key, nil
}

func GenerateKeyFile(path string) (*Cipher, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	var key [KeySize]byte
	if _, err := io.ReadFull(rand.Reader, key[:]); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0o600)
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(key[:]); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return nil, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(path)
		return nil, err
	}
	return NewCipher(key[:])
}

func (c *Cipher) Encrypt(plaintext, aad string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("cipher is not initialized")
	}
	if err := ValidateAAD(aad); err != nil {
		return "", err
	}
	if strings.HasPrefix(plaintext, EnvelopePrefix) {
		return "", ErrDoubleEncrypt
	}
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, []byte(plaintext), []byte(aad))
	return EnvelopePrefix + base64.StdEncoding.EncodeToString(sealed), nil
}

func (c *Cipher) Decrypt(encoded, aad string) (string, error) {
	if c == nil || c.aead == nil {
		return "", errors.New("cipher is not initialized")
	}
	if err := ValidateAAD(aad); err != nil {
		return "", err
	}
	if !strings.HasPrefix(encoded, EnvelopePrefix) {
		return "", errors.New("invalid ciphertext envelope version")
	}
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimPrefix(encoded, EnvelopePrefix))
	if err != nil {
		return "", fmt.Errorf("decode ciphertext: %w", err)
	}
	ns := c.aead.NonceSize()
	if len(raw) < ns+c.aead.Overhead() {
		return "", errors.New("ciphertext too short")
	}
	pt, err := c.aead.Open(nil, raw[:ns], raw[ns:], []byte(aad))
	if err != nil {
		return "", fmt.Errorf("decrypt ciphertext: %w", err)
	}
	return string(pt), nil
}
