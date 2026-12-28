package api

import (
	"crypto/tls"
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/dns"
	"engine/email"
	"engine/system"
)

func (s *Server) listDomains(w http.ResponseWriter, r *http.Request) {
	svcID := r.URL.Query().Get("service_id")
	if svcID != "" {
		sv, ok := s.requireServiceAccess(w, r, svcID, "viewer")
		if !ok {
			return
		}
		if sv.Kind == "app" {
			_, _ = s.ensureAutoPreviewDomain(r.Context(), sv)
		}
	} else {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "service_id is required")
			return
		}
	}
	list, err := s.d.DB.ListDomains(r.Context(), svcID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list domains", err)
		return
	}
	pp := ParsePage(r, 50, map[string]bool{"hostname": true, "created_at": true, "dns_status": true}, "hostname")
	if pp.Query != "" || pp.Status != "" {
		f := make([]core.Domain, 0, len(list))
		for _, d := range list {
			if pp.Query != "" && !strings.Contains(strings.ToLower(d.Hostname), pp.Query) {
				continue
			}
			if pp.Status != "" && strings.ToLower(d.DNSStatus) != pp.Status {
				continue
			}
			f = append(f, d)
		}
		list = f
	}
	sortSlice(list, pp.Order, func(a, b core.Domain) bool {
		switch pp.Sort {
		case "created_at":
			return a.CreatedAt < b.CreatedAt
		case "dns_status":
			return a.DNSStatus < b.DNSStatus
		default:
			return a.Hostname < b.Hostname
		}
	})
	win, meta := SlicePage(list, pp)
	var v4, v6, host string
	if s.d.DNS != nil {
		v4, v6 = s.d.DNS.PublicIPs(r.Context())
	}
	if s.d.Config != nil {
		host = s.d.Config.Hostname
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"domains":         win,
		"pagination":      meta,
		"server_ipv4":     v4,
		"server_ipv6":     v6,
		"server_hostname": host,
	})
}

func (s *Server) getDomain(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, dom)
}

func (s *Server) createDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		core.Domain
		CaddyJSON string `json:"caddy_json"`
	}
	if err := readJSON(w, r, &req); err != nil || req.ServiceID == "" || strings.TrimSpace(req.Hostname) == "" {
		writeErr(w, http.StatusBadRequest, "service_id and hostname are required")
		return
	}
	d := req.Domain
	d.CaddyJSON = req.CaddyJSON
	if _, ok := s.requireServiceAccess(w, r, d.ServiceID, "developer"); !ok {
		return
	}
	if strings.TrimSpace(d.CaddyJSON) != "" {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for custom caddy_json")
			return
		}
	}
	id, _ := crypto.NewID()
	d.ID = id
	d.Hostname = strings.ToLower(strings.TrimSpace(d.Hostname))
	if err := s.d.DB.CreateDomain(r.Context(), &d); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var tlsErr string
	if s.d.Caddy != nil {
		if err := s.d.Caddy.Sync(r.Context()); err != nil {
			tlsErr = err.Error()
		}
	}
	if s.d.Router != nil {
		_ = s.d.Router.Reconcile(r.Context())
	}
	if tlsErr != "" {
		writeJSON(w, http.StatusCreated, map[string]any{
			"id": d.ID, "service_id": d.ServiceID, "hostname": d.Hostname, "kind": d.Kind,
			"port": d.Port, "https": d.HTTPS, "tls_mode": d.TLSMode, "dns_status": d.DNSStatus,
			"ssl_status": "error", "tls_error": tlsErr,
		})
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) deleteDomain(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	err := s.d.DB.DeleteDomain(r.Context(), dom.ID)
	if err == nil && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	if err == nil && s.d.Router != nil {
		_ = s.d.Router.Reconcile(r.Context())
	}
	delResp(w, err)
}

func (s *Server) verifyDomain(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	res, err := s.d.DNS.VerifyDomain(r.Context(), dom.ID)
	if err != nil {
		delResp(w, err)
		return
	}
	res = s.enrichDNSResult(res)
	var caddyErr string
	if s.d.Caddy != nil && (res.Status == "verified" || res.Status == "cloudflare_proxied") && res.SSLStatus != "active" {
		if syncErr := s.d.Caddy.Sync(r.Context()); syncErr != nil {
			caddyErr = syncErr.Error()
		}
	}
	if caddyErr != "" {
		res.TLSError = caddyErr
		res.SSLStatus = "error"
		res.Checks = dns.BuildChecks(res)
	}
	if orgID := s.orgIDForService(r.Context(), dom.ServiceID); orgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{
			OrgID: orgID, Type: "domain.dns", Resource: "domains", ResourceID: dom.ID,
			Status: res.Status, Message: dom.Hostname + " dns=" + res.Status + " ssl=" + res.SSLStatus,
			Meta: map[string]any{"service_id": dom.ServiceID, "hostname": dom.Hostname, "ssl_status": res.SSLStatus},
		})
	}
	orgID := s.orgIDForService(r.Context(), dom.ServiceID)
	if res.Status == "mismatch" || res.Status == "nxdomain" || res.Status == "caa_blocked" {
		s.queueAlertEmails(r.Context(), orgID, email.EventDNSMismatch, "DNS check failed: "+dom.Hostname, email.TemplateData{
			Title:   "DNS verification issue for " + dom.Hostname,
			Summary: "The domain did not pass DNS or CAA verification.",
			Details: []email.DetailRow{
				{Label: "Domain", Value: dom.Hostname},
				{Label: "DNS status", Value: res.Status},
				{Label: "Error", Value: res.Error},
			},
			ActionLabel: "Open domains",
			ActionURL:   s.uiOrigin(r.Context()),
		}, s.recipientEmailsForOrg(r.Context(), orgID, "admin"))
	} else if res.SSLStatus == "error" {
		s.queueAlertEmails(r.Context(), orgID, email.EventTLSFailed, "TLS failure: "+dom.Hostname, email.TemplateData{
			Title:   "TLS certificate error for " + dom.Hostname,
			Summary: "Certificate issuance or renewal reported an error.",
			Details: []email.DetailRow{
				{Label: "Domain", Value: dom.Hostname},
				{Label: "TLS status", Value: res.SSLStatus},
			},
			ActionLabel: "Open domains",
			ActionURL:   s.uiOrigin(r.Context()),
		}, s.recipientEmailsForOrg(r.Context(), orgID, "admin"))
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) enrichDNSResult(res dns.Result) dns.Result {
	if s.d.Config != nil && s.d.Config.Hostname != "" {
		res.TargetHostname = s.d.Config.Hostname
	}
	res.RequiredRecords = dns.BuildRequiredRecords(res.Hostname, res.ExpectedIPv4, res.ExpectedIPv6, res.TargetHostname, res.Wildcard)
	res.Checks = dns.BuildChecks(res)
	return res
}

func (s *Server) dnsCheck(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hostname      string `json:"hostname"`
		DNSProviderID string `json:"dns_provider_id"`
		OrgID         string `json:"org_id"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Hostname) == "" {
		writeErr(w, http.StatusBadRequest, "hostname is required")
		return
	}
	raw := strings.TrimSpace(strings.ToLower(req.Hostname))
	var res dns.Result
	if strings.HasPrefix(raw, "*.") {
		provID := strings.TrimSpace(req.DNSProviderID)
		if provID == "" {
			cleanRaw := strings.TrimSuffix(strings.TrimPrefix(raw, "*."), ".")
			if base, _, savedProv := s.previewConfig(r.Context()); base != "" && cleanRaw == strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(base), "*."), ".") {
				provID = savedProv
			} else if base, _, savedProv := s.dbDomainConfig(r.Context(), strings.TrimSpace(req.OrgID)); base != "" && cleanRaw == strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(base), "*."), ".") {
				provID = savedProv
			}
		}
		res = s.d.DNS.CheckWildcardWithMode(r.Context(), raw, s.previewTLSMode(provID))
	} else {
		res = s.d.DNS.Check(r.Context(), raw)
	}
	writeJSON(w, http.StatusOK, s.enrichDNSResult(res))
}

func (s *Server) domainLogs(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	if s.d.Caddy == nil {
		writeErr(w, http.StatusServiceUnavailable, "caddy unavailable")
		return
	}
	if sv, err := s.d.DB.GetService(r.Context(), dom.ServiceID); err == nil {
		if s.forwardIfRemote(w, r, sv) {
			return
		}
	}
	_ = system.StreamAccessLogs(r.Context(), s.d.Caddy.AccessLogPath(), dom.Hostname, r.URL.Query().Get("follow") != "false", w)
}

func (s *Server) updateDomainTLS(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		TLSMode       string `json:"tls_mode"` // auto | custom | dns01
		CertPEM       string `json:"cert_pem"`
		KeyPEM        string `json:"key_pem"`
		DNSProviderID string `json:"dns_provider_id"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	mode := strings.ToLower(strings.TrimSpace(req.TLSMode))
	switch mode {
	case "auto":
		if err := s.d.DB.ClearDomainTLS(r.Context(), dom.ID, "auto", ""); err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to update domain tls", err)
			return
		}
		dom.TLSMode, dom.CertEnc, dom.KeyEnc, dom.DNSProviderID, dom.HasTLSCert = "auto", "", "", "", false
	case "custom":
		if _, err := tls.X509KeyPair([]byte(req.CertPEM), []byte(req.KeyPEM)); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid PEM certificate/key pair: "+err.Error())
			return
		}
		ce, err := s.d.Cipher.Encrypt(req.CertPEM, crypto.AAD("domains", "cert_enc", dom.ID))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		ke, err := s.d.Cipher.Encrypt(req.KeyPEM, crypto.AAD("domains", "key_enc", dom.ID))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		dom.TLSMode, dom.CertEnc, dom.KeyEnc, dom.DNSProviderID = "custom", ce, ke, ""
	case "dns01":
		if req.DNSProviderID == "" {
			writeErr(w, http.StatusBadRequest, "dns_provider_id is required for dns01")
			return
		}
		if _, ok := s.requireProviderAccess(w, r, req.DNSProviderID, "admin"); !ok {
			return
		}
		dom.TLSMode, dom.DNSProviderID = "dns01", req.DNSProviderID
	default:
		writeErr(w, http.StatusBadRequest, "tls_mode must be auto, custom, or dns01")
		return
	}
	if err := s.d.DB.UpdateDomain(r.Context(), dom); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.d.Caddy != nil {
		if err := s.d.Caddy.Sync(r.Context()); err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
	}
	writeJSON(w, http.StatusOK, dom)
}

func (s *Server) retryDomainTLS(w http.ResponseWriter, r *http.Request) {
	dom, ok := s.requireDomainAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	var caddyErr string
	if s.d.Caddy == nil {
		caddyErr = "caddy manager is unavailable"
	} else if err := s.d.Caddy.Sync(r.Context()); err != nil {
		caddyErr = err.Error()
	}
	var res dns.Result
	if s.d.DNS != nil {
		if v, err := s.d.DNS.VerifyDomain(r.Context(), dom.ID); err == nil {
			res = s.enrichDNSResult(v)
		}
	}
	tlsState := "pending"
	switch strings.ToLower(strings.TrimSpace(res.SSLStatus)) {
	case "valid", "active", "issued", "ok":
		tlsState = "active"
	case "error", "failed", "expired":
		tlsState = "failed"
	default:
		if res.Status == "verified" || res.Status == "cloudflare_proxied" {
			tlsState = "issuing"
		}
	}
	lastErr := res.TLSError
	if lastErr == "" {
		lastErr = res.Error
	}
	if caddyErr != "" {
		tlsState = "failed"
		if lastErr != "" {
			lastErr = caddyErr + "; " + lastErr
		} else {
			lastErr = caddyErr
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"domain_id":  dom.ID,
		"hostname":   dom.Hostname,
		"dns_status": res.Status,
		"ssl_status": res.SSLStatus,
		"ssl_issuer": res.SSLIssuer,
		"ssl_expiry": res.SSLExpiry,
		"tls_error":  res.TLSError,
		"tls_state":  tlsState,
		"last_error": lastErr,
	})
}
