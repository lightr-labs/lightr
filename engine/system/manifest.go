package system

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"engine/crypto"
)

const (
	SyncSynced          = "synced"
	SyncUpdateAvailable = "update_available"
	SyncSyncing         = "syncing"
	SyncMismatched      = "mismatched"

	ChannelLight = "light"
	ChannelTest  = "test"
	ChannelBeta  = "beta"
	ChannelRC    = "rc"
	ChannelDev   = "dev"
)

// PairedManifest cryptographically binds one backend release and its exact paired frontend release.
type PairedManifest struct {
	Channel           string        `json:"channel"`
	Version           string        `json:"version,omitempty"`
	BackendVersion    string        `json:"backend_version"`
	Commit            string        `json:"commit,omitempty"`
	ProtocolRevision  string        `json:"protocol_revision"`
	FrontendRelease   string        `json:"frontend_release"`
	ArtifactURL       string        `json:"artifact_url"`
	ArtifactSHA256    string        `json:"artifact_sha256"`
	ArtifactSignature string        `json:"artifact_signature"`
	PublishedAt       string        `json:"published_at,omitempty"`
	Notes             *ReleaseNotes `json:"notes,omitempty"`
	Signature         string        `json:"signature"`
}

type canonicalPayload struct {
	Channel           string        `json:"channel"`
	Version           string        `json:"version,omitempty"`
	BackendVersion    string        `json:"backend_version"`
	Commit            string        `json:"commit,omitempty"`
	ProtocolRevision  string        `json:"protocol_revision"`
	FrontendRelease   string        `json:"frontend_release"`
	ArtifactURL       string        `json:"artifact_url"`
	ArtifactSHA256    string        `json:"artifact_sha256"`
	ArtifactSignature string        `json:"artifact_signature"`
	PublishedAt       string        `json:"published_at"`
	Notes             *ReleaseNotes `json:"notes,omitempty"`
}

// CanonicalBytes returns the deterministic payload covered by the manifest signature.
func (m PairedManifest) CanonicalBytes() ([]byte, error) {
	return json.Marshal(canonicalPayload{
		Channel:           strings.ToLower(strings.TrimSpace(m.Channel)),
		Version:           strings.TrimSpace(m.Version),
		BackendVersion:    strings.TrimSpace(m.BackendVersion),
		Commit:            strings.TrimSpace(m.Commit),
		ProtocolRevision:  strings.TrimSpace(m.ProtocolRevision),
		FrontendRelease:   strings.TrimSpace(m.FrontendRelease),
		ArtifactURL:       strings.TrimSpace(m.ArtifactURL),
		ArtifactSHA256:    strings.ToLower(strings.TrimSpace(m.ArtifactSHA256)),
		ArtifactSignature: strings.TrimSpace(m.ArtifactSignature),
		PublishedAt:       strings.TrimSpace(m.PublishedAt),
		Notes:             m.Notes,
	})
}

// SignManifest computes and attaches a detached signature binding the paired release fields.
func SignManifest(priv ed25519.PrivateKey, m *PairedManifest) error {
	if len(priv) != ed25519.PrivateKeySize {
		return errors.New("invalid signing key")
	}
	payload, err := m.CanonicalBytes()
	if err != nil {
		return err
	}
	sig := ed25519.Sign(priv, payload)
	m.Signature = hex.EncodeToString(sig)
	return nil
}

func decodeManifestSig(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("manifest signature is required")
	}
	if len(s) == ed25519.SignatureSize*2 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.SignatureSize {
		return nil, errors.New("invalid manifest signature encoding")
	}
	return b, nil
}

// VerifyManifest validates production channel, strict stable SemVer, signature authenticity, required pair fields, and digest syntax.
func VerifyManifest(pub ed25519.PublicKey, m PairedManifest) error {
	if len(pub) != ed25519.PublicKeySize {
		return errors.New("release verification key not configured")
	}
	if strings.ToLower(strings.TrimSpace(m.Channel)) != ChannelLight {
		return errors.New("manifest channel must be light for production installs and upgrades")
	}
	if strings.TrimSpace(m.BackendVersion) == "" || strings.TrimSpace(m.FrontendRelease) == "" {
		return errors.New("both backend and frontend release identifiers are required")
	}
	if err := ValidateProductionVersion(m.BackendVersion); err != nil {
		return err
	}
	if strings.TrimSpace(m.Version) != "" {
		if err := ValidateProductionVersion(m.Version); err != nil {
			return err
		}
		if strings.TrimPrefix(strings.TrimSpace(m.Version), "v") != strings.TrimPrefix(strings.TrimSpace(m.BackendVersion), "v") {
			return errors.New("manifest version does not match backend_version")
		}
	}
	if strings.TrimSpace(m.ProtocolRevision) == "" {
		return errors.New("protocol revision is required")
	}
	if len(strings.TrimSpace(m.ArtifactSHA256)) != 64 {
		return errors.New("artifact digest must be 64-char hex")
	}
	if _, err := hex.DecodeString(strings.TrimSpace(m.ArtifactSHA256)); err != nil {
		return errors.New("artifact digest must be valid hex")
	}
	if _, err := decodeSig(m.ArtifactSignature); err != nil {
		return errors.New("invalid artifact signature")
	}
	sig, err := decodeManifestSig(m.Signature)
	if err != nil {
		return err
	}
	payload, err := m.CanonicalBytes()
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub, payload, sig) {
		return errors.New("manifest signature verification failed")
	}
	return nil
}

// EvaluateSyncStatus computes the lockstep synchronization state from active and target pair data.
func EvaluateSyncStatus(curBackend, curFrontend, pairedBackend, pairedFrontend string, syncing bool) string {
	if syncing {
		return SyncSyncing
	}
	if pairedBackend != "" {
		if cmp, ok := CompareVersions(pairedBackend, curBackend); ok && cmp > 0 {
			return SyncUpdateAvailable
		}
		if pairedFrontend != "" && curFrontend != "" && pairedFrontend != curFrontend {
			return SyncMismatched
		}
	}
	if curFrontend != "" && pairedFrontend != "" && curFrontend != pairedFrontend {
		return SyncMismatched
	}
	return SyncSynced
}

// ReleaseHighlights groups categorized release notes rendered in the panel Release Card.
type ReleaseHighlights struct {
	Added    []string `json:"added,omitempty"`
	Fixed    []string `json:"fixed,omitempty"`
	Security []string `json:"security,omitempty"`
	Notes    []string `json:"notes,omitempty"`
}

// ReleaseManifest describes the host-anywhere static manifest.json produced by scripts/release.sh.
type ReleaseManifest struct {
	Version           string            `json:"version"`
	Channel           string            `json:"channel"` // rc | stable
	ReleasedAt        string            `json:"released_at"`
	Commit            string            `json:"commit"`
	MinUpgradeVersion string            `json:"min_upgrade_version,omitempty"`
	TarballURL        string            `json:"tarball_url"`
	SHA256            string            `json:"sha256"`
	SizeBytes         int64             `json:"size_bytes"`
	Highlights        ReleaseHighlights `json:"highlights"`
}

// ParseReleaseManifest strictly parses and validates a release manifest.json payload.
func ParseReleaseManifest(raw []byte) (ReleaseManifest, error) {
	var m ReleaseManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return ReleaseManifest{}, fmt.Errorf("invalid release manifest json: %w", err)
	}
	m.Version = strings.TrimSpace(m.Version)
	m.Channel = strings.ToLower(strings.TrimSpace(m.Channel))
	m.TarballURL = strings.TrimSpace(m.TarballURL)
	m.SHA256 = strings.ToLower(strings.TrimSpace(m.SHA256))
	if m.Version == "" {
		return ReleaseManifest{}, errors.New("manifest missing version")
	}
	if m.Channel != "rc" && m.Channel != "stable" && m.Channel != "beta" && m.Channel != "test" {
		return ReleaseManifest{}, fmt.Errorf("manifest has invalid channel %q", m.Channel)
	}
	if len(m.SHA256) != 64 {
		return ReleaseManifest{}, errors.New("manifest sha256 must be 64 hex characters")
	}
	if _, err := hex.DecodeString(m.SHA256); err != nil {
		return ReleaseManifest{}, errors.New("manifest sha256 must be valid hex")
	}
	if m.SizeBytes < 0 {
		return ReleaseManifest{}, errors.New("manifest size_bytes must be non-negative")
	}
	return m, nil
}

// VerifyFileSHA256 checks a local release archive against an expected lowercase hex SHA-256 digest.
func VerifyFileSHA256(path, expectedHex string) error {
	want := strings.ToLower(strings.TrimSpace(expectedHex))
	if len(want) != 64 {
		return errors.New("invalid expected sha256 length")
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
		return fmt.Errorf("sha256 mismatch: expected %s, got %s", want, got)
	}
	return nil
}

// FetchReleaseManifest retrieves and validates manifest.json from a configured release base URL.
func FetchReleaseManifest(ctx context.Context, baseURL, channel string) (ReleaseManifest, error) {
	base := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if base == "" {
		return ReleaseManifest{}, errors.New("release base URL is not configured")
	}
	ch := strings.ToLower(strings.TrimSpace(channel))
	if ch == "" {
		ch = "rc"
	}
	target := base + "/" + ch + "/manifest.json"
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	if err := crypto.CheckURL(reqCtx, target, false); err != nil {
		return ReleaseManifest{}, err
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, target, nil)
	if err != nil {
		return ReleaseManifest{}, err
	}
	cli := &http.Client{
		Timeout:       10 * time.Second,
		Transport:     crypto.SafeTransport(false),
		CheckRedirect: crypto.SafeCheckRedirect(false),
	}
	resp, err := cli.Do(req)
	if err != nil {
		return ReleaseManifest{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return ReleaseManifest{}, fmt.Errorf("manifest request returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return ReleaseManifest{}, err
	}
	return ParseReleaseManifest(raw)
}
