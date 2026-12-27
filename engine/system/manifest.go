package system

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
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
