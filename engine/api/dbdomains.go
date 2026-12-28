package api

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strings"

	"engine/caddy"
	"engine/core"
	"engine/crypto"
	"engine/dns"
	"engine/docker"
)

const (
	settingDBDom = "db_wildcard_domain"
	settingDBVer = "db_wildcard_verified"
	settingDBDNS = "db_dns_provider_id"
)

func dbDomainSettingKey(base, orgID string) string {
	id := strings.TrimSpace(orgID)
	if id == "" {
		return base
	}
	return base + ":" + id
}

// dbDomainConfig returns the dedicated Default Database Wildcard Domain configuration.
// Strictly NEVER reads or falls back to preview_wildcard_domain.
func (s *Server) dbDomainConfig(ctx context.Context, orgID string) (base string, verified bool, dnsProvID string) {
	if orgID != "" {
		if st, err := s.d.DB.GetSetting(ctx, dbDomainSettingKey(settingDBDom, orgID)); err == nil && strings.TrimSpace(st.Value) != "" {
			base = strings.TrimSpace(st.Value)
			if v, err := s.d.DB.GetSetting(ctx, dbDomainSettingKey(settingDBVer, orgID)); err == nil {
				verified = strings.EqualFold(strings.TrimSpace(v.Value), "true")
			}
			if p, err := s.d.DB.GetSetting(ctx, dbDomainSettingKey(settingDBDNS, orgID)); err == nil {
				dnsProvID = strings.TrimSpace(p.Value)
			}
			return base, verified, dnsProvID
		}
	}
	if st, err := s.d.DB.GetSetting(ctx, settingDBDom); err == nil {
		base = strings.TrimSpace(st.Value)
	}
	if st, err := s.d.DB.GetSetting(ctx, settingDBVer); err == nil {
		verified = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	if st, err := s.d.DB.GetSetting(ctx, settingDBDNS); err == nil {
		dnsProvID = strings.TrimSpace(st.Value)
	}
	return base, verified, dnsProvID
}

func (s *Server) getDatabaseDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, _ := currentPrincipal(ctx)
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if orgID != "" {
		if !s.hasOrgAccess(ctx, p, orgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	} else if roleRank(p.role) < roleRank("admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	base, verified, dnsProvID := s.dbDomainConfig(ctx, orgID)
	tlsMode := s.previewTLSMode(dnsProvID)
	var v4, v6, serverHost string
	if s.d.DNS != nil {
		v4, v6 = s.d.DNS.PublicIPs(ctx)
	}
	if s.d.Config != nil {
		serverHost = s.d.Config.Hostname
	}
	resp := map[string]any{
		"org_id":           orgID,
		"wildcard_domain":  base,
		"verified":         verified,
		"dns_provider_id":  dnsProvID,
		"tls_mode":         tlsMode,
		"server_ipv4":      v4,
		"server_ipv6":      v6,
		"server_hostname":  serverHost,
		"required_records": dns.BuildRequiredRecords(base, v4, v6, serverHost, true),
	}
	wantCheck := r.URL.Query().Get("check") == "1" || r.URL.Query().Get("check") == "true"
	if wantCheck && base != "" && s.d.DNS != nil {
		chk := s.enrichDNSResult(s.d.DNS.CheckWildcardWithMode(ctx, base, tlsMode))
		resp["check"] = chk
		resp["verified"] = chk.Status == "verified" || chk.Status == "cloudflare_proxied"
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) setDatabaseDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, _ := currentPrincipal(ctx)
	var req struct {
		OrgID          string `json:"org_id"`
		WildcardDomain string `json:"wildcard_domain"`
		DNSProviderID  string `json:"dns_provider_id"`
		Verified       *bool  `json:"verified"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID != "" {
		if !s.hasOrgAccess(ctx, p, orgID, "admin") {
			writeErr(w, http.StatusForbidden, "admin role required for organization")
			return
		}
	} else if !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "owner role required to set default global database domain")
		return
	}
	base := caddy.NormalizeWildcardBase(req.WildcardDomain)
	if base == "" {
		writeErr(w, http.StatusBadRequest, "wildcard_domain is required")
		return
	}
	dnsProvID := strings.TrimSpace(req.DNSProviderID)
	if dnsProvID != "" {
		prov, ok := s.requireProviderAccess(w, r, dnsProvID, "admin")
		if !ok {
			return
		}
		if prov.Kind != "dns" || prov.Driver != "cloudflare" {
			writeErr(w, http.StatusBadRequest, "wildcard DNS-01 requires a Cloudflare DNS provider")
			return
		}
		if s.d.Caddy != nil && !s.d.Caddy.HasCloudflareDNS(ctx) {
			writeErr(w, http.StatusBadRequest, "installed Caddy binary is missing dns.providers.cloudflare module; switch to Manual DNS or install xcaddy with Cloudflare plugin")
			return
		}
	}
	tlsMode := s.previewTLSMode(dnsProvID)
	var v4, v6, serverHost string
	if s.d.DNS != nil {
		v4, v6 = s.d.DNS.PublicIPs(ctx)
	}
	if s.d.Config != nil {
		serverHost = s.d.Config.Hostname
	}
	verified := false
	var chk *dns.Result
	if req.Verified != nil {
		verified = *req.Verified
	} else if s.d.DNS != nil {
		res := s.enrichDNSResult(s.d.DNS.CheckWildcardWithMode(ctx, base, tlsMode))
		chk = &res
		verified = res.Status == "verified" || res.Status == "cloudflare_proxied"
	}
	verStr := "false"
	if verified {
		verStr = "true"
	}
	_, _ = s.d.DB.SetSetting(ctx, dbDomainSettingKey(settingDBDom, orgID), base)
	_, _ = s.d.DB.SetSetting(ctx, dbDomainSettingKey(settingDBVer, orgID), verStr)
	_, _ = s.d.DB.SetSetting(ctx, dbDomainSettingKey(settingDBDNS, orgID), dnsProvID)

	assignedDatabases := s.reconcileAutoDBDomains(ctx, orgID)
	var caddyErr string
	if s.d.Caddy != nil {
		if err := s.d.Caddy.Sync(ctx); err != nil {
			caddyErr = err.Error()
		}
	}
	if s.d.Router != nil {
		_ = s.d.Router.Reconcile(ctx)
	}
	resp := map[string]any{
		"org_id":             orgID,
		"wildcard_domain":    base,
		"verified":           verified,
		"dns_provider_id":    dnsProvID,
		"tls_mode":           tlsMode,
		"server_ipv4":        v4,
		"server_ipv6":        v6,
		"server_hostname":    serverHost,
		"required_records":   dns.BuildRequiredRecords(base, v4, v6, serverHost, true),
		"assigned_databases": assignedDatabases,
	}
	if caddyErr != "" {
		resp["caddy_error"] = caddyErr
	}
	if chk != nil {
		resp["check"] = chk
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) syncDBRouting(ctx context.Context) {
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(ctx)
	}
	if s.d.Router != nil {
		_ = s.d.Router.Reconcile(ctx)
	}
}

func (s *Server) findPrimaryDBDomain(ctx context.Context, serviceID string) *core.Domain {
	doms, err := s.d.DB.ListDomains(ctx, serviceID)
	if err != nil {
		return nil
	}
	for i := range doms {
		d := doms[i]
		if d.Kind != "preview" && strings.TrimSpace(d.Hostname) != "" && net.ParseIP(strings.TrimSpace(d.Hostname)) == nil {
			return &d
		}
	}
	return nil
}

func (s *Server) mysqlExternalInUse(ctx context.Context, excludeID string) bool {
	allSvcs, err := s.d.DB.ListServices(ctx, "", "database")
	if err != nil {
		return false
	}
	for _, other := range allSvcs {
		if other.ID == excludeID {
			continue
		}
		oe := strings.ToLower(strings.TrimSpace(other.Engine))
		if oe != "mysql" && oe != "mariadb" {
			continue
		}
		var oSpec core.DBSpec
		if json.Unmarshal([]byte(other.SpecJSON), &oSpec) == nil && oSpec.ExposeExternal {
			return true
		}
	}
	return false
}

// autoEnableDBAccess automatically assigns a permanent hostname under the org's
// Default Database Domain and enables external access unless the user explicitly disabled it.
func (s *Server) autoEnableDBAccess(ctx context.Context, sv *core.Service) (*core.Domain, bool, error) {
	if sv == nil || sv.Kind != "database" {
		return nil, false, nil
	}
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
	if dsp.ExternalDisabled {
		return s.findPrimaryDBDomain(ctx, sv.ID), false, nil
	}
	dom, err := s.ensureAutoDBDomain(ctx, sv)
	if err != nil || dom == nil {
		return dom, false, err
	}
	if dsp.ExposeExternal {
		return dom, false, nil
	}
	eng := strings.ToLower(strings.TrimSpace(sv.Engine))
	if (eng == "mysql" || eng == "mariadb") && s.mysqlExternalInUse(ctx, sv.ID) {
		return dom, false, nil
	}
	dsp.ExposeExternal = true
	dsp.ExternalPort = docker.DBExternalPort(sv.Engine)
	dsp.TLSEnabled = eng != "mysql" && eng != "mariadb"
	raw, err := json.Marshal(dsp)
	if err != nil {
		return dom, false, err
	}
	sv.SpecJSON = string(raw)
	if err := s.d.DB.UpdateService(ctx, sv); err != nil {
		return dom, false, err
	}
	return dom, true, nil
}

// reconcileAutoDBDomains assigns a permanent unique hostname under the configured
// Default Database Domain and enables external access for every database that the
// user has not explicitly disabled.
func (s *Server) reconcileAutoDBDomains(ctx context.Context, orgID string) int {
	svcs, err := s.d.DB.ListServices(ctx, orgID, "database")
	if err != nil {
		return 0
	}
	assigned := 0
	for i := range svcs {
		dom, changed, err := s.autoEnableDBAccess(ctx, &svcs[i])
		if err == nil && dom != nil && changed {
			assigned++
		}
	}
	return assigned
}

// updateDatabaseDomain gives full lifecycle control over a database's external hostname:
// edit_prefix (<label>.<db_base>), regenerate (<random>.<db_base>), or custom (<fqdn>).
func (s *Server) updateDatabaseDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "database domain controls apply only to databases")
		return
	}
	var req struct {
		Action   string `json:"action"` // edit_prefix | regenerate | custom
		Prefix   string `json:"prefix"`
		Hostname string `json:"hostname"`
		Replace  *bool  `json:"replace"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	action := strings.ToLower(strings.TrimSpace(req.Action))
	existing := s.findPrimaryDBDomain(ctx, sv.ID)
	dbBase, dbVerified, _ := s.dbDomainConfig(ctx, sv.OrgID)
	cleanBase := caddy.NormalizeWildcardBase(dbBase)
	dnsStatus := "pending"
	if dbVerified {
		dnsStatus = "verified"
	}

	var targetHost string
	switch action {
	case "edit_prefix":
		if cleanBase == "" {
			writeErr(w, http.StatusBadRequest, "configure a Default Database Domain under Domains -> Database first")
			return
		}
		label := strings.ToLower(strings.TrimSpace(req.Prefix))
		if !caddy.ValidSubdomainLabel(label) {
			writeErr(w, http.StatusBadRequest, "subdomain prefix must be 1-63 lowercase alphanumeric characters or internal hyphens")
			return
		}
		targetHost = label + "." + cleanBase
	case "regenerate":
		if cleanBase == "" {
			writeErr(w, http.StatusBadRequest, "configure a Default Database Domain under Domains -> Database first")
			return
		}
		for range 5 {
			cand, err := caddy.GenerateSixCharHost(cleanBase)
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			if existing != nil && strings.EqualFold(cand, existing.Hostname) {
				continue
			}
			if _, err := s.d.DB.GetDomainByHostname(ctx, cand); err != nil {
				targetHost = cand
				break
			}
		}
		if targetHost == "" {
			writeErr(w, http.StatusConflict, "could not allocate unique database hostname")
			return
		}
	case "custom":
		host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Hostname)), ".")
		if host == "" || !validHostnameRe.MatchString(host) || net.ParseIP(host) != nil {
			writeErr(w, http.StatusBadRequest, "enter a valid custom DNS hostname (e.g. pg.example.com)")
			return
		}
		targetHost = host
		dnsStatus = "pending"
	default:
		writeErr(w, http.StatusBadRequest, "action must be edit_prefix, regenerate, or custom")
		return
	}

	if other, err := s.d.DB.GetDomainByHostname(ctx, targetHost); err == nil && (existing == nil || other.ID != existing.ID) {
		writeErr(w, http.StatusConflict, "hostname is already assigned to another resource")
		return
	}

	var saved *core.Domain
	replace := req.Replace == nil || *req.Replace
	if existing != nil && replace {
		existing.Hostname = targetHost
		existing.Kind = "prod"
		existing.Port = docker.DBExternalPort(sv.Engine)
		existing.HTTPS = true
		existing.DNSStatus = dnsStatus
		if err := s.d.DB.UpdateDomain(ctx, existing); err != nil {
			safeErr(w, http.StatusConflict, "failed to update database hostname", err)
			return
		}
		saved = existing
	} else {
		did, _ := crypto.NewID()
		dom := &core.Domain{
			ID:        did,
			ServiceID: sv.ID,
			Hostname:  targetHost,
			Kind:      "prod",
			Port:      docker.DBExternalPort(sv.Engine),
			HTTPS:     true,
			DNSStatus: dnsStatus,
		}
		if err := s.d.DB.CreateDomain(ctx, dom); err != nil {
			safeErr(w, http.StatusConflict, "failed to create database hostname", err)
			return
		}
		saved = dom
	}

	s.syncDBRouting(ctx)
	conn, _, _ := s.buildDBConnection(ctx, sv, true)
	writeJSON(w, http.StatusOK, map[string]any{
		"domain":     saved,
		"connection": conn,
	})
}

// deleteDatabaseDomain removes all assigned external DB hostnames and disables external exposure immediately.
func (s *Server) deleteDatabaseDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "database domain controls apply only to databases")
		return
	}
	if doms, err := s.d.DB.ListDomains(ctx, sv.ID); err == nil {
		for _, d := range doms {
			if d.Kind != "preview" {
				_ = s.d.DB.DeleteDomain(ctx, d.ID)
			}
		}
	}
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
	dsp.ExposeExternal = false
	dsp.ExternalDisabled = true
	dsp.ExternalPort = 0
	dsp.TLSEnabled = false
	if raw, err := json.Marshal(dsp); err == nil {
		sv.SpecJSON = string(raw)
		_ = s.d.DB.UpdateService(ctx, sv)
	}
	s.syncDBRouting(ctx)
	conn, _, _ := s.buildDBConnection(ctx, sv, true)
	writeJSON(w, http.StatusOK, map[string]any{
		"service_id":      sv.ID,
		"expose_external": false,
		"connection":      conn,
	})
}
