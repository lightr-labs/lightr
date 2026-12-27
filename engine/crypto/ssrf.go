package crypto

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrSSRFBlocked is returned when an outbound URL resolves to a blocked internal/metadata address.
var ErrSSRFBlocked = errors.New("outbound address blocked by SSRF guard")

var blockedPrefixes []netip.Prefix

func init() {
	for _, cidr := range []string{
		"0.0.0.0/8",       // Unspecified / "this network"
		"10.0.0.0/8",      // RFC1918
		"100.64.0.0/10",   // CGNAT
		"127.0.0.0/8",     // Loopback
		"169.254.0.0/16",  // Link-local / Cloud metadata
		"172.16.0.0/12",   // RFC1918
		"192.0.0.0/24",    // IETF Protocol Assignments
		"192.0.2.0/24",    // TEST-NET-1
		"192.168.0.0/16",  // RFC1918
		"198.18.0.0/15",   // Benchmarking
		"198.51.100.0/24", // TEST-NET-2
		"203.0.113.0/24",  // TEST-NET-3
		"224.0.0.0/4",     // Multicast
		"240.0.0.0/4",     // Reserved Class-E / Broadcast
		"::/128",          // Unspecified
		"::/96",           // IPv4-compatible IPv6
		"::1/128",         // Loopback
		"64:ff9b::/96",    // NAT64 well-known
		"64:ff9b:1::/48",  // NAT64 local-use
		"2001::/32",       // Teredo
		"2002::/16",       // 6to4
		"fc00::/7",        // Unique local (incl. fd00:ec2::254)
		"fe80::/10",       // Link-local
		"ff00::/8",        // Multicast
	} {
		if p, err := netip.ParsePrefix(cidr); err == nil {
			blockedPrefixes = append(blockedPrefixes, p)
		}
	}
}

func parseAddrStrict(raw string) (netip.Addr, error) {
	a, err := netip.ParseAddr(strings.TrimSpace(raw))
	if err != nil {
		return netip.Addr{}, err
	}
	return a.WithZone("").Unmap(), nil
}

// IsBlockedIP returns true for loopback, link-local/cloud metadata, RFC1918 private,
// unspecified, multicast, reserved Class-E, benchmark, documentation, and IPv4-embedding
// transition IPv6 ranges (stripping IPv6 zone IDs).
func IsBlockedIP(ip net.IP) bool {
	if ip == nil {
		return true
	}
	addr, ok := netip.AddrFromSlice(ip)
	if !ok {
		return true
	}
	return IsBlockedAddr(addr.WithZone("").Unmap())
}

// IsBlockedAddr checks a netip.Addr against all blocked SSRF prefixes.
func IsBlockedAddr(addr netip.Addr) bool {
	if !addr.IsValid() {
		return true
	}
	a := addr.WithZone("").Unmap()
	for _, p := range blockedPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

// CheckURL validates an outbound URL scheme (blocking userinfo) and ensures none of its
// resolved IPs are blocked unless allowPrivate is explicitly opted in.
func CheckURL(ctx context.Context, rawURL string, allowPrivate bool) error {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("unsupported url scheme %q", u.Scheme)
	}
	if u.User != nil {
		return errors.New("url userinfo is not allowed")
	}
	host := u.Hostname()
	if host == "" {
		return errors.New("url host is required")
	}
	if allowPrivate {
		return nil
	}
	if addr, err := parseAddrStrict(host); err == nil {
		if IsBlockedAddr(addr) {
			return fmt.Errorf("%w: %s", ErrSSRFBlocked, addr.String())
		}
		return nil
	}
	ips, err := net.DefaultResolver.LookupIPAddr(ctx, host)
	if err != nil {
		return err
	}
	for _, a := range ips {
		if IsBlockedIP(a.IP) {
			return fmt.Errorf("%w: %s resolves to %s", ErrSSRFBlocked, host, a.IP.String())
		}
	}
	return nil
}

// SafeControl returns a net.Dialer Control hook that fails closed on unparseable or blocked IPs.
func SafeControl(allowPrivate bool) func(network, address string, c syscall.RawConn) error {
	if allowPrivate {
		return nil
	}
	return func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return fmt.Errorf("%w: invalid dial address", ErrSSRFBlocked)
		}
		addr, err := parseAddrStrict(host)
		if err != nil {
			return fmt.Errorf("%w: unparseable dial address %q", ErrSSRFBlocked, host)
		}
		if IsBlockedAddr(addr) {
			return fmt.Errorf("%w: %s", ErrSSRFBlocked, addr.String())
		}
		return nil
	}
}

// SafeCheckRedirect rejects scheme downgrades, redirects exceeding limit, and untrusted targets.
func SafeCheckRedirect(allowPrivate bool) func(req *http.Request, via []*http.Request) error {
	return func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if len(via) > 0 && strings.EqualFold(via[0].URL.Scheme, "https") && strings.EqualFold(req.URL.Scheme, "http") {
			return errors.New("https to http redirect downgrade blocked")
		}
		return CheckURL(req.Context(), req.URL.String(), allowPrivate)
	}
}

// SafeTransport returns an http.Transport that rejects connections to blocked IP ranges
// at dial time (defeating DNS rebinding attacks).
func SafeTransport(allowPrivate bool) *http.Transport {
	dialer := &net.Dialer{
		Timeout:   10 * time.Second,
		KeepAlive: 30 * time.Second,
		Control:   SafeControl(allowPrivate),
	}
	return &http.Transport{
		DialContext:         dialer.DialContext,
		TLSHandshakeTimeout: 10 * time.Second,
		MaxIdleConns:        32,
		IdleConnTimeout:     60 * time.Second,
	}
}
