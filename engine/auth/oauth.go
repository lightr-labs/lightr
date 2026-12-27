package auth

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"engine/core"
	lcrypto "engine/crypto"
)

const maxOAuthStates = 10000

// OAuthState holds single-use PKCE verifier + nonce + link-session binding for OAuth2/OIDC callbacks.
type OAuthState struct {
	Kind          string
	Verifier      string
	Nonce         string
	CallbackURL   string
	InviteToken   string
	LinkUserID    string
	LinkSessionID string
	Issuer        string
	JWKSURI       string
	ExpiresAt     time.Time
}

type OAuthManager struct {
	mu              sync.Mutex
	states          map[string]OAuthState
	transport       http.RoundTripper
	customTransport bool
}

func NewOAuthManager() *OAuthManager {
	return &OAuthManager{states: make(map[string]OAuthState), transport: lcrypto.SafeTransport(false)}
}

// SetTransport overrides outbound HTTP transport (used in tests against mock OAuth/OIDC servers).
func (m *OAuthManager) SetTransport(rt http.RoundTripper) {
	if rt != nil {
		m.transport = rt
		m.customTransport = true
	}
}

func (m *OAuthManager) client() *http.Client {
	return &http.Client{
		Transport: m.transport,
		Timeout:   10 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// PKCEChallenge generates a 32-byte random verifier and S256 challenge.
func PKCEChallenge() (verifier, challenge string, err error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	verifier = base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(verifier))
	challenge = base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

// CallbackURL derives the exact OAuth redirect URI from the saved Frontend URL.
func CallbackURL(uiOrigin, kind string) string {
	base := AuthorizedOrigin(uiOrigin)
	if base == "" {
		return ""
	}
	return base + "/auth/callback/" + strings.ToLower(strings.TrimSpace(kind))
}

// AuthorizedOrigin returns the normalized Frontend URL origin for OAuth/OIDC console setup.
func AuthorizedOrigin(uiOrigin string) string {
	return strings.TrimRight(strings.TrimSpace(uiOrigin), "/")
}

// DiscoveryInfo holds resolved OIDC discovery endpoints returned by live validation.
type DiscoveryInfo struct {
	Issuer           string `json:"issuer,omitempty"`
	AuthEndpoint     string `json:"authorization_endpoint,omitempty"`
	TokenEndpoint    string `json:"token_endpoint,omitempty"`
	UserinfoEndpoint string `json:"userinfo_endpoint,omitempty"`
	JWKSURI          string `json:"jwks_uri,omitempty"`
}

// ValidateProvider performs strict BYOK pre-enable validation: non-empty client_id and secret,
// valid saved Frontend URL for redirect/origin binding, and SSRF-safe URL & OIDC discovery checks.
func (m *OAuthManager) ValidateProvider(ctx context.Context, p *core.AuthProvider, hasSecret bool, uiOrigin string) (*DiscoveryInfo, error) {
	if p == nil {
		return nil, errors.New("provider is required")
	}
	kind := strings.ToLower(strings.TrimSpace(p.Kind))
	if kind != "google" && kind != "github" && kind != "oidc" {
		return nil, fmt.Errorf("unsupported provider kind %q", p.Kind)
	}
	if _, _, err := DeriveRP(uiOrigin); err != nil {
		return nil, fmt.Errorf("valid frontend ui_origin must be configured before enabling %s: %w", kind, err)
	}
	if strings.TrimSpace(p.ClientID) == "" {
		return nil, errors.New("client_id is required")
	}
	if !hasSecret {
		return nil, errors.New("client_secret is required")
	}
	checkEndpoint := func(label, raw string) error {
		if strings.TrimSpace(raw) == "" {
			return nil
		}
		if err := lcrypto.CheckURL(ctx, raw, m.customTransport); err != nil {
			return fmt.Errorf("invalid %s: %w", label, err)
		}
		return nil
	}
	for label, raw := range map[string]string{
		"issuer_url":   p.IssuerURL,
		"auth_url":     p.AuthURL,
		"token_url":    p.TokenURL,
		"userinfo_url": p.UserinfoURL,
		"emails_url":   p.EmailsURL,
	} {
		if err := checkEndpoint(label, raw); err != nil {
			return nil, err
		}
	}
	if kind == "oidc" {
		if strings.TrimSpace(p.IssuerURL) != "" {
			disc, err := m.discover(ctx, p.IssuerURL)
			if err != nil {
				return nil, fmt.Errorf("oidc discovery failed: %w", err)
			}
			if disc.AuthEndpoint == "" || disc.TokenEndpoint == "" || disc.UserinfoEndpoint == "" || disc.JWKSURI == "" {
				return nil, errors.New("oidc discovery document missing required endpoints (authorization_endpoint, token_endpoint, userinfo_endpoint, jwks_uri)")
			}
			if err := checkEndpoint("jwks_uri", disc.JWKSURI); err != nil {
				return nil, err
			}
			return &DiscoveryInfo{
				Issuer:           disc.Issuer,
				AuthEndpoint:     disc.AuthEndpoint,
				TokenEndpoint:    disc.TokenEndpoint,
				UserinfoEndpoint: disc.UserinfoEndpoint,
				JWKSURI:          disc.JWKSURI,
			}, nil
		}
		if strings.TrimSpace(p.AuthURL) == "" || strings.TrimSpace(p.TokenURL) == "" || strings.TrimSpace(p.UserinfoURL) == "" {
			return nil, errors.New("oidc requires issuer_url or explicit auth_url, token_url, and userinfo_url")
		}
	}
	return nil, nil
}

func (m *OAuthManager) Start(ctx context.Context, p *core.AuthProvider, uiOrigin, inviteTok, linkUserID, linkSessionID string) (authURL, state, cbURL string, err error) {
	authEP := p.AuthURL
	var discIssuer, discJWKS string
	if p.Kind == "google" {
		discIssuer = "https://accounts.google.com"
		discJWKS = "https://www.googleapis.com/oauth2/v3/certs"
	}
	if p.Kind == "oidc" && p.IssuerURL != "" {
		disc, dErr := m.discover(ctx, p.IssuerURL)
		if dErr != nil {
			return "", "", "", fmt.Errorf("oidc discovery failed: %w", dErr)
		}
		if authEP == "" {
			authEP = disc.AuthEndpoint
		}
		discIssuer = disc.Issuer
		if discIssuer == "" {
			discIssuer = p.IssuerURL
		}
		discJWKS = disc.JWKSURI
	}
	if authEP == "" {
		switch p.Kind {
		case "google":
			authEP = "https://accounts.google.com/o/oauth2/v2/auth"
		case "github":
			authEP = "https://github.com/login/oauth/authorize"
		}
	}
	if authEP == "" {
		return "", "", "", errors.New("authorization endpoint is not configured")
	}
	if err := lcrypto.CheckURL(ctx, authEP, m.customTransport); err != nil {
		return "", "", "", fmt.Errorf("invalid authorization endpoint: %w", err)
	}
	verifier, challenge, err := PKCEChallenge()
	if err != nil {
		return "", "", "", err
	}
	stBuf := make([]byte, 24)
	if _, err := rand.Read(stBuf); err != nil {
		return "", "", "", err
	}
	state = base64.RawURLEncoding.EncodeToString(stBuf)

	var nonce string
	if p.Kind != "github" {
		nBuf := make([]byte, 24)
		if _, err := rand.Read(nBuf); err != nil {
			return "", "", "", err
		}
		nonce = base64.RawURLEncoding.EncodeToString(nBuf)
	}
	cbURL = CallbackURL(uiOrigin, p.Kind)

	now := time.Now()
	m.mu.Lock()
	for k, v := range m.states {
		if now.After(v.ExpiresAt) {
			delete(m.states, k)
		}
	}
	if len(m.states) >= maxOAuthStates {
		m.mu.Unlock()
		return "", "", "", errors.New("too many pending oauth logins")
	}
	m.states[state] = OAuthState{
		Kind: p.Kind, Verifier: verifier, Nonce: nonce, CallbackURL: cbURL,
		InviteToken: inviteTok, LinkUserID: linkUserID, LinkSessionID: linkSessionID,
		Issuer: discIssuer, JWKSURI: discJWKS, ExpiresAt: now.Add(10 * time.Minute),
	}
	m.mu.Unlock()

	u, err := url.Parse(authEP)
	if err != nil {
		return "", "", "", err
	}
	q := u.Query()
	q.Set("client_id", p.ClientID)
	q.Set("redirect_uri", cbURL)
	q.Set("response_type", "code")
	q.Set("state", state)
	q.Set("code_challenge", challenge)
	q.Set("code_challenge_method", "S256")
	if nonce != "" {
		q.Set("nonce", nonce)
	}
	switch p.Kind {
	case "github":
		q.Set("scope", "read:user user:email")
	default:
		q.Set("scope", "openid email profile")
	}
	u.RawQuery = q.Encode()
	return u.String(), state, cbURL, nil
}

func (m *OAuthManager) ConsumeState(state, kind string) (OAuthState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st, ok := m.states[state]
	if !ok {
		return OAuthState{}, false
	}
	delete(m.states, state)
	if st.Kind != kind || time.Now().After(st.ExpiresAt) {
		return OAuthState{}, false
	}
	return st, true
}

// VerifiedIdentity holds the verified external identity returned after OAuth/OIDC exchange.
type VerifiedIdentity struct {
	Subject  string
	Email    string
	Name     string
	Verified bool
}

type oidcDiscovery struct {
	Issuer           string `json:"issuer"`
	AuthEndpoint     string `json:"authorization_endpoint"`
	TokenEndpoint    string `json:"token_endpoint"`
	UserinfoEndpoint string `json:"userinfo_endpoint"`
	JWKSURI          string `json:"jwks_uri"`
}

func (m *OAuthManager) discover(ctx context.Context, issuer string) (oidcDiscovery, error) {
	u := strings.TrimRight(issuer, "/") + "/.well-known/openid-configuration"
	if err := lcrypto.CheckURL(ctx, u, m.customTransport); err != nil {
		return oidcDiscovery{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return oidcDiscovery{}, err
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return oidcDiscovery{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return oidcDiscovery{}, fmt.Errorf("oidc discovery HTTP %d", resp.StatusCode)
	}
	var d oidcDiscovery
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&d); err != nil {
		return oidcDiscovery{}, err
	}
	return d, nil
}

type jwkKey struct {
	Kty string `json:"kty"`
	Kid string `json:"kid"`
	Use string `json:"use"`
	Alg string `json:"alg"`
	N   string `json:"n"`
	E   string `json:"e"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
}

func (m *OAuthManager) fetchJWKS(ctx context.Context, jwksURI string) ([]jwkKey, error) {
	if err := lcrypto.CheckURL(ctx, jwksURI, m.customTransport); err != nil {
		return nil, fmt.Errorf("invalid jwks_uri: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, jwksURI, nil)
	if err != nil {
		return nil, err
	}
	resp, err := m.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("jwks HTTP %d", resp.StatusCode)
	}
	var doc struct {
		Keys []jwkKey `json:"keys"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&doc); err != nil {
		return nil, err
	}
	if len(doc.Keys) == 0 {
		return nil, errors.New("jwks document contains no keys")
	}
	return doc.Keys, nil
}

func verifyJWTSignature(signingInput string, sig []byte, alg, kid string, keys []jwkKey) error {
	switch alg {
	case "RS256", "RS384", "RS512", "ES256", "ES384", "ES512", "EdDSA":
	default:
		return fmt.Errorf("unsupported or disallowed id_token alg %q", alg)
	}
	var lastErr error
	for _, k := range keys {
		if k.Use != "" && k.Use != "sig" {
			continue
		}
		if kid != "" && k.Kid != "" && k.Kid != kid {
			continue
		}
		if k.Alg != "" && k.Alg != alg {
			continue
		}
		if err := verifyWithJWK(signingInput, sig, alg, k); err == nil {
			return nil
		} else {
			lastErr = err
		}
	}
	if lastErr != nil {
		return fmt.Errorf("id_token signature verification failed: %w", lastErr)
	}
	return errors.New("no matching signing key found in jwks")
}

func verifyWithJWK(signingInput string, sig []byte, alg string, k jwkKey) error {
	hashFn := func(name string) (crypto.Hash, hash.Hash, error) {
		switch name {
		case "256":
			return crypto.SHA256, sha256.New(), nil
		case "384":
			return crypto.SHA384, sha512.New384(), nil
		case "512":
			return crypto.SHA512, sha512.New(), nil
		default:
			return 0, nil, errors.New("unsupported hash")
		}
	}
	switch {
	case strings.HasPrefix(alg, "RS"):
		if k.Kty != "RSA" {
			return errors.New("key type mismatch")
		}
		nb, err := base64.RawURLEncoding.DecodeString(k.N)
		if err != nil {
			return err
		}
		eb, err := base64.RawURLEncoding.DecodeString(k.E)
		if err != nil {
			return err
		}
		n := new(big.Int).SetBytes(nb)
		e := int(new(big.Int).SetBytes(eb).Int64())
		if n.BitLen() < 2048 || e <= 1 {
			return errors.New("weak or invalid RSA key")
		}
		ch, h, err := hashFn(alg[2:])
		if err != nil {
			return err
		}
		h.Write([]byte(signingInput))
		return rsa.VerifyPKCS1v15(&rsa.PublicKey{N: n, E: e}, ch, h.Sum(nil), sig)
	case strings.HasPrefix(alg, "ES"):
		if k.Kty != "EC" {
			return errors.New("key type mismatch")
		}
		var curve elliptic.Curve
		var coordSize int
		switch alg {
		case "ES256":
			if k.Crv != "P-256" {
				return errors.New("curve mismatch")
			}
			curve, coordSize = elliptic.P256(), 32
		case "ES384":
			if k.Crv != "P-384" {
				return errors.New("curve mismatch")
			}
			curve, coordSize = elliptic.P384(), 48
		case "ES512":
			if k.Crv != "P-521" {
				return errors.New("curve mismatch")
			}
			curve, coordSize = elliptic.P521(), 66
		}
		xb, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil {
			return err
		}
		yb, err := base64.RawURLEncoding.DecodeString(k.Y)
		if err != nil {
			return err
		}
		if len(sig) != 2*coordSize {
			return errors.New("invalid ECDSA signature length")
		}
		r := new(big.Int).SetBytes(sig[:coordSize])
		s := new(big.Int).SetBytes(sig[coordSize:])
		_, h, err := hashFn(alg[2:])
		if err != nil {
			return err
		}
		h.Write([]byte(signingInput))
		pub := &ecdsa.PublicKey{Curve: curve, X: new(big.Int).SetBytes(xb), Y: new(big.Int).SetBytes(yb)}
		if !ecdsa.Verify(pub, h.Sum(nil), r, s) {
			return errors.New("invalid ECDSA signature")
		}
		return nil
	case alg == "EdDSA":
		if k.Kty != "OKP" || k.Crv != "Ed25519" {
			return errors.New("key type/curve mismatch")
		}
		xb, err := base64.RawURLEncoding.DecodeString(k.X)
		if err != nil || len(xb) != ed25519.PublicKeySize {
			return errors.New("invalid Ed25519 key")
		}
		if !ed25519.Verify(ed25519.PublicKey(xb), []byte(signingInput), sig) {
			return errors.New("invalid Ed25519 signature")
		}
		return nil
	default:
		return errors.New("unsupported alg")
	}
}

func (m *OAuthManager) verifyIDToken(ctx context.Context, p *core.AuthProvider, st OAuthState, rawJWT string) (string, error) {
	parts := strings.Split(rawJWT, ".")
	if len(parts) != 3 {
		return "", errors.New("malformed id_token")
	}
	hdrBytes, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return "", errors.New("invalid id_token header encoding")
	}
	var hdr struct {
		Alg string `json:"alg"`
		Kid string `json:"kid"`
	}
	if err := json.Unmarshal(hdrBytes, &hdr); err != nil {
		return "", errors.New("invalid id_token header")
	}
	if hdr.Alg == "" || strings.EqualFold(hdr.Alg, "none") || strings.HasPrefix(hdr.Alg, "HS") {
		return "", fmt.Errorf("disallowed id_token alg %q", hdr.Alg)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	if err != nil {
		return "", errors.New("invalid id_token signature encoding")
	}
	jwksURI := st.JWKSURI
	if jwksURI == "" && p.Kind == "google" {
		jwksURI = "https://www.googleapis.com/oauth2/v3/certs"
	}
	if jwksURI == "" {
		return "", errors.New("missing jwks_uri for id_token verification")
	}
	keys, err := m.fetchJWKS(ctx, jwksURI)
	if err != nil {
		return "", err
	}
	if err := verifyJWTSignature(parts[0]+"."+parts[1], sig, hdr.Alg, hdr.Kid, keys); err != nil {
		return "", err
	}
	claimBytes, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return "", errors.New("invalid id_token payload encoding")
	}
	var claims struct {
		Iss   string `json:"iss"`
		Sub   string `json:"sub"`
		Aud   any    `json:"aud"`
		Exp   int64  `json:"exp"`
		Iat   int64  `json:"iat"`
		Nonce string `json:"nonce"`
	}
	if err := json.Unmarshal(claimBytes, &claims); err != nil {
		return "", errors.New("invalid id_token claims")
	}
	if claims.Sub == "" {
		return "", errors.New("id_token missing sub claim")
	}
	// Issuer check.
	gotIss := strings.TrimRight(strings.TrimSpace(claims.Iss), "/")
	wantIss := strings.TrimRight(strings.TrimSpace(st.Issuer), "/")
	if p.Kind == "google" {
		if gotIss != "https://accounts.google.com" && gotIss != "accounts.google.com" {
			return "", fmt.Errorf("id_token issuer mismatch: %q", claims.Iss)
		}
	} else if wantIss == "" || gotIss != wantIss {
		return "", fmt.Errorf("id_token issuer mismatch: %q", claims.Iss)
	}
	// Audience check.
	audOK := false
	switch a := claims.Aud.(type) {
	case string:
		audOK = subtle.ConstantTimeCompare([]byte(a), []byte(p.ClientID)) == 1
	case []any:
		for _, el := range a {
			if s, ok := el.(string); ok && subtle.ConstantTimeCompare([]byte(s), []byte(p.ClientID)) == 1 {
				audOK = true
				break
			}
		}
	}
	if !audOK {
		return "", errors.New("id_token audience mismatch")
	}
	// Time checks (60s clock skew leeway).
	now := time.Now().Unix()
	if claims.Exp <= 0 || now > claims.Exp+60 {
		return "", errors.New("id_token expired")
	}
	if claims.Iat <= 0 || claims.Iat > now+300 {
		return "", errors.New("id_token invalid iat claim")
	}
	// Nonce binding check.
	if st.Nonce == "" || subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(st.Nonce)) != 1 {
		return "", errors.New("id_token nonce mismatch")
	}
	return claims.Sub, nil
}

func (m *OAuthManager) Exchange(ctx context.Context, p *core.AuthProvider, clientSecret, code string, st OAuthState) (VerifiedIdentity, error) {
	tokenEP, userEP, emailsEP := p.TokenURL, p.UserinfoURL, p.EmailsURL
	switch p.Kind {
	case "google":
		if tokenEP == "" {
			tokenEP = "https://oauth2.googleapis.com/token"
		}
		if userEP == "" {
			userEP = "https://openidconnect.googleapis.com/v1/userinfo"
		}
	case "github":
		if tokenEP == "" {
			tokenEP = "https://github.com/login/oauth/access_token"
		}
		if userEP == "" {
			userEP = "https://api.github.com/user"
		}
		if emailsEP == "" {
			emailsEP = "https://api.github.com/user/emails"
		}
	case "oidc":
		if (tokenEP == "" || userEP == "" || st.JWKSURI == "") && p.IssuerURL != "" {
			disc, err := m.discover(ctx, p.IssuerURL)
			if err != nil {
				return VerifiedIdentity{}, err
			}
			if tokenEP == "" {
				tokenEP = disc.TokenEndpoint
			}
			if userEP == "" {
				userEP = disc.UserinfoEndpoint
			}
			if st.JWKSURI == "" {
				st.JWKSURI = disc.JWKSURI
			}
			if st.Issuer == "" {
				st.Issuer = disc.Issuer
			}
			if st.Issuer == "" {
				st.Issuer = p.IssuerURL
			}
		}
	}
	if tokenEP == "" || userEP == "" {
		return VerifiedIdentity{}, errors.New("oauth token or userinfo endpoint missing")
	}
	if err := lcrypto.CheckURL(ctx, tokenEP, m.customTransport); err != nil {
		return VerifiedIdentity{}, fmt.Errorf("invalid token endpoint: %w", err)
	}
	if err := lcrypto.CheckURL(ctx, userEP, m.customTransport); err != nil {
		return VerifiedIdentity{}, fmt.Errorf("invalid userinfo endpoint: %w", err)
	}
	if p.Kind == "github" {
		if err := lcrypto.CheckURL(ctx, emailsEP, m.customTransport); err != nil {
			return VerifiedIdentity{}, fmt.Errorf("invalid emails endpoint: %w", err)
		}
	}

	form := url.Values{}
	form.Set("grant_type", "authorization_code")
	form.Set("code", code)
	form.Set("redirect_uri", st.CallbackURL)
	form.Set("client_id", p.ClientID)
	form.Set("client_secret", clientSecret)
	form.Set("code_verifier", st.Verifier)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, tokenEP, strings.NewReader(form.Encode()))
	if err != nil {
		return VerifiedIdentity{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := m.client().Do(req)
	if err != nil {
		return VerifiedIdentity{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return VerifiedIdentity{}, fmt.Errorf("token exchange HTTP %d", resp.StatusCode)
	}
	var tok struct {
		AccessToken string `json:"access_token"`
		IDToken     string `json:"id_token"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&tok); err != nil || tok.AccessToken == "" {
		return VerifiedIdentity{}, errors.New("missing access_token in provider response")
	}

	var idTokenSub string
	if p.Kind == "oidc" {
		if tok.IDToken == "" {
			return VerifiedIdentity{}, errors.New("oidc provider did not return id_token")
		}
		sub, err := m.verifyIDToken(ctx, p, st, tok.IDToken)
		if err != nil {
			return VerifiedIdentity{}, err
		}
		idTokenSub = sub
	} else if p.Kind == "google" && tok.IDToken != "" {
		sub, err := m.verifyIDToken(ctx, p, st, tok.IDToken)
		if err != nil {
			return VerifiedIdentity{}, err
		}
		idTokenSub = sub
	}

	// Fetch profile.
	uReq, err := http.NewRequestWithContext(ctx, http.MethodGet, userEP, nil)
	if err != nil {
		return VerifiedIdentity{}, err
	}
	uReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
	uReq.Header.Set("Accept", "application/json")
	uResp, err := m.client().Do(uReq)
	if err != nil {
		return VerifiedIdentity{}, err
	}
	defer uResp.Body.Close()
	if uResp.StatusCode >= 300 {
		return VerifiedIdentity{}, fmt.Errorf("userinfo HTTP %d", uResp.StatusCode)
	}
	var profile map[string]any
	dec := json.NewDecoder(io.LimitReader(uResp.Body, 1<<20))
	dec.UseNumber()
	if err := dec.Decode(&profile); err != nil {
		return VerifiedIdentity{}, err
	}

	var id VerifiedIdentity
	if p.Kind == "github" {
		switch v := profile["id"].(type) {
		case json.Number:
			id.Subject = v.String()
		case string:
			id.Subject = v
		}
		if s, ok := profile["name"].(string); ok {
			id.Name = s
		}
		// Explicitly verify primary + verified email via GitHub emails API.
		eReq, err := http.NewRequestWithContext(ctx, http.MethodGet, emailsEP, nil)
		if err != nil {
			return VerifiedIdentity{}, err
		}
		eReq.Header.Set("Authorization", "Bearer "+tok.AccessToken)
		eReq.Header.Set("Accept", "application/json")
		eResp, err := m.client().Do(eReq)
		if err != nil {
			return VerifiedIdentity{}, err
		}
		defer eResp.Body.Close()
		if eResp.StatusCode >= 300 {
			return VerifiedIdentity{}, fmt.Errorf("github emails HTTP %d", eResp.StatusCode)
		}
		var emails []struct {
			Email    string `json:"email"`
			Primary  bool   `json:"primary"`
			Verified bool   `json:"verified"`
		}
		if err := json.NewDecoder(io.LimitReader(eResp.Body, 1<<20)).Decode(&emails); err != nil {
			return VerifiedIdentity{}, err
		}
		for _, em := range emails {
			if em.Primary && em.Verified {
				id.Email = strings.ToLower(strings.TrimSpace(em.Email))
				id.Verified = true
				break
			}
		}
	} else {
		if s, ok := profile["sub"].(string); ok {
			id.Subject = s
		}
		if s, ok := profile["email"].(string); ok {
			id.Email = strings.ToLower(strings.TrimSpace(s))
		}
		if s, ok := profile["name"].(string); ok {
			id.Name = s
		}
		if v, ok := profile["email_verified"].(bool); ok {
			id.Verified = v
		}
		if idTokenSub != "" && subtle.ConstantTimeCompare([]byte(id.Subject), []byte(idTokenSub)) != 1 {
			return VerifiedIdentity{}, errors.New("userinfo subject does not match id_token subject")
		}
	}

	if id.Subject == "" {
		return VerifiedIdentity{}, errors.New("provider did not return a subject identifier")
	}
	if !id.Verified || id.Email == "" {
		return VerifiedIdentity{}, errors.New("provider email is not verified")
	}
	return id, nil
}
