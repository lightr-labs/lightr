package caddy

import (
	"net"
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

// MagicDomain builds a hostname using the configured wildcard base domain when set
// (e.g. "apps.example.com" -> "<slug>.apps.example.com"), otherwise falling back to
// "<slug>.<server_ip>.sslip.io".
func MagicDomain(slug, wildcardBase, serverIP string) string {
	label := Slugify(slug)
	base := strings.TrimPrefix(strings.TrimSuffix(strings.ToLower(strings.TrimSpace(wildcardBase)), "."), "*.")
	if base != "" {
		return label + "." + base
	}
	ip := net.ParseIP(strings.TrimSpace(serverIP))
	if ip == nil {
		return label + ".127-0-0-1.sslip.io"
	}
	if ip4 := ip.To4(); ip4 != nil {
		return label + "." + ip4.String() + ".sslip.io"
	}
	return label + "." + strings.ReplaceAll(ip.String(), ":", "-") + ".sslip.io"
}
