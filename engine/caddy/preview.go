package caddy

import (
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"strings"
)

const previewAlphabet = "abcdefghijklmnopqrstuvwxyz0123456789"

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

func normalizeWildcardBase(base string) string {
	b := strings.TrimSpace(strings.ToLower(base))
	b = strings.TrimPrefix(b, "*.")
	return strings.TrimSuffix(b, ".")
}

// GeneratePreviewHost builds a unique random subdomain under the verified wildcard base domain:
// <sanitized_service_slug>-<6_random_alnum>.<wildcard_base>
func GeneratePreviewHost(serviceName, wildcardBase string) (string, error) {
	base := normalizeWildcardBase(wildcardBase)
	if base == "" {
		return "", ErrNoWildcardPreview
	}
	slug := Slugify(serviceName)
	randPart := make([]byte, 6)
	maxIdx := big.NewInt(int64(len(previewAlphabet)))
	for i := range randPart {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		randPart[i] = previewAlphabet[n.Int64()]
	}
	return fmt.Sprintf("%s-%s.%s", slug, string(randPart), base), nil
}

// GenerateRandomPrefixPreviewHost builds a unique random-prefix preview subdomain under the
// configured wildcard base domain: <6_random_alnum>-<sanitized_service_slug>.<wildcard_base>
func GenerateRandomPrefixPreviewHost(serviceName, wildcardBase string) (string, error) {
	base := normalizeWildcardBase(wildcardBase)
	if base == "" {
		return "", ErrNoWildcardPreview
	}
	slug := Slugify(serviceName)
	randPart := make([]byte, 6)
	maxIdx := big.NewInt(int64(len(previewAlphabet)))
	for i := range randPart {
		n, err := rand.Int(rand.Reader, maxIdx)
		if err != nil {
			return "", err
		}
		randPart[i] = previewAlphabet[n.Int64()]
	}
	return fmt.Sprintf("%s-%s.%s", string(randPart), slug, base), nil
}
