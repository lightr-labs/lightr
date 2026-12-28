package caddy

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

func atomicWriteCertFile(path string, data []byte, perm os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".cert-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if err := f.Chmod(perm); err != nil {
		_ = f.Close()
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// ResolveServiceUpstreams returns concrete ip:port dials for a domain's backing service.
// When port is 0 ("auto"), it prefers replica port -> service port -> domain port -> 8080 (for
// auto-port app containers with a live bridge IP) so Caddy routes are never silently dropped.
func ResolveServiceUpstreams(s core.Service, d core.Domain) []string {
	resolvePort := func(repPort int) int {
		if repPort > 0 {
			return repPort
		}
		if s.Port > 0 {
			return s.Port
		}
		if d.Port > 0 {
			return d.Port
		}
		if s.Kind == "app" && s.AutoPort {
			return 8080
		}
		return 0
	}
	if reps := core.ParseReplicas(s.ReplicasJSON); len(reps) > 0 {
		var dials []string
		for _, rp := range reps {
			p := resolvePort(rp.Port)
			if rp.IP != "" && p > 0 {
				dials = append(dials, fmt.Sprintf("%s:%d", rp.IP, p))
			}
		}
		if len(dials) > 0 {
			return dials
		}
	}
	if s.ContainerIP != "" {
		if p := resolvePort(0); p > 0 {
			return []string{fmt.Sprintf("%s:%d", s.ContainerIP, p)}
		}
	}
	return nil
}

func (c *Client) Compile(ctx context.Context) (map[string]any, error) {
	domains, err := c.db.ListDomains(ctx, "")
	if err != nil {
		return nil, err
	}
	upstreams := make(map[string]string)
	multi := make(map[string][]string)
	proxies := make(map[string]*core.ProxySpec)
	var httpDomains []core.Domain
	var extraOnDemand []string
	if svcs, err := c.db.ListServices(ctx, "", ""); err == nil {
		svcMap := make(map[string]core.Service, len(svcs))
		for _, s := range svcs {
			svcMap[s.ID] = s
		}
		for _, d := range domains {
			s, ok := svcMap[d.ServiceID]
			if !ok {
				continue
			}
			if s.Kind == "database" {
				var dsp core.DBSpec
				if json.Unmarshal([]byte(s.SpecJSON), &dsp) != nil || !dsp.ExposeExternal {
					continue
				}
				// ClickHouse HTTP endpoint (8123) is served over Caddy :443; all other DB protocols
				// terminate TLS on the built-in L4 SNI router using Caddy-issued certificates.
				if strings.EqualFold(s.Engine, "clickhouse") && s.ContainerIP != "" {
					httpDomains = append(httpDomains, d)
					dial := fmt.Sprintf("%s:8123", s.ContainerIP)
					multi[d.ID] = []string{dial}
					upstreams[d.ID] = dial
				} else if d.TLSMode != "custom" && d.TLSMode != "dns01" {
					extraOnDemand = append(extraOnDemand, d.Hostname)
				}
				continue
			}
			httpDomains = append(httpDomains, d)
			if s.Kind == "app" {
				var sp core.AppSpec
				if json.Unmarshal([]byte(s.SpecJSON), &sp) == nil && sp.Proxy != nil {
					proxies[d.ID] = sp.Proxy
				}
			}
			if dials := ResolveServiceUpstreams(s, d); len(dials) > 0 {
				multi[d.ID] = dials
				upstreams[d.ID] = dials[0]
			}
		}
	} else {
		httpDomains = domains
	}
	allRules, err := c.db.ListRules(ctx, "")
	if err != nil {
		return nil, err
	}
	byDom := make(map[string][]core.Rule)
	for _, r := range allRules {
		if r.DomainID != "" {
			byDom[r.DomainID] = append(byDom[r.DomainID], r)
		}
	}

	customCerts := make(map[string]CertPair)
	dnsTokens := make(map[string]string)
	activeCustom := make(map[string]bool)
	for _, d := range domains {
		switch d.TLSMode {
		case "custom":
			if d.CertEnc == "" || d.KeyEnc == "" || c.cipher == nil {
				continue
			}
			certPEM, err := c.cipher.Decrypt(d.CertEnc, crypto.AAD("domains", "cert_enc", d.ID))
			if err != nil {
				return nil, fmt.Errorf("decrypt cert for %s: %w", d.Hostname, err)
			}
			keyPEM, err := c.cipher.Decrypt(d.KeyEnc, crypto.AAD("domains", "key_enc", d.ID))
			if err != nil {
				return nil, fmt.Errorf("decrypt key for %s: %w", d.Hostname, err)
			}
			if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
				return nil, fmt.Errorf("invalid cert/key pair for %s: %w", d.Hostname, err)
			}
			certDir := filepath.Join(c.cfg.DataDir, "certs", d.ID)
			if err := os.MkdirAll(certDir, 0o700); err != nil {
				return nil, err
			}
			certFile := filepath.Join(certDir, "cert.pem")
			keyFile := filepath.Join(certDir, "key.pem")
			if err := atomicWriteCertFile(certFile, []byte(certPEM), 0o600); err != nil {
				return nil, err
			}
			if err := atomicWriteCertFile(keyFile, []byte(keyPEM), 0o600); err != nil {
				return nil, err
			}
			customCerts[d.ID] = CertPair{CertFile: certFile, KeyFile: keyFile}
			activeCustom[d.ID] = true
		case "dns01":
			if d.DNSProviderID == "" {
				continue
			}
			prov, err := c.db.GetProvider(ctx, d.DNSProviderID)
			if err != nil || prov.Kind != "dns" || prov.Driver != "cloudflare" {
				return nil, fmt.Errorf("domain %s requires a valid cloudflare dns provider", d.Hostname)
			}
			raw := prov.ConfigPlain
			if prov.Encrypted && c.cipher != nil {
				raw, err = c.cipher.Decrypt(prov.ConfigEnc, crypto.AAD("providers", "config_enc", prov.ID))
				if err != nil {
					return nil, err
				}
			}
			var dc struct {
				APIToken string `json:"api_token"`
			}
			_ = json.Unmarshal([]byte(raw), &dc)
			if dc.APIToken == "" {
				return nil, fmt.Errorf("cloudflare dns provider %s is missing api_token", prov.Name)
			}
			dnsTokens[d.ID] = dc.APIToken
		}
	}

	// Prune orphaned materialized custom certificate directories.
	if c.cfg.DataDir != "" {
		certsRoot := filepath.Join(c.cfg.DataDir, "certs")
		if entries, err := os.ReadDir(certsRoot); err == nil {
			for _, de := range entries {
				if de.IsDir() && !activeCustom[de.Name()] {
					_ = os.RemoveAll(filepath.Join(certsRoot, de.Name()))
				}
			}
		}
	}

	var extraProxies []string
	if st, err := c.db.GetSetting(ctx, "trusted_proxies"); err == nil {
		for _, p := range strings.Split(st.Value, ",") {
			if t := strings.TrimSpace(p); t != "" {
				extraProxies = append(extraProxies, t)
			}
		}
	}

	var previewBase, previewDNSTok string
	if st, err := c.db.GetSetting(ctx, "preview_wildcard_domain"); err == nil {
		previewBase = strings.TrimSpace(st.Value)
	}
	if st, err := c.db.GetSetting(ctx, "preview_dns_provider_id"); err == nil && strings.TrimSpace(st.Value) != "" {
		if prov, err := c.db.GetProvider(ctx, strings.TrimSpace(st.Value)); err == nil && prov.Kind == "dns" && prov.Driver == "cloudflare" {
			raw := prov.ConfigPlain
			if prov.Encrypted && c.cipher != nil {
				raw, _ = c.cipher.Decrypt(prov.ConfigEnc, crypto.AAD("providers", "config_enc", prov.ID))
			}
			var dc struct {
				APIToken string `json:"api_token"`
			}
			_ = json.Unmarshal([]byte(raw), &dc)
			previewDNSTok = dc.APIToken
		}
	}

	var extraWildcardDNS []WildcardDNSPolicy
	enableOnDemand := false
	if allSettings, err := c.db.ListSettings(ctx); err == nil {
		dbBases := make(map[string]string)
		dbProvs := make(map[string]string)
		for _, st := range allSettings {
			val := strings.TrimSpace(st.Value)
			if val == "" {
				continue
			}
			switch {
			case st.Key == "db_wildcard_domain":
				dbBases[""] = val
			case strings.HasPrefix(st.Key, "db_wildcard_domain:"):
				dbBases[strings.TrimPrefix(st.Key, "db_wildcard_domain:")] = val
			case st.Key == "db_dns_provider_id":
				dbProvs[""] = val
			case strings.HasPrefix(st.Key, "db_dns_provider_id:"):
				dbProvs[strings.TrimPrefix(st.Key, "db_dns_provider_id:")] = val
			}
		}
		for scope, base := range dbBases {
			provID := dbProvs[scope]
			if provID == "" {
				enableOnDemand = true
				continue
			}
			prov, err := c.db.GetProvider(ctx, provID)
			if err != nil || prov.Kind != "dns" || prov.Driver != "cloudflare" {
				enableOnDemand = true
				continue
			}
			raw := prov.ConfigPlain
			if prov.Encrypted && c.cipher != nil {
				raw, _ = c.cipher.Decrypt(prov.ConfigEnc, crypto.AAD("providers", "config_enc", prov.ID))
			}
			var dc struct {
				APIToken string `json:"api_token"`
			}
			_ = json.Unmarshal([]byte(raw), &dc)
			if dc.APIToken != "" {
				extraWildcardDNS = append(extraWildcardDNS, WildcardDNSPolicy{Base: base, APIToken: dc.APIToken})
			} else {
				enableOnDemand = true
			}
		}
	}

	panelAddr := ""
	if c.cfg.Mode != "worker" && strings.TrimSpace(c.cfg.PanelAddr) != "" {
		panelAddr = strings.TrimSpace(c.cfg.PanelAddr)
	}
	return Compile(Options{
		AdminListen:              strings.TrimPrefix(strings.TrimPrefix(c.adminURL, "http://"), "https://"),
		APIHostname:              c.cfg.Hostname,
		APIAddr:                  c.cfg.APIAddr,
		PanelAddr:                panelAddr,
		ACMEEmail:                c.cfg.ACMEEmail,
		AccessLog:                c.accessLog,
		HasRateLimit:             c.HasRateLimit(ctx),
		HasCloudflareDNS:         c.HasCloudflareDNS(ctx),
		TrustedProxies:           extraProxies,
		PreviewAskURL:            LoopbackAskURL(c.cfg.APIAddr, "/internal/caddy/ask"),
		PreviewAuthURL:           LoopbackAskURL(c.cfg.APIAddr, "/internal/caddy/preview-auth"),
		PreviewWildcard:          previewBase,
		PreviewDNSToken:          previewDNSTok,
		ExtraWildcardDNSPolicies: extraWildcardDNS,
		EnableOnDemandTLS:        enableOnDemand,
		ExtraOnDemandHosts:       extraOnDemand,
		Domains:                  httpDomains,
		Upstreams:                upstreams,
		Multi:                    multi,
		Proxies:                  proxies,
		CustomCerts:              customCerts,
		DNSTokens:                dnsTokens,
		Rules:                    byDom,
		Cipher:                   c.cipher,
	})
}

func stripAccessLogConfig(compiled map[string]any) {
	delete(compiled, "logging")
	if apps, ok := compiled["apps"].(map[string]any); ok {
		if httpApp, ok := apps["http"].(map[string]any); ok {
			if srvs, ok := httpApp["servers"].(map[string]any); ok {
				if edge, ok := srvs["lightr_edge"].(map[string]any); ok {
					delete(edge, "logs")
				}
			}
		}
	}
}

func isAccessLogPermErr(err error) bool {
	if err == nil {
		return false
	}
	low := strings.ToLower(err.Error())
	return (strings.Contains(low, "lightr_access") || strings.Contains(low, "setting up custom log")) &&
		(strings.Contains(low, "permission denied") || strings.Contains(low, "read-only file system") || strings.Contains(low, "no such file or directory"))
}

func (c *Client) postLoad(ctx context.Context, compiled map[string]any) error {
	payload, err := json.Marshal(compiled)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.adminURL+"/load", bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("caddy POST /load: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("caddy POST /load %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return nil
}

func (c *Client) Sync(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.syncUnlocked(ctx)
}

// ConfigHash computes a deterministic SHA-256 hash of the expected compiled Caddy JSON.
func (c *Client) ConfigHash(ctx context.Context) (string, error) {
	compiled, err := c.Compile(ctx)
	if err != nil {
		return "", err
	}
	payload, err := json.Marshal(compiled)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:]), nil
}

// DriftCheck compares expected compiled config hash against Caddy's active state and
// immediately re-syncs if Caddy restarted or lost its in-memory routes.
func (c *Client) DriftCheck(ctx context.Context) (resynced bool, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	expected, err := c.ConfigHash(ctx)
	if err != nil {
		return false, err
	}
	raw, err := c.GetConfig(ctx)
	if err != nil {
		return false, err
	}
	var active map[string]any
	if json.Unmarshal(raw, &active) != nil {
		return true, c.syncUnlocked(ctx)
	}
	canon, err := json.Marshal(active)
	if err != nil {
		return false, err
	}
	got := sha256.Sum256(canon)
	if hex.EncodeToString(got[:]) != expected {
		if err := c.syncUnlocked(ctx); err != nil {
			return false, err
		}
		return true, nil
	}
	return false, nil
}

func (c *Client) syncUnlocked(ctx context.Context) error {
	compiled, err := c.Compile(ctx)
	if err != nil {
		return err
	}
	err = c.postLoad(ctx, compiled)
	if err != nil && isAccessLogPermErr(err) {
		// Never let an optional access log directory permission failure block routing or ACME TLS.
		stripAccessLogConfig(compiled)
		return c.postLoad(ctx, compiled)
	}
	return err
}

// SyncWithRetry pushes Caddy configuration with bounded exponential retry backoff.
func (c *Client) SyncWithRetry(ctx context.Context, attempts int) error {
	if attempts <= 0 {
		attempts = 5
	}
	var last error
	for i := range attempts {
		if err := c.Sync(ctx); err != nil {
			last = err
			wait := time.Duration(1<<min(i, 4)) * 500 * time.Millisecond
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(wait):
			}
			continue
		}
		return nil
	}
	return last
}
