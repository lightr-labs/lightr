package auth

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"strings"
	"sync"
	"time"
)

const maxWebAuthnChallenges = 10000

// ErrSignCountReplay is returned when a WebAuthn assertion fails sign-count monotonicity.
var ErrSignCountReplay = errors.New("authenticator sign count did not advance (possible cloned key)")

type webAuthnChallenge struct {
	userID    string
	kind      string // create | get
	expiresAt time.Time
}

// Challenges holds bounded single-use 5-minute WebAuthn challenges in memory.
type Challenges struct {
	mu   sync.Mutex
	data map[string]webAuthnChallenge
}

func NewChallenges() *Challenges {
	return &Challenges{data: make(map[string]webAuthnChallenge)}
}

func (c *Challenges) Issue(userID, kind string) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	ch := base64.RawURLEncoding.EncodeToString(raw)
	now := time.Now()
	c.mu.Lock()
	for k, v := range c.data {
		if now.After(v.expiresAt) {
			delete(c.data, k)
		}
	}
	if len(c.data) >= maxWebAuthnChallenges {
		c.mu.Unlock()
		return "", errors.New("too many pending passkey challenges")
	}
	c.data[ch] = webAuthnChallenge{userID: userID, kind: kind, expiresAt: now.Add(5 * time.Minute)}
	c.mu.Unlock()
	return ch, nil
}

func (c *Challenges) Consume(ch, kind string) (userID string, ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	ent, exists := c.data[ch]
	if !exists {
		return "", false
	}
	delete(c.data, ch)
	if ent.kind != kind || time.Now().After(ent.expiresAt) {
		return "", false
	}
	return ent.userID, true
}

// DeriveRP derives strict RP ID and Origin strictly from the saved Frontend URL.
// Enforces HTTPS everywhere except loopback hosts (localhost, 127.0.0.1, ::1).
func DeriveRP(uiOrigin string) (rpID, origin string, err error) {
	origin = strings.TrimRight(strings.TrimSpace(uiOrigin), "/")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") {
		return "", "", errors.New("valid ui_origin is required for WebAuthn")
	}
	host := strings.ToLower(u.Hostname())
	isLocal := host == "localhost" || host == "127.0.0.1" || host == "::1"
	if u.Scheme != "https" && !(isLocal && u.Scheme == "http") {
		return "", "", errors.New("WebAuthn ui_origin must use https:// outside localhost")
	}
	return host, origin, nil
}

type clientData struct {
	Type        string `json:"type"`
	Challenge   string `json:"challenge"`
	Origin      string `json:"origin"`
	CrossOrigin bool   `json:"crossOrigin"`
}

func verifyClientAndAuthData(clientDataJSON, authData []byte, expectedType, expectedChallenge, expectedOrigin, expectedRPID string) (signCount uint32, flags byte, err error) {
	var cd clientData
	if err := json.Unmarshal(clientDataJSON, &cd); err != nil {
		return 0, 0, fmt.Errorf("invalid clientDataJSON: %w", err)
	}
	if cd.CrossOrigin {
		return 0, 0, errors.New("cross-origin WebAuthn assertion rejected")
	}
	if cd.Type != expectedType {
		return 0, 0, fmt.Errorf("unexpected clientData type %q", cd.Type)
	}
	if subtle.ConstantTimeCompare([]byte(cd.Challenge), []byte(expectedChallenge)) != 1 {
		return 0, 0, errors.New("webauthn challenge mismatch")
	}
	if strings.TrimRight(cd.Origin, "/") != strings.TrimRight(expectedOrigin, "/") {
		return 0, 0, fmt.Errorf("webauthn origin mismatch: got %q want %q", cd.Origin, expectedOrigin)
	}
	if len(authData) < 37 {
		return 0, 0, errors.New("authenticatorData too short")
	}
	rpHash := sha256.Sum256([]byte(expectedRPID))
	if subtle.ConstantTimeCompare(authData[:32], rpHash[:]) != 1 {
		return 0, 0, errors.New("webauthn rpIdHash mismatch")
	}
	flags = authData[32]
	// Require User Present (UP = 0x01) AND User Verified (UV = 0x04) for passwordless passkeys.
	if flags&0x01 == 0 {
		return 0, flags, errors.New("user presence (UP) flag not set")
	}
	if flags&0x04 == 0 {
		return 0, flags, errors.New("user verification (UV) flag not set")
	}
	return binary.BigEndian.Uint32(authData[33:37]), flags, nil
}

// ValidateAllowedPasskeySPKI enforces ES256 (P-256) or RS256 (>= 2048-bit).
func ValidateAllowedPasskeySPKI(pub any) (string, error) {
	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if k.Curve != elliptic.P256() {
			return "", errors.New("only ES256 (P-256) ECDSA passkeys are allowed")
		}
		return "ES256", nil
	case *rsa.PublicKey:
		if k.N == nil || k.N.BitLen() < 2048 {
			return "", errors.New("RSA passkey modulus must be at least 2048 bits")
		}
		return "RS256", nil
	default:
		return "", errors.New("unsupported passkey public key algorithm (allowed: ES256, RS256)")
	}
}

// VerifyPasskeyCreate validates a WebAuthn registration response binding RP ID, Origin,
// UV flag, Attested Credential Data (AT flag = 0x40), credentialID, and COSE public key.
func VerifyPasskeyCreate(clientDataB64, authDataB64, expectedCredID, publicKeyB64, expectedChallenge, uiOrigin string) (uint32, string, error) {
	rpID, origin, err := DeriveRP(uiOrigin)
	if err != nil {
		return 0, "", err
	}
	cd, err := base64.RawURLEncoding.DecodeString(clientDataB64)
	if err != nil || len(cd) > 65536 {
		return 0, "", errors.New("invalid clientDataJSON")
	}
	ad, err := base64.RawURLEncoding.DecodeString(authDataB64)
	if err != nil || len(ad) > 65536 {
		return 0, "", errors.New("invalid authData")
	}
	spki, err := base64.RawURLEncoding.DecodeString(publicKeyB64)
	if err != nil || len(spki) > 8192 {
		return 0, "", errors.New("invalid publicKey")
	}
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return 0, "", fmt.Errorf("invalid SPKI public key: %w", err)
	}
	alg, err := ValidateAllowedPasskeySPKI(pub)
	if err != nil {
		return 0, "", err
	}
	cnt, flags, err := verifyClientAndAuthData(cd, ad, "webauthn.create", expectedChallenge, origin, rpID)
	if err != nil {
		return 0, "", err
	}
	// Require Attested Credential Data (AT flag = 0x40) and verify credentialID + COSE key match.
	if flags&0x40 == 0 {
		return 0, "", errors.New("attested credential data (AT) flag not set")
	}
	if len(ad) < 55 {
		return 0, "", errors.New("attested credential data truncated")
	}
	credLen := int(binary.BigEndian.Uint16(ad[53:55]))
	if credLen <= 0 || len(ad) < 55+credLen {
		return 0, "", errors.New("invalid attested credential ID length")
	}
	attestedCredID := ad[55 : 55+credLen]
	wantCredB64 := base64.RawURLEncoding.EncodeToString(attestedCredID)
	if subtle.ConstantTimeCompare([]byte(wantCredB64), []byte(expectedCredID)) != 1 {
		return 0, "", errors.New("attested credential ID does not match submitted credential_id")
	}
	coseBytes := ad[55+credLen:]
	if len(coseBytes) > 0 {
		cosePub, err := parseCOSEKey(coseBytes)
		if err != nil {
			return 0, "", fmt.Errorf("invalid attested COSE public key: %w", err)
		}
		if !samePublicKey(pub, cosePub) {
			return 0, "", errors.New("submitted public_key does not match attested COSE key")
		}
	} else {
		return 0, "", errors.New("missing attested COSE public key in authData")
	}
	return cnt, alg, nil
}

func samePublicKey(a, b any) bool {
	switch ka := a.(type) {
	case *ecdsa.PublicKey:
		kb, ok := b.(*ecdsa.PublicKey)
		return ok && ka.Curve == kb.Curve && ka.X.Cmp(kb.X) == 0 && ka.Y.Cmp(kb.Y) == 0
	case *rsa.PublicKey:
		kb, ok := b.(*rsa.PublicKey)
		return ok && ka.E == kb.E && ka.N.Cmp(kb.N) == 0
	default:
		return false
	}
}

// VerifyPasskeyAssertion verifies RP ID, Origin, UV/UP flags, ES256/RS256 signature,
// and enforces strict sign-count monotonicity to prevent cloned-key replay attacks.
func VerifyPasskeyAssertion(clientDataB64, authDataB64, sigB64, publicKeyB64, expectedChallenge, uiOrigin string, storedCount uint32) (uint32, error) {
	rpID, origin, err := DeriveRP(uiOrigin)
	if err != nil {
		return 0, err
	}
	cd, err := base64.RawURLEncoding.DecodeString(clientDataB64)
	if err != nil || len(cd) > 65536 {
		return 0, errors.New("invalid clientDataJSON")
	}
	ad, err := base64.RawURLEncoding.DecodeString(authDataB64)
	if err != nil || len(ad) > 65536 {
		return 0, errors.New("invalid authData")
	}
	sig, err := base64.RawURLEncoding.DecodeString(sigB64)
	if err != nil || len(sig) > 4096 {
		return 0, errors.New("invalid signature")
	}
	spki, err := base64.RawURLEncoding.DecodeString(publicKeyB64)
	if err != nil || len(spki) > 8192 {
		return 0, errors.New("invalid publicKey")
	}
	pub, err := x509.ParsePKIXPublicKey(spki)
	if err != nil {
		return 0, fmt.Errorf("parse publicKey: %w", err)
	}
	if _, err := ValidateAllowedPasskeySPKI(pub); err != nil {
		return 0, err
	}
	newCount, _, err := verifyClientAndAuthData(cd, ad, "webauthn.get", expectedChallenge, origin, rpID)
	if err != nil {
		return 0, err
	}
	if (newCount > 0 || storedCount > 0) && newCount <= storedCount {
		return 0, ErrSignCountReplay
	}
	cdHash := sha256.Sum256(cd)
	signed := append(append([]byte{}, ad...), cdHash[:]...)
	digest := sha256.Sum256(signed)

	switch k := pub.(type) {
	case *ecdsa.PublicKey:
		if !ecdsa.VerifyASN1(k, digest[:], sig) {
			return 0, errors.New("invalid ECDSA assertion signature")
		}
	case *rsa.PublicKey:
		if err := rsa.VerifyPKCS1v15(k, crypto.SHA256, digest[:], sig); err != nil {
			return 0, errors.New("invalid RSA assertion signature")
		}
	default:
		return 0, errors.New("unsupported passkey public key algorithm")
	}
	return newCount, nil
}

// Minimal deterministic CBOR decoder supporting WebAuthn COSE EC2 (ES256) and RSA (RS256) keys.
func cborReadHead(b []byte, pos int) (major byte, val uint64, next int, err error) {
	if pos >= len(b) {
		return 0, 0, 0, errors.New("cbor unexpected EOF")
	}
	hdr := b[pos]
	major = hdr >> 5
	ai := hdr & 0x1f
	pos++
	switch {
	case ai < 24:
		return major, uint64(ai), pos, nil
	case ai == 24:
		if pos+1 > len(b) {
			return 0, 0, 0, errors.New("cbor truncated uint8")
		}
		return major, uint64(b[pos]), pos + 1, nil
	case ai == 25:
		if pos+2 > len(b) {
			return 0, 0, 0, errors.New("cbor truncated uint16")
		}
		return major, uint64(binary.BigEndian.Uint16(b[pos : pos+2])), pos + 2, nil
	case ai == 26:
		if pos+4 > len(b) {
			return 0, 0, 0, errors.New("cbor truncated uint32")
		}
		return major, uint64(binary.BigEndian.Uint32(b[pos : pos+4])), pos + 4, nil
	case ai == 27:
		if pos+8 > len(b) {
			return 0, 0, 0, errors.New("cbor truncated uint64")
		}
		return major, binary.BigEndian.Uint64(b[pos : pos+8]), pos + 8, nil
	default:
		return 0, 0, 0, errors.New("unsupported cbor additional info")
	}
}

func parseCOSEKey(b []byte) (any, error) {
	maj, count, pos, err := cborReadHead(b, 0)
	if err != nil || maj != 5 || count > 16 {
		return nil, errors.New("expected COSE map")
	}
	ints := map[int64]int64{}
	bytes := map[int64][]byte{}
	for range count {
		km, kv, np, err := cborReadHead(b, pos)
		if err != nil {
			return nil, err
		}
		pos = np
		var key int64
		if km == 0 {
			key = int64(kv)
		} else if km == 1 {
			key = -1 - int64(kv)
		} else {
			return nil, errors.New("expected integer COSE map key")
		}
		vm, vv, np2, err := cborReadHead(b, pos)
		if err != nil {
			return nil, err
		}
		pos = np2
		switch vm {
		case 0:
			ints[key] = int64(vv)
		case 1:
			ints[key] = -1 - int64(vv)
		case 2:
			if int(vv) < 0 || pos+int(vv) > len(b) {
				return nil, errors.New("truncated COSE byte string")
			}
			bytes[key] = b[pos : pos+int(vv)]
			pos += int(vv)
		default:
			return nil, errors.New("unsupported COSE value type")
		}
	}
	kty := ints[1]
	alg := ints[3]
	switch kty {
	case 2: // EC2
		if alg != -7 || ints[-1] != 1 {
			return nil, errors.New("only ES256 P-256 COSE keys supported")
		}
		x, y := bytes[-2], bytes[-3]
		if len(x) != 32 || len(y) != 32 {
			return nil, errors.New("invalid P-256 coordinate length")
		}
		return &ecdsa.PublicKey{Curve: elliptic.P256(), X: new(big.Int).SetBytes(x), Y: new(big.Int).SetBytes(y)}, nil
	case 3: // RSA
		if alg != -257 {
			return nil, errors.New("only RS256 COSE keys supported")
		}
		nb, eb := bytes[-1], bytes[-2]
		if len(nb) == 0 || len(eb) == 0 {
			return nil, errors.New("missing RSA COSE parameters")
		}
		n := new(big.Int).SetBytes(nb)
		e := int(new(big.Int).SetBytes(eb).Int64())
		if n.BitLen() < 2048 || e <= 1 {
			return nil, errors.New("RSA COSE key must be at least 2048 bits")
		}
		return &rsa.PublicKey{N: n, E: e}, nil
	default:
		return nil, fmt.Errorf("unsupported COSE kty %d", kty)
	}
}
