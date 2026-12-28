package router

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

type cachedCert struct {
	cert     *tls.Certificate
	certPath string
	keyPath  string
	certMod  time.Time
	keyMod   time.Time
	expires  time.Time
}

// CertStore resolves TLS certificates for SNI hostnames from custom DB certs,
// Caddy's ACME storage directories, or a managed self-signed fallback while ACME issues.
type CertStore struct {
	db      *core.DB
	cipher  *crypto.Cipher
	dataDir string
	roots   []string

	mu    sync.Mutex
	cache map[string]cachedCert

	override func(hello *tls.ClientHelloInfo) (*tls.Certificate, error)
}

func NewCertStore(db *core.DB, cipher *crypto.Cipher, dataDir string) *CertStore {
	roots := []string{
		"/var/lib/caddy/.local/share/caddy/certificates",
		"/root/.local/share/caddy/certificates",
	}
	if strings.TrimSpace(dataDir) != "" {
		roots = append(roots,
			filepath.Join(dataDir, "caddy", "certificates"),
			filepath.Join(dataDir, "certs"),
		)
	}
	return &CertStore{
		db:      db,
		cipher:  cipher,
		dataDir: dataDir,
		roots:   roots,
		cache:   make(map[string]cachedCert),
	}
}

// SetOverride replaces certificate lookup (used in unit tests).
func (cs *CertStore) SetOverride(fn func(hello *tls.ClientHelloInfo) (*tls.Certificate, error)) {
	cs.mu.Lock()
	cs.override = fn
	cs.mu.Unlock()
}

func (cs *CertStore) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	cs.mu.Lock()
	ov := cs.override
	cs.mu.Unlock()
	if ov != nil {
		return ov(hello)
	}
	host := normalizeHost(hello.ServerName)
	if host == "" {
		host = "localhost"
	}

	now := time.Now()
	cs.mu.Lock()
	if entry, ok := cs.cache[host]; ok {
		fresh := now.Before(entry.expires)
		if entry.certPath != "" && entry.keyPath != "" {
			cInfo, cErr := os.Stat(entry.certPath)
			kInfo, kErr := os.Stat(entry.keyPath)
			if cErr != nil || kErr != nil || !cInfo.ModTime().Equal(entry.certMod) || !kInfo.ModTime().Equal(entry.keyMod) {
				fresh = false
			}
		}
		if fresh {
			c := entry.cert
			cs.mu.Unlock()
			return c, nil
		}
	}
	cs.mu.Unlock()

	var cert *tls.Certificate
	var certPath, keyPath string
	var certMod, keyMod time.Time
	if c := cs.loadCustomDomainCert(context.Background(), host); c != nil {
		cert = c
	} else if c, cp, kp, cm, km := cs.loadCaddyCert(host); c != nil {
		cert, certPath, keyPath, certMod, keyMod = c, cp, kp, cm, km
	} else if c, err := generateSelfSigned(host); err == nil {
		cert = c
	} else {
		return nil, err
	}

	cs.mu.Lock()
	cs.cache[host] = cachedCert{
		cert:     cert,
		certPath: certPath,
		keyPath:  keyPath,
		certMod:  certMod,
		keyMod:   keyMod,
		expires:  now.Add(60 * time.Second),
	}
	cs.mu.Unlock()
	return cert, nil
}

func (cs *CertStore) loadCustomDomainCert(ctx context.Context, host string) *tls.Certificate {
	if cs.db == nil || cs.cipher == nil {
		return nil
	}
	dom, err := cs.db.GetDomainByHostname(ctx, host)
	if err != nil || dom.TLSMode != "custom" || dom.CertEnc == "" || dom.KeyEnc == "" {
		return nil
	}
	certPEM, err := cs.cipher.Decrypt(dom.CertEnc, crypto.AAD("domains", "cert_enc", dom.ID))
	if err != nil {
		return nil
	}
	keyPEM, err := cs.cipher.Decrypt(dom.KeyEnc, crypto.AAD("domains", "key_enc", dom.ID))
	if err != nil {
		return nil
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil
	}
	return &pair
}

func (cs *CertStore) loadCaddyCert(host string) (*tls.Certificate, string, string, time.Time, time.Time) {
	parts := strings.SplitN(host, ".", 2)
	wildcard := ""
	if len(parts) == 2 && parts[1] != "" {
		wildcard = "*." + parts[1]
	}

	for _, root := range cs.roots {
		if info, err := os.Stat(root); err != nil || !info.IsDir() {
			continue
		}
		var found *tls.Certificate
		var foundCP, foundKP string
		var foundCM, foundKM time.Time
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || found != nil {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(p))
			if ext != ".crt" && ext != ".pem" {
				return nil
			}
			base := strings.TrimSuffix(p, filepath.Ext(p))
			keyPath := base + ".key"
			kInfo, statErr := os.Stat(keyPath)
			if statErr != nil {
				return nil
			}
			cInfo, cErr := os.Stat(p)
			if cErr != nil {
				return nil
			}
			pair, loadErr := tls.LoadX509KeyPair(p, keyPath)
			if loadErr != nil || len(pair.Certificate) == 0 {
				return nil
			}
			leaf, parseErr := x509.ParseCertificate(pair.Certificate[0])
			if parseErr != nil || time.Now().After(leaf.NotAfter) {
				return nil
			}
			if leaf.VerifyHostname(host) == nil {
				cp := pair
				found, foundCP, foundKP, foundCM, foundKM = &cp, p, keyPath, cInfo.ModTime(), kInfo.ModTime()
				return fs.SkipAll
			}
			if wildcard != "" {
				for _, dns := range leaf.DNSNames {
					if strings.EqualFold(dns, wildcard) {
						cp := pair
						found, foundCP, foundKP, foundCM, foundKM = &cp, p, keyPath, cInfo.ModTime(), kInfo.ModTime()
						return fs.SkipAll
					}
				}
			}
			return nil
		})
		if found != nil {
			return found, foundCP, foundKP, foundCM, foundKM
		}
	}
	return nil, "", "", time.Time{}, time.Time{}
}

func generateSelfSigned(host string) (*tls.Certificate, error) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	if err != nil {
		return nil, err
	}
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: host},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{host},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &pair, nil
}
