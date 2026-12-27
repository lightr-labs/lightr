package caddy

import (
	"regexp"
	"strings"
)

var nonSlugRe = regexp.MustCompile(`[^a-z0-9-]+`)

// Slugify produces a safe DNS label (lowercase alphanumeric and hyphens, max 63 chars).
func Slugify(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonSlugRe.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if len(s) > 48 {
		s = strings.TrimRight(s[:48], "-")
	}
	if s == "" {
		s = "app"
	}
	return s
}

// MagicDomain builds a hostname strictly from a configured wildcard preview base domain
// (e.g. "apps.example.com" -> "<slug>.apps.example.com"). Returns "" when no wildcard domain
// is configured so services never receive synthetic raw-IP fallback hostnames.
func MagicDomain(slug, wildcardBase, _ string) string {
	base := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(wildcardBase)), "."), "*.")
	if base == "" {
		return ""
	}
	return Slugify(slug) + "." + base
}
