package enterprise

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

const (
	SettingLicenseEnc = "enterprise_license_enc"
	licenseAAD        = "settings:enterprise_license:key"
	keyPrefix         = "lic1_"

	FeatureSSO        = "sso"
	FeatureRBAC       = "rbac"
	FeatureCluster    = "cluster"
	FeatureCompliance = "compliance"
	FeatureBranding   = "branding"
	FeatureQuotas     = "quotas"

	EditionCommunity  = "community"
	EditionEnterprise = "enterprise"

	VerifyCommunity = "community"
	VerifyValid     = "valid"
	VerifyGrace     = "grace"
	VerifyExpired   = "expired"
	VerifyRevoked   = "revoked"

	DefaultGraceDays = 14
)

// AllFeatures enumerates every gated commercial capability.
var AllFeatures = []string{
	FeatureSSO,
	FeatureRBAC,
	FeatureCluster,
	FeatureCompliance,
	FeatureBranding,
	FeatureQuotas,
}

// DefaultPublicKeyHex holds the embedded Ed25519 public verification key (private key stays strictly external).
var DefaultPublicKeyHex = ""

// Payload defines the canonical signed claims inside an enterprise license key.
type Payload struct {
	ID        string   `json:"id"`
	Licensee  string   `json:"licensee"`
	Edition   string   `json:"edition"`
	Features  []string `json:"features"`
	MaxNodes  int      `json:"max_nodes"`
	MaxSeats  int      `json:"max_seats"`
	IssuedAt  string   `json:"issued_at"`
	ExpiresAt string   `json:"expires_at"`
	GraceDays int      `json:"grace_days"`
}

type envelope struct {
	Payload   Payload `json:"payload"`
	Signature string  `json:"signature"`
}

// Status is the strict API projection for active license state (never exposes raw keys or signatures).
type Status struct {
	Edition      string          `json:"edition"`
	Verification string          `json:"verification"`
	LicenseID    string          `json:"license_id,omitempty"`
	Licensee     string          `json:"licensee,omitempty"`
	Features     map[string]bool `json:"features"`
	ActiveNodes  int             `json:"active_nodes"`
	MaxNodes     int             `json:"max_nodes"`
	ActiveSeats  int             `json:"active_seats"`
	MaxSeats     int             `json:"max_seats"`
	IssuedAt     string          `json:"issued_at,omitempty"`
	ExpiresAt    string          `json:"expires_at,omitempty"`
	GraceUntil   string          `json:"grace_until,omitempty"`
	GraceActive  bool            `json:"grace_active"`
	ExpiringSoon bool            `json:"expiring_soon"`
	Warning      string          `json:"warning,omitempty"`
}

// EntitlementError is returned whenever a gated commercial capability is accessed without active entitlement.
type EntitlementError struct {
	Code         string `json:"error"`
	Feature      string `json:"feature"`
	Edition      string `json:"edition"`
	Verification string `json:"verification"`
	Reason       string `json:"reason"`
}

func (e *EntitlementError) Error() string { return e.Reason }

func canonicalBytes(p Payload) ([]byte, error) {
	return json.Marshal(p)
}

// Sign builds a canonical signed license envelope string.
func Sign(priv ed25519.PrivateKey, p Payload) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", errors.New("invalid signing key")
	}
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Licensee) == "" {
		return "", errors.New("license id and licensee are required")
	}
	if p.Edition == "" {
		p.Edition = EditionEnterprise
	}
	if p.GraceDays <= 0 {
		p.GraceDays = DefaultGraceDays
	}
	raw, err := canonicalBytes(p)
	if err != nil {
		return "", err
	}
	sig := ed25519.Sign(priv, raw)
	env := envelope{
		Payload:   p,
		Signature: hex.EncodeToString(sig),
	}
	b, err := json.Marshal(env)
	if err != nil {
		return "", err
	}
	return keyPrefix + base64.RawURLEncoding.EncodeToString(b), nil
}

// Verify validates signature authenticity, encoding, and required claims fail-closed.
func Verify(pub ed25519.PublicKey, rawKey string) (Payload, error) {
	if len(pub) != ed25519.PublicKeySize {
		return Payload{}, errors.New("license verification key not configured")
	}
	s := strings.TrimSpace(rawKey)
	if !strings.HasPrefix(s, keyPrefix) {
		return Payload{}, errors.New("invalid license key format")
	}
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(s, keyPrefix))
	if err != nil {
		return Payload{}, errors.New("invalid license key encoding")
	}
	var env envelope
	if err := json.Unmarshal(b, &env); err != nil {
		return Payload{}, errors.New("malformed license key payload")
	}
	p := env.Payload
	if strings.TrimSpace(p.ID) == "" || strings.TrimSpace(p.Licensee) == "" || strings.TrimSpace(p.Edition) == "" {
		return Payload{}, errors.New("incomplete license claims")
	}
	if _, err := time.Parse(time.RFC3339, p.IssuedAt); err != nil {
		return Payload{}, errors.New("invalid license issue timestamp")
	}
	if _, err := time.Parse(time.RFC3339, p.ExpiresAt); err != nil {
		return Payload{}, errors.New("invalid license expiration timestamp")
	}
	sig, err := hex.DecodeString(strings.TrimSpace(env.Signature))
	if err != nil || len(sig) != ed25519.SignatureSize {
		return Payload{}, errors.New("invalid license signature encoding")
	}
	raw, err := canonicalBytes(p)
	if err != nil {
		return Payload{}, err
	}
	if !ed25519.Verify(pub, raw, sig) {
		return Payload{}, errors.New("license signature verification failed")
	}
	if p.GraceDays <= 0 {
		p.GraceDays = DefaultGraceDays
	}
	return p, nil
}

func emptyFeatures() map[string]bool {
	m := make(map[string]bool, len(AllFeatures))
	for _, f := range AllFeatures {
		m[f] = false
	}
	return m
}

// Manager handles encrypted persistence, offline verification, grace windows, and optional fail-open revocation.
type Manager struct {
	mu      sync.Mutex
	db      *core.DB
	cipher  *crypto.Cipher
	pubKey  ed25519.PublicKey
	nowFn   func() time.Time
	revoked bool
	onEvent func(kind, msg string, meta map[string]any)
}

func NewManager(db *core.DB, cipher *crypto.Cipher) *Manager {
	var pub ed25519.PublicKey
	if raw := strings.TrimSpace(DefaultPublicKeyHex); len(raw) == ed25519.PublicKeySize*2 {
		if b, err := hex.DecodeString(raw); err == nil {
			pub = ed25519.PublicKey(b)
		}
	}
	return &Manager{
		db:     db,
		cipher: cipher,
		pubKey: pub,
		nowFn:  func() time.Time { return time.Now().UTC() },
	}
}

func (m *Manager) SetPublicKey(pub ed25519.PublicKey) {
	m.mu.Lock()
	m.pubKey = append(ed25519.PublicKey(nil), pub...)
	m.mu.Unlock()
}

func (m *Manager) SetClock(fn func() time.Time) {
	if fn == nil {
		return
	}
	m.mu.Lock()
	m.nowFn = fn
	m.mu.Unlock()
}

func (m *Manager) SetEventHook(fn func(kind, msg string, meta map[string]any)) {
	m.mu.Lock()
	m.onEvent = fn
	m.mu.Unlock()
}

func (m *Manager) emit(kind, msg string, meta map[string]any) {
	m.mu.Lock()
	fn := m.onEvent
	m.mu.Unlock()
	if fn != nil {
		fn(kind, msg, meta)
	}
}

func (m *Manager) readRawKey(ctx context.Context) (string, bool) {
	if m.db == nil || m.cipher == nil {
		return "", false
	}
	st, err := m.db.GetSetting(ctx, SettingLicenseEnc)
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return "", false
	}
	pt, err := m.cipher.Decrypt(st.Value, licenseAAD)
	if err != nil {
		return "", false
	}
	return pt, true
}

func (m *Manager) evaluate(ctx context.Context) (Status, Payload, bool) {
	st := Status{
		Edition:      EditionCommunity,
		Verification: VerifyCommunity,
		Features:     emptyFeatures(),
	}
	raw, ok := m.readRawKey(ctx)
	if !ok {
		return st, Payload{}, false
	}
	m.mu.Lock()
	pub := m.pubKey
	now := m.nowFn()
	revoked := m.revoked
	m.mu.Unlock()
	p, err := Verify(pub, raw)
	if err != nil {
		st.Warning = "stored license failed verification; operating in community mode"
		return st, Payload{}, false
	}
	exp, _ := time.Parse(time.RFC3339, p.ExpiresAt)
	graceDays := p.GraceDays
	if graceDays <= 0 {
		graceDays = DefaultGraceDays
	}
	graceUntil := exp.Add(time.Duration(graceDays) * 24 * time.Hour)

	st.LicenseID = p.ID
	st.Licensee = p.Licensee
	st.Edition = p.Edition
	st.MaxNodes = p.MaxNodes
	st.MaxSeats = p.MaxSeats
	st.IssuedAt = p.IssuedAt
	st.ExpiresAt = p.ExpiresAt
	st.GraceUntil = graceUntil.UTC().Format(time.RFC3339)

	grant := func() {
		for _, f := range p.Features {
			key := strings.ToLower(strings.TrimSpace(f))
			if key == "*" {
				for _, af := range AllFeatures {
					st.Features[af] = true
				}
			} else if _, known := st.Features[key]; known {
				st.Features[key] = true
			}
		}
	}

	if revoked {
		st.Verification = VerifyRevoked
		st.Warning = "license has been revoked; enterprise features are paused"
		return st, p, false
	}
	if now.After(graceUntil) {
		st.Verification = VerifyExpired
		st.Warning = "license grace period ended; enterprise features are paused while core workloads stay live"
		return st, p, false
	}
	if now.After(exp) {
		st.Verification = VerifyGrace
		st.GraceActive = true
		st.Warning = "license expired and is operating inside the grace period"
		grant()
		return st, p, true
	}
	st.Verification = VerifyValid
	if exp.Sub(now) <= 14*24*time.Hour {
		st.ExpiringSoon = true
		st.Warning = "license is nearing expiration"
	}
	grant()
	return st, p, true
}

// Status returns the sanitized runtime license posture including live node and seat usage.
func (m *Manager) Status(ctx context.Context, activeNodes, activeSeats int) Status {
	st, _, _ := m.evaluate(ctx)
	st.ActiveNodes = activeNodes
	st.ActiveSeats = activeSeats
	return st
}

// Features returns strictly the non-sensitive boolean entitlement flags for handshake and capabilities responses.
func (m *Manager) Features(ctx context.Context) (edition string, flags map[string]bool) {
	st, _, _ := m.evaluate(ctx)
	return st.Edition, st.Features
}

// HasFeature reports whether feature is currently entitled.
func (m *Manager) HasFeature(ctx context.Context, feature string) bool {
	st, _, _ := m.evaluate(ctx)
	return st.Features[strings.ToLower(strings.TrimSpace(feature))]
}

// CheckFeature enforces server-side entitlement returning a structured error when locked.
func (m *Manager) CheckFeature(ctx context.Context, feature string) *EntitlementError {
	st, _, _ := m.evaluate(ctx)
	f := strings.ToLower(strings.TrimSpace(feature))
	if st.Features[f] {
		return nil
	}
	return &EntitlementError{
		Code:         "enterprise_entitlement_required",
		Feature:      f,
		Edition:      st.Edition,
		Verification: st.Verification,
		Reason:       "active enterprise license entitlement required for " + f,
	}
}

// CheckNodeLimit enforces licensed worker node caps while always keeping the local single node free.
func (m *Manager) CheckNodeLimit(ctx context.Context, existingRemoteNodes int) *EntitlementError {
	if err := m.CheckFeature(ctx, FeatureCluster); err != nil {
		return err
	}
	st, p, _ := m.evaluate(ctx)
	if p.MaxNodes > 0 && existingRemoteNodes >= p.MaxNodes {
		return &EntitlementError{
			Code:         "enterprise_limit_exceeded",
			Feature:      FeatureCluster,
			Edition:      st.Edition,
			Verification: st.Verification,
			Reason:       "licensed worker node limit reached",
		}
	}
	return nil
}

// Activate validates and stores a signed license key encrypted at rest with strict AAD binding.
func (m *Manager) Activate(ctx context.Context, rawKey string) (Status, error) {
	if m.db == nil || m.cipher == nil {
		return Status{}, errors.New("license storage unavailable")
	}
	m.mu.Lock()
	pub := m.pubKey
	m.mu.Unlock()
	p, err := Verify(pub, rawKey)
	if err != nil {
		m.emit("license.rejected", "invalid or tampered license key rejected", map[string]any{"reason": err.Error()})
		return Status{}, err
	}
	enc, err := m.cipher.Encrypt(strings.TrimSpace(rawKey), licenseAAD)
	if err != nil {
		return Status{}, err
	}
	if _, err := m.db.SQL().ExecContext(ctx, `
		INSERT INTO settings (key, value, secret, updated_at) VALUES (?, ?, 1, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, secret = 1, updated_at = excluded.updated_at`,
		SettingLicenseEnc, enc, core.NowUTC()); err != nil {
		return Status{}, err
	}
	m.mu.Lock()
	m.revoked = false
	m.mu.Unlock()
	st := m.Status(ctx, 0, 0)
	m.emit("license.activated", "enterprise license activated", map[string]any{
		"license_id": p.ID,
		"edition":    p.Edition,
		"licensee":   p.Licensee,
	})
	return st, nil
}

// Remove deletes the stored license key and returns the instance cleanly to Community mode.
func (m *Manager) Remove(ctx context.Context) error {
	if m.db == nil {
		return nil
	}
	_, err := m.db.SQL().ExecContext(ctx, `DELETE FROM settings WHERE key = ?`, SettingLicenseEnc)
	if err != nil {
		return err
	}
	m.mu.Lock()
	m.revoked = false
	m.mu.Unlock()
	m.emit("license.removed", "enterprise license removed; reverted to community mode", nil)
	return nil
}

// CheckRevocation performs an optional non-blocking check that fails open when unreachable.
func (m *Manager) CheckRevocation(ctx context.Context, rawURL string, allowLoopback bool) {
	if strings.TrimSpace(rawURL) == "" {
		return
	}
	st, p, ok := m.evaluate(ctx)
	if !ok || p.ID == "" {
		_ = st
		return
	}
	if err := crypto.CheckURL(ctx, rawURL, allowLoopback); err != nil {
		return
	}
	cli := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     crypto.SafeTransport(allowLoopback),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return
	}
	resp, err := cli.Do(req)
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return // Fail open on transient network errors.
	}
	defer resp.Body.Close()
	var body struct {
		RevokedIDs []string `json:"revoked_ids"`
	}
	if json.NewDecoder(resp.Body).Decode(&body) != nil {
		return
	}
	isRevoked := false
	for _, id := range body.RevokedIDs {
		if strings.TrimSpace(id) == p.ID {
			isRevoked = true
			break
		}
	}
	m.mu.Lock()
	m.revoked = isRevoked
	m.mu.Unlock()
	if isRevoked {
		m.emit("license.revoked", "enterprise license revocation detected", map[string]any{"license_id": p.ID})
	}
}
