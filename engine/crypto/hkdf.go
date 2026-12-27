package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
)

const (
	PurposeDB            = "lightr/db/v1"
	PurposeBackup        = "lightr/backup/v1"
	PurposePreviewCookie = "lightr/preview-cookie/v1"
	PurposePreviewTicket = "lightr/preview-ticket/v1"
)

// DeriveSubkey derives a 32-byte domain-separated subkey using RFC 5869 HKDF-SHA256.
func DeriveSubkey(masterKey []byte, info string) ([]byte, error) {
	if len(masterKey) != KeySize {
		return nil, fmt.Errorf("invalid master key length: got %d, want %d", len(masterKey), KeySize)
	}
	if info == "" {
		return nil, errors.New("hkdf info label is required")
	}
	// Extract with zero salt (32 bytes of 0x00).
	prkMac := hmac.New(sha256.New, make([]byte, sha256.Size))
	prkMac.Write(masterKey)
	prk := prkMac.Sum(nil)

	// Expand single 32-byte block (T(1) = HMAC-SHA256(PRK, info || 0x01)).
	expMac := hmac.New(sha256.New, prk)
	expMac.Write([]byte(info))
	expMac.Write([]byte{0x01})
	return expMac.Sum(nil), nil
}

func newAEADFromKey(key []byte) (cipher.AEAD, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("init aes: %w", err)
	}
	return cipher.NewGCM(block)
}

// BackupKey returns the HKDF-derived 32-byte backup encryption subkey.
func (c *Cipher) BackupKey() ([]byte, error) {
	if c == nil || len(c.master) != KeySize {
		return nil, errors.New("cipher is not initialized")
	}
	return DeriveSubkey(c.master, PurposeBackup)
}

// BackupAEAD returns an AES-256-GCM AEAD keyed strictly by the backup HKDF subkey.
func (c *Cipher) BackupAEAD() (cipher.AEAD, error) {
	k, err := c.BackupKey()
	if err != nil {
		return nil, err
	}
	return newAEADFromKey(k)
}

// PreviewCookieKey returns the HKDF-derived 32-byte HMAC key for preview session cookies.
func (c *Cipher) PreviewCookieKey() ([]byte, error) {
	if c == nil || len(c.master) != KeySize {
		return nil, errors.New("cipher is not initialized")
	}
	return DeriveSubkey(c.master, PurposePreviewCookie)
}

// PreviewTicketKey returns the HKDF-derived 32-byte HMAC key for preview handoff tickets.
func (c *Cipher) PreviewTicketKey() ([]byte, error) {
	if c == nil || len(c.master) != KeySize {
		return nil, errors.New("cipher is not initialized")
	}
	return DeriveSubkey(c.master, PurposePreviewTicket)
}
