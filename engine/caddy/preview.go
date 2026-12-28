package caddy

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"strings"

	"engine/core"
	"engine/crypto"
)

const previewAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

var dnsLabelRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// ErrNoWildcardPreview indicates a preview deployment was attempted without a verified wildcard domain.
var ErrNoWildcardPreview = errors.New("a DNS-verified wildcard preview domain must be configured before creating previews")

// ValidateWildcardReady ensures wildcard preview routing is configured and DNS-verified.
func ValidateWildcardReady(base string, verified bool) error {
	clean := normalizeWildcardBase(base)
	if clean == "" || !verified {
		return ErrNoWildcardPreview
	}
	return nil
}

// NormalizeWildcardBase strips leading "*." and trailing "." from a wildcard base domain.
func NormalizeWildcardBase(base string) string {
	return normalizeWildcardBase(base)
}

func normalizeWildcardBase(base string) string {
	b := strings.TrimSpace(strings.ToLower(base))
	b = strings.TrimPrefix(b, "*.")
	return strings.TrimSuffix(b, ".")
}

// ValidSubdomainLabel validates a single RFC 1123 DNS subdomain label (lowercase alphanumeric + internal hyphens).
func ValidSubdomainLabel(label string) bool {
	l := strings.ToLower(strings.TrimSpace(label))
	return len(l) >= 1 && len(l) <= 63 && dnsLabelRe.MatchString(l)
}

// GenerateSixCharPrefix generates a cryptographically random 6-character lowercase alphanumeric label (^[a-z0-9]{6}$).
func GenerateSixCharPrefix() (string, error) {
	randPart := make([]byte, 6)
	maxIdx := big.NewInt(int64(len(previewAlphabet)))
	for i := range randPart {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		randPart[i] = previewAlphabet[n.Int64()]
	}
	return string(randPart), nil
}

// GenerateSixCharHost returns strictly <6randc>.<wildcard_base> with zero slug appended.
func GenerateSixCharHost(wildcardBase string) (string, error) {
	base := normalizeWildcardBase(wildcardBase)
	if base == "" {
		return "", ErrNoWildcardPreview
	}
	prefix, err := GenerateSixCharPrefix()
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%s.%s", prefix, base), nil
}

// GeneratePreviewHost builds a strictly 6-character random preview hostname: <6randc>.<wildcard_base>.
func GeneratePreviewHost(_, wildcardBase string) (string, error) {
	return GenerateSixCharHost(wildcardBase)
}

// GenerateRandomPrefixPreviewHost builds a strictly 6-character random preview hostname: <6randc>.<wildcard_base>.
func GenerateRandomPrefixPreviewHost(_, wildcardBase string) (string, error) {
	return GenerateSixCharHost(wildcardBase)
}

// EnsurePreviewDomain guarantees an app service has a dedicated strictly 6-char preview domain
// (<6randc>.<wildcard_base>) whenever a wildcard preview domain is configured.
// Never touches or returns production custom domains.
// Returns (domain, created, error).
func EnsurePreviewDomain(ctx context.Context, db *core.DB, sv *core.Service) (*core.Domain, bool, error) {
	if db == nil || sv == nil || sv.Kind != "app" {
		return nil, false, nil
	}
	base := ""
	verified := false
	if st, err := db.GetSetting(ctx, "preview_wildcard_domain"); err == nil {
		base = st.Value
	}
	if st, err := db.GetSetting(ctx, "preview_wildcard_verified"); err == nil {
		verified = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	cleanBase := normalizeWildcardBase(base)
	if cleanBase == "" {
		return nil, false, nil
	}
	if existing, err := db.ListDomains(ctx, sv.ID); err == nil {
		for i := range existing {
			d := existing[i]
			if d.Kind == "preview" && strings.HasSuffix(strings.ToLower(d.Hostname), "."+cleanBase) {
				if sv.Port > 0 && d.Port != sv.Port {
					d.Port = sv.Port
					_ = db.UpdateDomain(ctx, &d)
				}
				return &d, false, nil
			}
		}
	}
	return createPreviewDomain(ctx, db, sv, cleanBase, verified)
}

// RotatePreviewDomain generates a fresh unique <6randc>.<wildcard_base> preview domain
// for a newly completed build and retires all prior kind="preview" URLs for the service.
func RotatePreviewDomain(ctx context.Context, db *core.DB, sv *core.Service) (*core.Domain, error) {
	if db == nil || sv == nil || sv.Kind != "app" {
		return nil, nil
	}
	base := ""
	verified := false
	if st, err := db.GetSetting(ctx, "preview_wildcard_domain"); err == nil {
		base = st.Value
	}
	if st, err := db.GetSetting(ctx, "preview_wildcard_verified"); err == nil {
		verified = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	cleanBase := normalizeWildcardBase(base)
	if cleanBase == "" {
		return nil, nil
	}
	// Mint and persist the new hostname first, then retire previous preview rows cleanly.
	dom, _, err := createPreviewDomain(ctx, db, sv, cleanBase, verified)
	if err != nil || dom == nil {
		return dom, err
	}
	if existing, lErr := db.ListDomains(ctx, sv.ID); lErr == nil {
		for _, d := range existing {
			if d.Kind == "preview" && d.ID != dom.ID {
				_ = db.DeleteDomain(ctx, d.ID)
			}
		}
	}
	return dom, nil
}

func createPreviewDomain(ctx context.Context, db *core.DB, sv *core.Service, cleanBase string, verified bool) (*core.Domain, bool, error) {
	dnsStatus := "pending"
	if verified {
		dnsStatus = "verified"
	}
	var lastErr error
	for range 5 {
		host, err := GenerateSixCharHost(cleanBase)
		if err != nil {
			return nil, false, err
		}
		did, _ := crypto.NewID()
		dom := &core.Domain{
			ID:        did,
			ServiceID: sv.ID,
			Hostname:  host,
			Kind:      "preview",
			Port:      sv.Port,
			HTTPS:     true,
			DNSStatus: dnsStatus,
		}
		if err := db.CreateDomain(ctx, dom); err != nil {
			lastErr = err
			continue
		}
		return dom, true, nil
	}
	return nil, false, lastErr
}

// ReconcileAutoPreviewDomains assigns strictly 6-char preview URLs to all existing app services
// that do not yet have one under the configured wildcard preview domain.
func ReconcileAutoPreviewDomains(ctx context.Context, db *core.DB) (int, error) {
	if db == nil {
		return 0, nil
	}
	svcs, err := db.ListServices(ctx, "", "app")
	if err != nil {
		return 0, err
	}
	assigned := 0
	for i := range svcs {
		if _, created, err := EnsurePreviewDomain(ctx, db, &svcs[i]); err == nil && created {
			assigned++
		}
	}
	return assigned, nil
}
