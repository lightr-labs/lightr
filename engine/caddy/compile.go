package caddy

import (
	"encoding/json"
	"fmt"
	"net"
	"sort"
	"strings"

	"golang.org/x/crypto/bcrypt"

	"engine/core"
	"engine/crypto"
)

// CloudflareTrustedCIDRs lists official Cloudflare proxy CIDR ranges for Caddy trusted_proxies.
var CloudflareTrustedCIDRs = []string{
	"173.245.48.0/20", "103.21.244.0/22", "103.22.200.0/22", "103.31.4.0/22",
	"141.101.64.0/18", "108.162.192.0/18", "190.93.240.0/20", "188.114.96.0/20",
	"197.234.240.0/22", "198.41.128.0/17", "162.158.0.0/15", "104.16.0.0/13",
	"104.24.0.0/14", "172.64.0.0/13", "131.0.72.0/22",
	"2400:cb00::/32", "2606:4700::/32", "2803:f800::/32", "2405:b500::/32",
	"2405:8100::/32", "2a06:98c0::/29", "2c0f:f248::/32",
}

// LoopbackDial normalizes an API listen address (e.g. ":9090", "0.0.0.0:9090", "127.0.0.1:9090")
// to a concrete loopback dial address so Caddy always reaches internal handlers via 127.0.0.1.
func LoopbackDial(apiAddr string) string {
	addr := strings.TrimSpace(apiAddr)
	if addr == "" {
		return "127.0.0.1:9090"
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil || strings.TrimSpace(port) == "" {
		return "127.0.0.1:9090"
	}
	host = strings.TrimSpace(host)
	if host == "" || host == "0.0.0.0" || host == "::" || strings.EqualFold(host, "localhost") {
		return "127.0.0.1:" + strings.TrimSpace(port)
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return net.JoinHostPort(ip.String(), strings.TrimSpace(port))
	}
	return "127.0.0.1:" + strings.TrimSpace(port)
}

// LoopbackAskURL builds a strict loopback On-Demand TLS ask URL from an API listen address.
func LoopbackAskURL(apiAddr, path string) string {
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return "http://" + LoopbackDial(apiAddr) + path
}

// WildcardDNSPolicy configures a DNS-01 ACME certificate policy for a wildcard base domain.
type WildcardDNSPolicy struct {
	Base     string
	APIToken string
}

// CertPair holds materialized PEM certificate and private key file paths for Caddy load_files.
type CertPair struct {
	CertFile string
	KeyFile  string
}

type Options struct {
	AdminListen        string
	APIHostname        string
	APIAddr            string
	PanelAddr          string
	ACMEEmail          string
	AccessLog        string
	HasRateLimit     bool
	HasCloudflareDNS bool
	TrustedProxies   []string
	PreviewAskURL      string
	PreviewAuthURL     string
	PreviewWildcard          string
	PreviewDNSToken          string
	ExtraWildcardDNSPolicies []WildcardDNSPolicy
	EnableOnDemandTLS        bool
	ExtraOnDemandHosts       []string
	Domains          []core.Domain
	Upstreams        map[string]string
	Multi            map[string][]string // optional replica upstream dials per domain ID
	Proxies          map[string]*core.ProxySpec
	CustomCerts      map[string]CertPair
	DNSTokens        map[string]string
	Rules            map[string][]core.Rule
	Cipher           *crypto.Cipher
}

// Compile produces deterministic Caddy JSON with strict 404 catch-all for raw IPs and unknown hosts.
func Compile(opts Options) (map[string]any, error) {
	adminListen := strings.TrimSpace(opts.AdminListen)
	if adminListen == "" {
		adminListen = "127.0.0.1:2019"
	}
	if ah, _, err := net.SplitHostPort(adminListen); err == nil {
		low := strings.ToLower(strings.TrimSpace(ah))
		if low != "localhost" {
			ip := net.ParseIP(ah)
			if ip == nil || !ip.IsLoopback() {
				return nil, fmt.Errorf("caddy admin listen %q must bind to loopback only", adminListen)
			}
		}
	}
	apiHost := normalizeHost(opts.APIHostname)
	apiAddr := LoopbackDial(opts.APIAddr)

	domains := make([]core.Domain, len(opts.Domains))
	copy(domains, opts.Domains)
	sort.Slice(domains, func(i, j int) bool { return normalizeHost(domains[i].Hostname) < normalizeHost(domains[j].Hostname) })

	routes := make([]map[string]any, 0, len(domains)+2)
	var subjects []string
	var onDemandSubjects []string
	for _, h := range opts.ExtraOnDemandHosts {
		if nh := normalizeHost(h); nh != "" && nh != apiHost {
			onDemandSubjects = append(onDemandSubjects, nh)
		}
	}
	var loadFiles []map[string]string
	var dnsPolicies []map[string]any
	if apiHost != "" {
		subjects = append(subjects, apiHost)
		panelAddr := strings.TrimSpace(opts.PanelAddr)
		if panelAddr != "" {
			// Single-hostname appliance mode: /v1/*, /health, /healthz, and /__lightr/callback
			// route to the Go engine; all panel UI paths route to the supervised Next.js standalone server.
			routes = append(routes, map[string]any{
				"match":    []map[string]any{{"host": []string{apiHost}, "path": []string{"/v1/*", "/health", "/healthz", "/__lightr/callback", "/__lightr_preview_cb"}}},
				"handle":   []map[string]any{{"handler": "reverse_proxy", "upstreams": []map[string]any{{"dial": apiAddr}}}},
				"terminal": true,
			})
			routes = append(routes, map[string]any{
				"match":    []map[string]any{{"host": []string{apiHost}}},
				"handle":   []map[string]any{{"handler": "reverse_proxy", "upstreams": []map[string]any{{"dial": panelAddr}}}},
				"terminal": true,
			})
		} else {
			routes = append(routes, map[string]any{
				"match":    []map[string]any{{"host": []string{apiHost}, "path": []string{"/internal/*"}}},
				"handle":   []map[string]any{{"handler": "static_response", "status_code": 404, "body": "Not Found"}},
				"terminal": true,
			})
			routes = append(routes, map[string]any{
				"match":    []map[string]any{{"host": []string{apiHost}}},
				"handle":   []map[string]any{{"handler": "reverse_proxy", "upstreams": []map[string]any{{"dial": apiAddr}}}},
				"terminal": true,
			})
		}
	}

	for _, dom := range domains {
		host := normalizeHost(dom.Hostname)
		if dom.TLSMode == "dns01" && host == "" {
			raw := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(dom.Hostname)), ".")
			if strings.HasPrefix(raw, "*.") && normalizeHost(strings.TrimPrefix(raw, "*.")) != "" {
				host = raw
			}
		}
		if host == "" || host == apiHost {
			continue
		}
		switch dom.TLSMode {
		case "custom":
			if pair, ok := opts.CustomCerts[dom.ID]; ok {
				loadFiles = append(loadFiles, map[string]string{"certificate": pair.CertFile, "key": pair.KeyFile})
			}
		case "dns01":
			if !opts.HasCloudflareDNS {
				return nil, fmt.Errorf("domain %s uses tls_mode=dns01 but caddy lacks dns.providers.cloudflare module; install xcaddy build with cloudflare DNS plugin", host)
			}
			tok := opts.DNSTokens[dom.ID]
			if tok == "" {
				return nil, fmt.Errorf("domain %s uses tls_mode=dns01 but has no cloudflare api token", host)
			}
			issuer := map[string]any{
				"module": "acme",
				"challenges": map[string]any{"dns": map[string]any{
					"provider": map[string]any{"name": "cloudflare", "api_token": tok},
				}},
			}
			if em := strings.TrimSpace(opts.ACMEEmail); em != "" {
				issuer["email"] = em
			}
			dnsPolicies = append(dnsPolicies, map[string]any{
				"subjects": []string{host},
				"issuers":  []map[string]any{issuer},
			})
		default:
			if dom.Kind == "preview" {
				if opts.HasCloudflareDNS && opts.PreviewDNSToken != "" && opts.PreviewWildcard != "" {
					// Handled via shared wildcard DNS-01 policy below.
				} else {
					onDemandSubjects = append(onDemandSubjects, host)
				}
			} else {
				subjects = append(subjects, host)
			}
		}
		rules := make([]core.Rule, len(opts.Rules[dom.ID]))
		copy(rules, opts.Rules[dom.ID])
		sort.Slice(rules, func(i, j int) bool {
			if rules[i].Priority != rules[j].Priority {
				return rules[i].Priority < rules[j].Priority
			}
			return rules[i].CreatedAt < rules[j].CreatedAt
		})
		handlers := make([]map[string]any, 0, len(rules)+2)
		for _, r := range rules {
			if !r.Enabled || r.Kind == "htaccess" {
				continue
			}
			raw := r.ConfigPlain
			if r.Encrypted {
				if opts.Cipher == nil {
					return nil, fmt.Errorf("cipher required for rule %s", r.ID)
				}
				var err error
				raw, err = opts.Cipher.Decrypt(r.ConfigEnc, crypto.AAD("rules", "config_enc", r.ID))
				if err != nil {
					return nil, err
				}
			}
			hs, err := CompileRule(r.Kind, raw, opts.HasRateLimit)
			if err != nil {
				return nil, fmt.Errorf("compile rule %s (%s): %w", r.Name, r.Kind, err)
			}
			handlers = append(handlers, hs...)
		}
		if strings.TrimSpace(dom.CaddyJSON) != "" {
			var custom map[string]any
			if err := json.Unmarshal([]byte(dom.CaddyJSON), &custom); err != nil {
				return nil, fmt.Errorf("invalid caddy_json on %s: %w", dom.Hostname, err)
			}
			if err := ValidateCustomHandler(custom); err != nil {
				return nil, fmt.Errorf("unsafe caddy_json on %s: %w", dom.Hostname, err)
			}
			handlers = append(handlers, custom)
		}
		var dials []string
		if m := opts.Multi[dom.ID]; len(m) > 0 {
			dials = m
		} else if dial := opts.Upstreams[dom.ID]; dial != "" {
			dials = []string{dial}
		}
		if len(dials) == 0 {
			// Never fall back to 127.0.0.1:<port> for stopped/unassigned services.
			handlers = append(handlers, map[string]any{
				"handler":     "static_response",
				"status_code": 503,
				"body":        "service unavailable",
			})
			routes = append(routes, map[string]any{
				"match":    []map[string]any{{"host": []string{host}}},
				"handle":   handlers,
				"terminal": true,
			})
			continue
		}
		ups := make([]map[string]any, 0, len(dials))
		for _, d := range dials {
			ups = append(ups, map[string]any{"dial": d})
		}
		rp := map[string]any{"handler": "reverse_proxy", "upstreams": ups}
		if len(ups) > 1 {
			rp["load_balancing"] = map[string]any{"selection_policy": map[string]any{"policy": "round_robin"}}
			rp["health_checks"] = map[string]any{"passive": map[string]any{"fail_duration": "30s", "max_fails": 3, "unhealthy_status": []int{502, 503, 504}}}
		}
		if ps := opts.Proxies[dom.ID]; ps != nil {
			if ps.FlushInterval != 0 {
				rp["flush_interval"] = ps.FlushInterval
			}
			tr := map[string]any{"protocol": "http"}
			hasTr := false
			if ps.H2C {
				tr["versions"] = []string{"h2c", "1.1"}
				hasTr = true
			}
			if ps.DialTimeoutSec > 0 {
				tr["dial_timeout"] = fmt.Sprintf("%ds", ps.DialTimeoutSec)
				hasTr = true
			}
			if ps.ReadTimeoutSec > 0 {
				tr["read_timeout"] = fmt.Sprintf("%ds", ps.ReadTimeoutSec)
				hasTr = true
			}
			if ps.WriteTimeoutSec > 0 {
				tr["write_timeout"] = fmt.Sprintf("%ds", ps.WriteTimeoutSec)
				hasTr = true
			}
			if hasTr {
				rp["transport"] = tr
			}
		}
		handlers = append(handlers, rp)
		// Preview protection: strict no-index headers + /robots.txt disallow + callback routing
		// + Caddy forward_auth enforcing logged-in owning-org access on every preview route.
		if dom.Kind == "preview" {
			noIndexVal := "noindex, nofollow, noarchive, nosnippet"
			noIndexHeader := map[string]any{
				"handler":  "headers",
				"response": map[string]any{"set": map[string][]string{"X-Robots-Tag": {noIndexVal}}},
			}
			robotsRoute := map[string]any{
				"match": []map[string]any{{"host": []string{host}, "path": []string{"/robots.txt"}}},
				"handle": []map[string]any{{
					"handler":     "static_response",
					"status_code": 200,
					"headers": map[string][]string{
						"Content-Type": {"text/plain; charset=utf-8"},
						"X-Robots-Tag": {noIndexVal},
					},
					"body": "User-agent: *\nDisallow: /\n",
				}},
				"terminal": true,
			}
			cbRoute := map[string]any{
				"match": []map[string]any{{"host": []string{host}, "path": []string{"/__lightr_preview_cb", "/__lightr/callback"}}},
				"handle": []map[string]any{
					noIndexHeader,
					{"handler": "reverse_proxy", "upstreams": []map[string]any{{"dial": apiAddr}}},
				},
				"terminal": true,
			}
			routes = append(routes, robotsRoute, cbRoute)
			authHandler := map[string]any{
				"handler":   "reverse_proxy",
				"upstreams": []map[string]any{{"dial": apiAddr}},
				"rewrite":   map[string]any{"method": "GET", "uri": "/internal/caddy/preview-auth"},
				"headers": map[string]any{
					"request": map[string]any{"set": map[string][]string{
						"X-Forwarded-Method": {"{http.request.method}"},
						"X-Forwarded-Proto":  {"{http.request.scheme}"},
						"X-Forwarded-Host":   {"{http.request.host}"},
						"X-Forwarded-Uri":    {"{http.request.uri}"},
					}},
				},
				"handle_response": []map[string]any{{
					"match": map[string]any{"status_code": []int{2}},
					"routes": []map[string]any{{
						"handle": []map[string]any{{"handler": "vars", "copied": true}},
					}},
				}},
			}
			handlers = append([]map[string]any{noIndexHeader, authHandler}, handlers...)
		}
		routes = append(routes, map[string]any{
			"match":    []map[string]any{{"host": []string{host}, "not": []map[string]any{{"path": []string{"/.well-known/acme-challenge/*"}}}}},
			"handle":   handlers,
			"terminal": true,
		})
	}

	routes = append(routes, map[string]any{
		"handle":   []map[string]any{{"handler": "static_response", "status_code": 404, "body": "Not Found"}},
		"terminal": true,
	})

	ranges := append([]string{}, CloudflareTrustedCIDRs...)
	for _, rawCIDR := range opts.TrustedProxies {
		_, ipNet, err := net.ParseCIDR(strings.TrimSpace(rawCIDR))
		if err != nil {
			return nil, fmt.Errorf("invalid trusted_proxies CIDR %q: %w", rawCIDR, err)
		}
		ones, _ := ipNet.Mask.Size()
		if ones == 0 {
			return nil, fmt.Errorf("overly broad trusted_proxies CIDR rejected: %q", rawCIDR)
		}
		ranges = append(ranges, ipNet.String())
	}
	srv := map[string]any{
		"listen":          []string{":80", ":443"},
		"automatic_https": map[string]any{"disable": false, "disable_redirects": false},
		"trusted_proxies": map[string]any{"source": "static", "ranges": ranges},
		"routes":          routes,
	}
	if opts.AccessLog != "" {
		srv["logs"] = map[string]any{"default_logger_name": "lightr_access"}
	}
	cfg := map[string]any{
		"admin": map[string]any{"listen": adminListen},
		"apps":  map[string]any{"http": map[string]any{"servers": map[string]any{"lightr_edge": srv}}},
	}
	if opts.AccessLog == "stdout" {
		cfg["logging"] = map[string]any{"logs": map[string]any{"lightr_access": map[string]any{
			"include": []string{"http.log.access"},
			"writer":  map[string]any{"output": "stdout"},
			"encoder": map[string]any{"format": "json"},
		}}}
	} else if opts.AccessLog != "" {
		cfg["logging"] = map[string]any{"logs": map[string]any{"lightr_access": map[string]any{
			"include": []string{"http.log.access"},
			"writer":  map[string]any{"output": "file", "filename": opts.AccessLog, "roll": true, "roll_size_mb": 10, "roll_keep": 5},
			"encoder": map[string]any{"format": "json"},
		}}}
	}
	tlsApp := map[string]any{}
	if len(loadFiles) > 0 {
		tlsApp["certificates"] = map[string]any{"load_files": loadFiles}
	}
	var policies []map[string]any
	if len(subjects) > 0 {
		issuer := map[string]any{"module": "acme"}
		if strings.TrimSpace(opts.ACMEEmail) != "" {
			issuer["email"] = strings.TrimSpace(opts.ACMEEmail)
		}
		policies = append(policies, map[string]any{
			"subjects": subjects,
			"issuers":  []map[string]any{issuer},
		})
	}
	policies = append(policies, dnsPolicies...)
	seenWC := make(map[string]bool)
	if opts.HasCloudflareDNS && opts.PreviewDNSToken != "" && opts.PreviewWildcard != "" {
		base := normalizeWildcardBase(opts.PreviewWildcard)
		if base != "" {
			seenWC[base] = true
			wc := "*." + base
			issuer := map[string]any{
				"module": "acme",
				"challenges": map[string]any{"dns": map[string]any{
					"provider": map[string]any{"name": "cloudflare", "api_token": opts.PreviewDNSToken},
				}},
			}
			if em := strings.TrimSpace(opts.ACMEEmail); em != "" {
				issuer["email"] = em
			}
			policies = append(policies, map[string]any{
				"subjects": []string{wc},
				"issuers":  []map[string]any{issuer},
			})
		}
	}
	if opts.HasCloudflareDNS {
		for _, wp := range opts.ExtraWildcardDNSPolicies {
			base := normalizeWildcardBase(wp.Base)
			if base == "" || wp.APIToken == "" || seenWC[base] {
				continue
			}
			seenWC[base] = true
			issuer := map[string]any{
				"module": "acme",
				"challenges": map[string]any{"dns": map[string]any{
					"provider": map[string]any{"name": "cloudflare", "api_token": wp.APIToken},
				}},
			}
			if em := strings.TrimSpace(opts.ACMEEmail); em != "" {
				issuer["email"] = em
			}
			policies = append(policies, map[string]any{
				"subjects": []string{"*." + base},
				"issuers":  []map[string]any{issuer},
			})
		}
	}
	if len(onDemandSubjects) > 0 {
		askURL := opts.PreviewAskURL
		if askURL == "" {
			askURL = LoopbackAskURL(apiAddr, "/internal/caddy/ask")
		}
		issuer := map[string]any{"module": "acme"}
		if em := strings.TrimSpace(opts.ACMEEmail); em != "" {
			issuer["email"] = em
		}
		policies = append(policies, map[string]any{
			"subjects":  onDemandSubjects,
			"on_demand": true,
			"issuers":   []map[string]any{issuer},
		})
		tlsApp["automation"] = map[string]any{
			"on_demand": map[string]any{"ask": askURL},
			"policies":  policies,
		}
	} else if (opts.PreviewWildcard != "" && !(opts.HasCloudflareDNS && opts.PreviewDNSToken != "")) || opts.EnableOnDemandTLS {
		// Manual DNS wildcard preview/database mode: configure On-Demand TLS ask allowlist upfront
		// without adding an impossible HTTP-01 wildcard (*.base) subject.
		askURL := opts.PreviewAskURL
		if askURL == "" {
			askURL = LoopbackAskURL(apiAddr, "/internal/caddy/ask")
		}
		auto := map[string]any{
			"on_demand": map[string]any{"ask": askURL},
		}
		if len(policies) > 0 {
			auto["policies"] = policies
		}
		tlsApp["automation"] = auto
	} else if len(policies) > 0 {
		tlsApp["automation"] = map[string]any{"policies": policies}
	}
	if len(tlsApp) > 0 {
		cfg["apps"].(map[string]any)["tls"] = tlsApp
	}
	return cfg, nil
}

// CompileRule compiles any of the 15 supported rule kinds into Caddy HTTP handler(s).
func CompileRule(kind, raw string, hasRateLimit bool) ([]map[string]any, error) {
	if strings.TrimSpace(raw) == "" {
		raw = "{}"
	}
	switch kind {
	case "maintenance":
		var c struct {
			StatusCode int    `json:"status_code"`
			Message    string `json:"message"`
		}
		_ = json.Unmarshal([]byte(raw), &c)
		if c.StatusCode == 0 {
			c.StatusCode = 503
		}
		if c.Message == "" {
			c.Message = "Service temporarily unavailable"
		}
		return []map[string]any{{"handler": "static_response", "status_code": c.StatusCode, "body": c.Message}}, nil
	case "basic_auth":
		var c struct {
			Accounts []struct {
				Username string `json:"username"`
				Password string `json:"password"`
			} `json:"accounts"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		accs := make([]map[string]string, 0, len(c.Accounts))
		for _, a := range c.Accounts {
			pw := a.Password
			if !strings.HasPrefix(pw, "$2a$") && !strings.HasPrefix(pw, "$2b$") && !strings.HasPrefix(pw, "$2y$") {
				h, err := bcrypt.GenerateFromPassword([]byte(pw), bcrypt.DefaultCost)
				if err != nil {
					return nil, err
				}
				pw = string(h)
			}
			accs = append(accs, map[string]string{"username": a.Username, "password": pw})
		}
		return []map[string]any{{"handler": "authentication", "providers": map[string]any{"http_basic": map[string]any{"accounts": accs}}}}, nil
	case "ip_filter":
		var c struct {
			Mode   string   `json:"mode"`
			Ranges []string `json:"ranges"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		match := map[string]any{"remote_ip": map[string]any{"ranges": c.Ranges}}
		if c.Mode == "allow" {
			match = map[string]any{"not": []map[string]any{match}}
		}
		return []map[string]any{{"handler": "subroute", "routes": []map[string]any{{"match": []map[string]any{match}, "handle": []map[string]any{{"handler": "static_response", "status_code": 403, "body": "Forbidden"}}}}}}, nil
	case "path_block":
		var c struct {
			Paths []string `json:"paths"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		return []map[string]any{{"handler": "subroute", "routes": []map[string]any{{"match": []map[string]any{{"path": c.Paths}}, "handle": []map[string]any{{"handler": "static_response", "status_code": 403, "body": "Forbidden"}}}}}}, nil
	case "redirect":
		var c struct {
			Path       string `json:"path"`
			Pattern    string `json:"pattern"`
			Location   string `json:"location"`
			StatusCode int    `json:"status_code"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if strings.ContainsAny(c.Location, "\r\n\x00") || strings.TrimSpace(c.Location) == "" {
			return nil, fmt.Errorf("invalid redirect location %q", c.Location)
		}
		lowLoc := strings.ToLower(strings.TrimSpace(c.Location))
		if !strings.HasPrefix(lowLoc, "/") && !strings.HasPrefix(lowLoc, "https://") && !strings.HasPrefix(lowLoc, "http://") {
			return nil, fmt.Errorf("redirect location must be relative path or http(s) URL: %q", c.Location)
		}
		if strings.HasPrefix(lowLoc, "//") {
			return nil, fmt.Errorf("protocol-relative redirect location rejected: %q", c.Location)
		}
		if c.StatusCode == 0 {
			c.StatusCode = 301
		}
		route := map[string]any{"handle": []map[string]any{{"handler": "static_response", "status_code": c.StatusCode, "headers": map[string][]string{"Location": {c.Location}}}}}
		if c.Pattern != "" {
			route["match"] = []map[string]any{{"path_regexp": map[string]any{"pattern": c.Pattern}}}
		} else if c.Path != "" {
			route["match"] = []map[string]any{{"path": []string{c.Path}}}
		}
		return []map[string]any{{"handler": "subroute", "routes": []map[string]any{route}}}, nil
	case "rate_limit":
		var c struct {
			Events int    `json:"events"`
			Window string `json:"window"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if c.Events <= 0 {
			c.Events = 100
		}
		if c.Window == "" {
			c.Window = "1m"
		}
		if !hasRateLimit {
			return nil, fmt.Errorf("rate_limit rule requires caddy http.handlers.rate_limit module")
		}
		return []map[string]any{{"handler": "rate_limit", "rate_limits": map[string]any{"lightr": map[string]any{"key": "{remote_host}", "events": c.Events, "window": c.Window}}}}, nil
	case "cors":
		var c struct {
			AllowOrigin  string `json:"allow_origin"`
			AllowMethods string `json:"allow_methods"`
			AllowHeaders string `json:"allow_headers"`
		}
		_ = json.Unmarshal([]byte(raw), &c)
		if c.AllowOrigin == "" {
			c.AllowOrigin = "*"
		}
		if c.AllowMethods == "" {
			c.AllowMethods = "GET, POST, PUT, PATCH, DELETE, OPTIONS"
		}
		if c.AllowHeaders == "" {
			c.AllowHeaders = "Authorization, Content-Type"
		}
		hdrs := map[string][]string{"Access-Control-Allow-Origin": {c.AllowOrigin}, "Access-Control-Allow-Methods": {c.AllowMethods}, "Access-Control-Allow-Headers": {c.AllowHeaders}}
		return []map[string]any{
			{"handler": "subroute", "routes": []map[string]any{{"match": []map[string]any{{"method": []string{"OPTIONS"}}}, "handle": []map[string]any{{"handler": "static_response", "status_code": 204, "headers": hdrs}}}}},
			{"handler": "headers", "response": map[string]any{"set": hdrs}},
		}, nil
	case "security":
		var c map[string]string
		_ = json.Unmarshal([]byte(raw), &c)
		set := map[string][]string{"Strict-Transport-Security": {"max-age=31536000; includeSubDomains"}, "X-Content-Type-Options": {"nosniff"}, "X-Frame-Options": {"DENY"}, "Referrer-Policy": {"strict-origin-when-cross-origin"}}
		for k, v := range c {
			set[k] = []string{v}
		}
		return []map[string]any{{"handler": "headers", "response": map[string]any{"set": set}}}, nil
	case "header":
		var c struct {
			RequestSet     map[string]string `json:"request_set"`
			RequestDelete  []string          `json:"request_delete"`
			ResponseSet    map[string]string `json:"response_set"`
			ResponseDelete []string          `json:"response_delete"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		h := map[string]any{"handler": "headers"}
		if len(c.RequestSet) > 0 || len(c.RequestDelete) > 0 {
			op := map[string]any{}
			if len(c.RequestSet) > 0 {
				set := map[string][]string{}
				for k, v := range c.RequestSet {
					set[k] = []string{v}
				}
				op["set"] = set
			}
			if len(c.RequestDelete) > 0 {
				op["delete"] = c.RequestDelete
			}
			h["request"] = op
		}
		if len(c.ResponseSet) > 0 || len(c.ResponseDelete) > 0 {
			op := map[string]any{}
			if len(c.ResponseSet) > 0 {
				set := map[string][]string{}
				for k, v := range c.ResponseSet {
					set[k] = []string{v}
				}
				op["set"] = set
			}
			if len(c.ResponseDelete) > 0 {
				op["delete"] = c.ResponseDelete
			}
			h["response"] = op
		}
		return []map[string]any{h}, nil
	case "compress":
		return []map[string]any{{"handler": "encode", "encodings": map[string]any{"zstd": map[string]any{}, "gzip": map[string]any{}}}}, nil
	case "strip_prefix":
		var c struct {
			Prefix string `json:"prefix"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if c.Prefix == "" || !strings.HasPrefix(c.Prefix, "/") || strings.ContainsAny(c.Prefix, "\r\n\x00") {
			return nil, fmt.Errorf("invalid strip_prefix %q", c.Prefix)
		}
		return []map[string]any{{"handler": "rewrite", "strip_path_prefix": c.Prefix}}, nil
	case "add_prefix":
		var c struct {
			Prefix string `json:"prefix"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if c.Prefix == "" || !strings.HasPrefix(c.Prefix, "/") || strings.ContainsAny(c.Prefix, "\r\n\x00") {
			return nil, fmt.Errorf("invalid add_prefix %q", c.Prefix)
		}
		return []map[string]any{{"handler": "rewrite", "uri": strings.TrimRight(c.Prefix, "/") + "{http.request.uri}"}}, nil
	case "body_limit":
		var c struct {
			MaxSize int64 `json:"max_size"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if c.MaxSize <= 0 {
			c.MaxSize = 10 << 20
		}
		return []map[string]any{{"handler": "request_body", "max_size": c.MaxSize}}, nil
	case "forward_auth":
		var c struct {
			Upstream string `json:"upstream"`
			URI      string `json:"uri"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return nil, err
		}
		if err := ValidateForwardAuthUpstream(c.Upstream); err != nil {
			return nil, err
		}
		if c.URI == "" {
			c.URI = "/verify"
		}
		if !strings.HasPrefix(c.URI, "/") || strings.HasPrefix(c.URI, "//") || strings.ContainsAny(c.URI, "\r\n") {
			return nil, fmt.Errorf("invalid forward_auth uri %q: must start with '/'", c.URI)
		}
		return []map[string]any{{
			"handler":   "reverse_proxy",
			"upstreams": []map[string]any{{"dial": c.Upstream}},
			"rewrite":   map[string]any{"method": "GET", "uri": c.URI},
			"headers": map[string]any{
				"request": map[string]any{
					"set": map[string]any{
						"X-Forwarded-Method": []string{"{http.request.method}"},
						"X-Forwarded-Proto":  []string{"{http.request.scheme}"},
						"X-Forwarded-Host":   []string{"{http.request.host}"},
						"X-Forwarded-Uri":    []string{"{http.request.uri}"},
					},
				},
			},
			"handle_response": []map[string]any{{
				"match":  map[string]any{"status_code": []int{2}},
				"routes": []map[string]any{},
			}},
		}}, nil
	default:
		return nil, fmt.Errorf("unsupported rule kind %q", kind)
	}
}

// ValidateCustomHandler enforces a narrow safe allowlist for owner-supplied raw Caddy handlers.
func ValidateCustomHandler(h map[string]any) error {
	name, _ := h["handler"].(string)
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "headers", "encode", "request_body", "vars":
		return nil
	default:
		return fmt.Errorf("disallowed custom caddy handler %q", name)
	}
}

// ValidateForwardAuthUpstream blocks loopback, link-local/metadata, and RFC1918 targets.
func ValidateForwardAuthUpstream(dial string) error {
	d := strings.TrimSpace(dial)
	if d == "" || strings.ContainsAny(d, "/\\@\r\n ") {
		return fmt.Errorf("invalid forward_auth upstream %q", dial)
	}
	host := d
	if h, _, err := net.SplitHostPort(d); err == nil {
		host = h
	}
	low := strings.ToLower(strings.TrimSpace(host))
	if low == "localhost" || strings.HasSuffix(low, ".localhost") {
		return fmt.Errorf("forward_auth upstream blocked (loopback): %q", dial)
	}
	if ip := net.ParseIP(host); ip != nil && crypto.IsBlockedIP(ip) {
		return fmt.Errorf("forward_auth upstream blocked (private/loopback/metadata IP): %q", dial)
	}
	if ips, err := net.LookupIP(host); err == nil {
		for _, ip := range ips {
			if crypto.IsBlockedIP(ip) {
				return fmt.Errorf("forward_auth upstream resolves to blocked IP: %q", dial)
			}
		}
	}
	return nil
}

func normalizeHost(h string) string {
	s := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
	if s == "" || strings.ContainsAny(s, "* \t\r\n\x00/\\:@?") {
		return ""
	}
	if len(s) > 253 {
		return ""
	}
	return s
}
