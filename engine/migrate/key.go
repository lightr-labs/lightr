package migrate

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net"
	"strings"
	"time"
)

const keyPrefix = "lm1_"

// Key encodes direct transport coordinates, ephemeral token, and pinned certificate fingerprint.
type Key struct {
	IP          string `json:"ip"`
	Port        int    `json:"port"`
	Token       string `json:"token"`
	Fingerprint string `json:"fingerprint"`
	ExpiresAt   string `json:"expires_at"`
}

func EncodeKey(k Key) (string, error) {
	b, err := json.Marshal(k)
	if err != nil {
		return "", err
	}
	return keyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

func DecodeKey(raw string) (Key, error) {
	s := strings.TrimSpace(raw)
	if !strings.HasPrefix(s, keyPrefix) {
		return Key{}, errors.New("invalid migration key prefix")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, keyPrefix))
	if err != nil {
		return Key{}, errors.New("invalid migration key encoding")
	}
	var k Key
	if err := json.Unmarshal(b, &k); err != nil {
		return Key{}, errors.New("invalid migration key payload")
	}
	if net.ParseIP(k.IP) == nil || k.Port <= 0 || k.Port > 65535 || len(k.Token) < 32 || len(k.Fingerprint) != 64 {
		return Key{}, errors.New("incomplete migration key fields")
	}
	return k, nil
}

// GenerateCert builds an ephemeral self-signed certificate bound directly to the supplied IP address.
func GenerateCert(ip net.IP, ttl time.Duration) (tls.Certificate, string, error) {
	if ttl <= 0 {
		ttl = 30 * time.Minute
	}
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return tls.Certificate{}, "", err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "migration-ephemeral"},
		NotBefore:    time.Now().Add(-time.Minute),
		NotAfter:     time.Now().Add(ttl),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	if ip != nil {
		tmpl.IPAddresses = []net.IP{ip}
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	sum := sha256.Sum256(der)
	fp := hex.EncodeToString(sum[:])
	cert := tls.Certificate{
		Certificate: [][]byte{der},
		PrivateKey:  priv,
	}
	return cert, fp, nil
}

// PinnedTLSConfig enforces exact leaf certificate fingerprint matching during direct IP TLS handshake.
func PinnedTLSConfig(expectedFingerprint string) (*tls.Config, error) {
	exp := strings.ToLower(strings.TrimSpace(expectedFingerprint))
	if len(exp) != 64 {
		return nil, errors.New("expected fingerprint must be 64-char hex")
	}
	return &tls.Config{
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: true, // Verification is strictly enforced by VerifyPeerCertificate below.
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("missing peer certificate")
			}
			sum := sha256.Sum256(rawCerts[0])
			got := hex.EncodeToString(sum[:])
			if subtle.ConstantTimeCompare([]byte(got), []byte(exp)) != 1 {
				return fmt.Errorf("certificate fingerprint mismatch")
			}
			return nil
		},
	}, nil
}
