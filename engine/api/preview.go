package api

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"

	"engine/caddy"
	"engine/core"
	"engine/crypto"
	"engine/dns"
	"engine/docker"
)

const (
	previewCookieName    = "lightr_preview"
	previewNoIndexHeader = "noindex, nofollow, noarchive, nosnippet"
	settingPreviewDom    = "preview_wildcard_domain"
	settingPreviewVer    = "preview_wildcard_verified"
	settingPreviewDNS    = "preview_dns_provider_id"
)

type previewTicket struct {
	sessionID string
	userID    string
	host      string
	expiresAt time.Time
}

const maxPreviewTickets = 10000

type ticketStore struct {
	mu        sync.Mutex
	cookieKey []byte
	ticketKey []byte
	tickets   map[string]previewTicket
}

func newTicketStore(c *crypto.Cipher) *ticketStore {
	var ck, tk []byte
	if c != nil {
		ck, _ = c.PreviewCookieKey()
		tk, _ = c.PreviewTicketKey()
	}
	if len(ck) == 0 {
		r, _ := crypto.NewToken()
		ck = []byte(r)
	}
	if len(tk) == 0 {
		r, _ := crypto.NewToken()
		tk = []byte(r)
	}
	return &ticketStore{cookieKey: ck, ticketKey: tk, tickets: make(map[string]previewTicket)}
}

func (ts *ticketStore) signCookie(sessionID string) string {
	mac := hmac.New(sha256.New, ts.cookieKey)
	mac.Write([]byte("preview:" + sessionID))
	return sessionID + "." + hex.EncodeToString(mac.Sum(nil))
}

func (ts *ticketStore) verifyCookie(val string) (string, bool) {
	parts := strings.SplitN(val, ".", 2)
	if len(parts) != 2 || parts[0] == "" {
		return "", false
	}
	want := ts.signCookie(parts[0])
	if !hmac.Equal([]byte(want), []byte(val)) {
		return "", false
	}
	return parts[0], true
}

func (ts *ticketStore) issue(sessionID, userID, host string) (string, error) {
	nonce, err := crypto.NewToken()
	if err != nil {
		return "", err
	}
	mac := hmac.New(sha256.New, ts.ticketKey)
	mac.Write([]byte(nonce + "|" + sessionID + "|" + strings.ToLower(host)))
	tok := nonce + "." + hex.EncodeToString(mac.Sum(nil))

	now := time.Now()
	ts.mu.Lock()
	for k, v := range ts.tickets {
		if now.After(v.expiresAt) {
			delete(ts.tickets, k)
		}
	}
	if len(ts.tickets) >= maxPreviewTickets {
		ts.mu.Unlock()
		return "", http.ErrHandlerTimeout
	}
	ts.tickets[tok] = previewTicket{
		sessionID: sessionID,
		userID:    userID,
		host:      strings.ToLower(host),
		expiresAt: now.Add(30 * time.Second),
	}
	ts.mu.Unlock()
	return tok, nil
}

func (ts *ticketStore) consume(tok, host string) (previewTicket, bool) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	tk, ok := ts.tickets[tok]
	if !ok {
		return previewTicket{}, false
	}
	delete(ts.tickets, tok) // Strictly single-use.
	if time.Now().After(tk.expiresAt) {
		return previewTicket{}, false
	}
	if tk.host != strings.ToLower(host) {
		return previewTicket{}, false
	}
	return tk, true
}

func (s *Server) previewConfig(ctx context.Context) (base string, verified bool, dnsProvID string) {
	if st, err := s.d.DB.GetSetting(ctx, settingPreviewDom); err == nil {
		base = strings.TrimSpace(st.Value)
	}
	if st, err := s.d.DB.GetSetting(ctx, settingPreviewVer); err == nil {
		verified = strings.EqualFold(strings.TrimSpace(st.Value), "true")
	}
	if st, err := s.d.DB.GetSetting(ctx, settingPreviewDNS); err == nil {
		dnsProvID = strings.TrimSpace(st.Value)
	}
	return base, verified, dnsProvID
}

func (s *Server) previewTLSMode(dnsProvID string) string {
	if strings.TrimSpace(dnsProvID) != "" {
		return "dns01"
	}
	return "on_demand_http01"
}

func (s *Server) getPreviewDomain(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	base, verified, dnsProvID := s.previewConfig(ctx)
	tlsMode := s.previewTLSMode(dnsProvID)
	var v4, v6, serverHost string
	if s.d.DNS != nil {
		v4, v6 = s.d.DNS.PublicIPs(ctx)
	}
	if s.d.Config != nil {
		serverHost = s.d.Config.Hostname
	}
	resp := map[string]any{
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

func (s *Server) setPreviewDomain(w http.ResponseWriter, r *http.Request) {
	var req struct {
		WildcardDomain string `json:"wildcard_domain"`
		DNSProviderID  string `json:"dns_provider_id"`
		Verified       *bool  `json:"verified"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	base := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(req.WildcardDomain)), "*."), ".")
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
		if s.d.Caddy != nil && !s.d.Caddy.HasCloudflareDNS(r.Context()) {
			writeErr(w, http.StatusBadRequest, "installed Caddy binary is missing dns.providers.cloudflare module; switch to Manual DNS or install xcaddy with Cloudflare plugin")
			return
		}
	}
	tlsMode := s.previewTLSMode(dnsProvID)
	var v4, v6, serverHost string
	if s.d.DNS != nil {
		v4, v6 = s.d.DNS.PublicIPs(r.Context())
	}
	if s.d.Config != nil {
		serverHost = s.d.Config.Hostname
	}
	verified := false
	var chk *dns.Result
	if req.Verified != nil {
		verified = *req.Verified
	} else if s.d.DNS != nil {
		res := s.enrichDNSResult(s.d.DNS.CheckWildcardWithMode(r.Context(), base, tlsMode))
		chk = &res
		verified = res.Status == "verified" || res.Status == "cloudflare_proxied"
	}
	_, _ = s.d.DB.SetSetting(r.Context(), settingPreviewDom, base)
	verStr := "false"
	if verified {
		verStr = "true"
	}
	_, _ = s.d.DB.SetSetting(r.Context(), settingPreviewVer, verStr)
	_, _ = s.d.DB.SetSetting(r.Context(), settingPreviewDNS, dnsProvID)
	assignedPreviews, _ := caddy.ReconcileAutoPreviewDomains(r.Context(), s.d.DB)
	var caddyErr string
	if s.d.Caddy != nil {
		if err := s.d.Caddy.Sync(r.Context()); err != nil {
			caddyErr = err.Error()
		}
	}
	resp := map[string]any{
		"wildcard_domain":   base,
		"verified":          verified,
		"dns_provider_id":   dnsProvID,
		"tls_mode":          tlsMode,
		"server_ipv4":       v4,
		"server_ipv6":       v6,
		"server_hostname":   serverHost,
		"required_records":  dns.BuildRequiredRecords(base, v4, v6, serverHost, true),
		"assigned_previews": assignedPreviews,
	}
	if caddyErr != "" {
		resp["caddy_error"] = caddyErr
	}
	if chk != nil {
		resp["check"] = chk
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) createPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	parent, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	base, verified, _ := s.previewConfig(ctx)
	if err := caddy.ValidateWildcardReady(base, verified); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var req struct {
		PRNumber  int    `json:"pr_number"`
		Branch    string `json:"branch"`
		CommitSHA string `json:"commit_sha"`
	}
	_ = readJSON(w, r, &req)
	host, err := caddy.GeneratePreviewHost(parent.Name, base)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	pid, _ := crypto.NewID()
	specBytes, _ := json.Marshal(core.PreviewSpec{
		PRNumber: req.PRNumber, Branch: req.Branch, CommitSHA: req.CommitSHA, Hostname: host,
	})
	pv := &core.Service{
		ID: pid, OrgID: parent.OrgID, NodeID: parent.NodeID, ParentID: parent.ID,
		Kind: "preview", Engine: parent.Engine, Name: parent.Name + "-pv-" + pid[:6],
		Environment: "preview", SpecJSON: string(specBytes), State: "stopped", AutoPort: true,
	}
	if err := s.d.DB.CreateService(ctx, pv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	did, _ := crypto.NewID()
	dom := &core.Domain{ID: did, ServiceID: pv.ID, Hostname: host, Kind: "preview", Port: parent.Port, HTTPS: true, DNSStatus: "verified"}
	if err := s.d.DB.CreateDomain(ctx, dom); err != nil {
		_ = s.d.DB.DeleteService(ctx, pv.ID)
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(ctx)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"preview": toServiceDTO(*pv), "domain": dom, "url": "https://" + host})
}

func (s *Server) deletePreview(w http.ResponseWriter, r *http.Request) {
	parentID := r.PathValue("id")
	pid := r.PathValue("pid")
	pv, ok := s.requireServiceAccess(w, r, pid, "admin")
	if !ok {
		return
	}
	if pv.Kind != "preview" || pv.ParentID != parentID {
		writeErr(w, http.StatusNotFound, "preview not found for this service")
		return
	}
	if s.d.Docker != nil && pv.ContainerID != "" {
		_ = s.d.Docker.Remove(r.Context(), pv.ContainerID)
	}
	err := s.d.DB.DeleteService(r.Context(), pid)
	if err == nil && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	delResp(w, err)
}

func (s *Server) isAllowedPreviewHost(ctx context.Context, rawHost string) bool {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawHost)), ".")
	if host == "" || strings.Contains(host, "*") {
		return false
	}
	dom, err := s.d.DB.GetDomainByHostname(ctx, host)
	if err != nil {
		return false
	}
	sv, err := s.d.DB.GetService(ctx, dom.ServiceID)
	if err != nil {
		return false
	}
	// Approve non-preview custom/default database domains attached to externally exposed databases
	// so Caddy On-Demand TLS issues trusted certificates consumed by the built-in L4 SNI router.
	if sv.Kind == "database" {
		if dom.Kind == "preview" {
			return false
		}
		var dsp core.DBSpec
		if json.Unmarshal([]byte(sv.SpecJSON), &dsp) == nil && dsp.ExposeExternal {
			return true
		}
		return false
	}
	if dom.Kind != "preview" {
		return false
	}
	if base, _, _ := s.previewConfig(ctx); base != "" {
		cleanBase := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(base)), "*."), ".")
		if cleanBase != "" && !strings.HasSuffix(host, "."+cleanBase) {
			return false
		}
	}
	return true
}

// caddyAsk is Caddy's strict loopback-only On-Demand TLS allowlist endpoint (/internal/caddy/ask).
// Approves ONLY registered active project preview subdomains under the configured base domain.
func (s *Server) caddyAsk(w http.ResponseWriter, r *http.Request) {
	if !isLoopbackPeer(r) || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Forwarded-Proto") != "" {
		writeErr(w, http.StatusForbidden, "loopback only")
		return
	}
	if !s.isAllowedPreviewHost(r.Context(), r.URL.Query().Get("domain")) {
		writeErr(w, http.StatusForbidden, "domain not registered as active preview")
		return
	}
	w.WriteHeader(http.StatusOK)
}

// previewAsk is Caddy's internal On-Demand TLS ask endpoint.
// Approves ONLY hostnames matching an active registered preview domain.
func (s *Server) previewAsk(w http.ResponseWriter, r *http.Request) {
	if !s.isAllowedPreviewHost(r.Context(), r.URL.Query().Get("domain")) {
		writeErr(w, http.StatusForbidden, "domain not registered as active preview")
		return
	}
	w.WriteHeader(http.StatusOK)
}

// StripFrameBlockingCSP removes frame-ancestors directives from a CSP header value
// while preserving all other security directives.
func StripFrameBlockingCSP(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	parts := strings.Split(raw, ";")
	kept := make([]string, 0, len(parts))
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			continue
		}
		low := strings.ToLower(t)
		if low == "frame-ancestors" || strings.HasPrefix(low, "frame-ancestors ") {
			continue
		}
		kept = append(kept, t)
	}
	return strings.Join(kept, "; ")
}

func (s *Server) servicePreviewProxy(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	sv, ok := s.requireServiceAccess(w, r, id, "viewer")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if s.d.Docker != nil && sv.ContainerID != "" && sv.OrgID != "" {
		if cip, _, bErr := s.d.Docker.BridgeIP(r.Context(), sv.ContainerID, docker.OrgNetwork(sv.OrgID)); bErr == nil && cip != "" && cip != sv.ContainerIP {
			sv.ContainerIP = cip
		}
	}
	dials := caddy.ResolveServiceUpstreams(*sv, core.Domain{Port: sv.Port})
	if len(dials) == 0 {
		writeErr(w, http.StatusServiceUnavailable, "no active container upstream")
		return
	}
	target, err := url.Parse("http://" + dials[0])
	if err != nil {
		writeErr(w, http.StatusBadGateway, "invalid upstream address")
		return
	}
	prefix := "/v1/services/" + id + "/preview-proxy"
	panelPrefix := "/api/preview/" + id

	rp := httputil.NewSingleHostReverseProxy(target)
	rp.Transport = &http.Transport{
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second}).DialContext,
		ResponseHeaderTimeout: 30 * time.Second,
		IdleConnTimeout:       30 * time.Second,
	}
	origDir := rp.Director
	rp.Director = func(req *http.Request) {
		origDir(req)
		trimmed := strings.TrimPrefix(req.URL.Path, prefix)
		if trimmed == "" || !strings.HasPrefix(trimmed, "/") {
			trimmed = "/" + trimmed
		}
		req.URL.Path = trimmed
		req.URL.RawPath = ""
		req.Host = target.Host
		// Strip Lightr session cookies, Bearer tokens, and internal auth headers before forwarding
		// to untrusted user application containers.
		req.Header.Del("Authorization")
		req.Header.Del("Cookie")
		req.Header.Del("Proxy-Authorization")
		req.Header.Del("X-Api-Key")
		for k := range req.Header {
			if strings.HasPrefix(strings.ToLower(k), "x-lightr-") {
				req.Header.Del(k)
			}
		}
		req.Header.Set("Accept-Encoding", "identity")
		req.Header.Set("X-Forwarded-Proto", "http")
		req.Header.Set("X-Forwarded-Prefix", panelPrefix)
	}
	rp.ModifyResponse = func(resp *http.Response) error {
		resp.Header.Del("X-Frame-Options")
		resp.Header.Del("Cross-Origin-Embedder-Policy")
		resp.Header.Del("Cross-Origin-Opener-Policy")
		resp.Header.Del("Cross-Origin-Resource-Policy")
		for _, hdr := range []string{"Content-Security-Policy", "Content-Security-Policy-Report-Only"} {
			if val := resp.Header.Get(hdr); val != "" {
				cleaned := StripFrameBlockingCSP(val)
				if cleaned == "" {
					resp.Header.Del(hdr)
				} else {
					resp.Header.Set(hdr, cleaned)
				}
			}
		}
		if loc := resp.Header.Get("Location"); loc != "" {
			if strings.HasPrefix(loc, "/") && !strings.HasPrefix(loc, "//") && !strings.HasPrefix(loc, panelPrefix) {
				resp.Header.Set("Location", panelPrefix+loc)
			} else if lu, err := url.Parse(loc); err == nil && (lu.Scheme == "http" || lu.Scheme == "https") {
				lh := strings.ToLower(lu.Hostname())
				if lu.Host == target.Host || lh == "localhost" || lh == "127.0.0.1" || lh == "0.0.0.0" || lh == "::1" || (sv.ContainerIP != "" && lh == sv.ContainerIP) {
					rel := lu.RequestURI()
					if !strings.HasPrefix(rel, "/") {
						rel = "/" + rel
					}
					resp.Header.Set("Location", panelPrefix+rel)
				}
			}
		}
		resp.Header.Set("Cache-Control", "no-store")
		return nil
	}
	rp.ErrorHandler = func(rw http.ResponseWriter, _ *http.Request, pErr error) {
		writeErr(rw, http.StatusBadGateway, "preview upstream unavailable: "+pErr.Error())
	}
	rp.ServeHTTP(w, r)
}

func (s *Server) activeSessionFromRequest(r *http.Request) (*core.Session, *core.User) {
	ctx := r.Context()
	// 1. Check preview-scoped signed cookie bound to a live session row.
	if c, err := r.Cookie(previewCookieName); err == nil && s.tickets != nil {
		if sid, ok := s.tickets.verifyCookie(c.Value); ok {
			if sess, err := s.d.DB.GetSession(ctx, sid); err == nil {
				if exp, err := time.Parse(time.RFC3339, sess.ExpiresAt); err == nil && time.Now().UTC().Before(exp) {
					if u, err := s.d.DB.GetUser(ctx, sess.UserID); err == nil && !u.Disabled {
						return sess, u
					}
				}
			}
		}
	}
	// 2. Check standard hub session cookie or Authorization Bearer token.
	if raw := s.extractAuthToken(r); raw != "" {
		if sess, err := s.d.DB.GetSessionByHash(ctx, crypto.HashToken(raw)); err == nil {
			if exp, err := time.Parse(time.RFC3339, sess.ExpiresAt); err == nil && time.Now().UTC().Before(exp) {
				if u, err := s.d.DB.GetUser(ctx, sess.UserID); err == nil && !u.Disabled {
					return sess, u
				}
			}
		}
	}
	return nil, nil
}

func isLoopbackPeer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.TrimSpace(host))
	return ip != nil && ip.IsLoopback()
}

// caddyPreviewAuth is Caddy's loopback-only forward_auth endpoint (/internal/caddy/preview-auth).
func (s *Server) caddyPreviewAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", previewNoIndexHeader)
	if !isLoopbackPeer(r) {
		writeErr(w, http.StatusForbidden, "loopback only")
		return
	}
	s.previewAuth(w, r)
}

// previewAuth is called by Caddy forward_auth on every preview domain route.
func (s *Server) previewAuth(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", previewNoIndexHeader)
	fwdHostRaw := ""
	fwdURI := "/"
	if isLoopbackPeer(r) {
		fwdHostRaw = r.Header.Get("X-Forwarded-Host")
		if u := r.Header.Get("X-Forwarded-Uri"); u != "" {
			fwdURI = u
		}
	} else {
		fwdHostRaw = r.Host
		if u := r.URL.RequestURI(); u != "" {
			fwdURI = u
		}
	}
	fwdHost := strings.TrimSuffix(strings.ToLower(strings.Split(fwdHostRaw, ":")[0]), ".")
	// Strictly require that the target hostname is an active registered preview domain.
	dom, dErr := s.d.DB.GetDomainByHostname(r.Context(), fwdHost)
	if fwdHost == "" || dErr != nil || dom.Kind != "preview" {
		writeErr(w, http.StatusForbidden, "preview domain is not active")
		return
	}
	sv, sErr := s.d.DB.GetService(r.Context(), dom.ServiceID)
	if sErr != nil {
		writeErr(w, http.StatusForbidden, "preview project not found")
		return
	}
	if _, u := s.activeSessionFromRequest(r); u != nil {
		if sv.OrgID != "" {
			if _, err := s.d.DB.GetMember(r.Context(), sv.OrgID, u.ID); err != nil {
				writeErr(w, http.StatusForbidden, "not a member of preview organization")
				return
			}
		}
		w.Header().Set("X-Lightr-User", u.ID)
		w.WriteHeader(http.StatusOK)
		return
	}
	// Non-browser / bot / API requests receive 401 cleanly and never reach the upstream container.
	if !strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") {
		writeErr(w, http.StatusUnauthorized, "authentication required for preview")
		return
	}
	if !strings.HasPrefix(fwdURI, "/") || strings.HasPrefix(fwdURI, "//") || strings.Contains(fwdURI, "\\") {
		fwdURI = "/"
	}
	previewURL := "https://" + fwdHost + fwdURI
	hubHost := s.panelHost(r.Context())
	if hubHost == "" {
		writeErr(w, http.StatusServiceUnavailable, "panel hostname is not configured")
		return
	}
	dest := "https://" + hubHost + "/v1/preview/handoff?redirect=" + url.QueryEscape(previewURL)
	http.Redirect(w, r, dest, http.StatusFound)
}

// previewHandoff verifies the user's hub session and redirects back to the preview domain
// with a single-use 30-second cryptographically signed token.
func (s *Server) previewHandoff(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", previewNoIndexHeader)
	raw := strings.TrimSpace(r.URL.Query().Get("redirect"))
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		writeErr(w, http.StatusBadRequest, "invalid redirect")
		return
	}
	targetHost := strings.ToLower(u.Hostname())
	dom, err := s.d.DB.GetDomainByHostname(r.Context(), targetHost)
	if err != nil || dom.Kind != "preview" {
		writeErr(w, http.StatusForbidden, "redirect target is not an active preview domain")
		return
	}
	sess, usr := s.activeSessionFromRequest(r)
	if sess == nil || usr == nil {
		if !strings.Contains(strings.ToLower(r.Header.Get("Accept")), "text/html") {
			writeErr(w, http.StatusUnauthorized, "login required")
			return
		}
		loginBase := s.uiOrigin(r.Context())
		http.Redirect(w, r, loginBase+"/login?next="+url.QueryEscape(r.URL.RequestURI()), http.StatusFound)
		return
	}
	// Verify caller belongs to the preview's owning organization before issuing token.
	if sv, err := s.d.DB.GetService(r.Context(), dom.ServiceID); err == nil && sv.OrgID != "" {
		if _, err := s.d.DB.GetMember(r.Context(), sv.OrgID, usr.ID); err != nil {
			writeErr(w, http.StatusForbidden, "not a member of preview organization")
			return
		}
	}
	tok, err := s.tickets.issue(sess.ID, usr.ID, targetHost)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	nextPath := u.RequestURI()
	if nextPath == "" {
		nextPath = "/"
	}
	cb := "https://" + targetHost + "/__lightr_preview_cb?token=" + url.QueryEscape(tok) + "&next=" + url.QueryEscape(nextPath)
	http.Redirect(w, r, cb, http.StatusFound)
}

// previewCallback consumes the single-use 30s token, sets a preview-scoped HttpOnly cookie,
// and redirects cleanly to the requested preview path.
func (s *Server) previewCallback(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Robots-Tag", previewNoIndexHeader)
	tok := strings.TrimSpace(r.URL.Query().Get("token"))
	if tok == "" {
		tok = strings.TrimSpace(r.URL.Query().Get("ticket"))
	}
	host := strings.ToLower(strings.Split(r.Host, ":")[0])
	tk, ok := s.tickets.consume(tok, host)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "invalid, expired, or reused preview token")
		return
	}
	// Ensure preview domain is still active (not rotated/deleted).
	dom, err := s.d.DB.GetDomainByHostname(r.Context(), host)
	if err != nil || dom.Kind != "preview" {
		writeErr(w, http.StatusForbidden, "preview domain is no longer active")
		return
	}
	// Ensure the underlying session was not revoked and user is still active and in the owning org.
	sess, err := s.d.DB.GetSession(r.Context(), tk.sessionID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "session revoked")
		return
	}
	if u, err := s.d.DB.GetUser(r.Context(), sess.UserID); err != nil || u.Disabled {
		writeErr(w, http.StatusUnauthorized, "account disabled")
		return
	}
	if sv, err := s.d.DB.GetService(r.Context(), dom.ServiceID); err == nil && sv.OrgID != "" {
		if _, err := s.d.DB.GetMember(r.Context(), sv.OrgID, sess.UserID); err != nil {
			writeErr(w, http.StatusForbidden, "not a member of preview organization")
			return
		}
	}
	exp, _ := time.Parse(time.RFC3339, sess.ExpiresAt)
	http.SetCookie(w, &http.Cookie{
		Name:     previewCookieName,
		Value:    s.tickets.signCookie(sess.ID),
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
	next := r.URL.Query().Get("next")
	if next == "" || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.Contains(next, "\\") || strings.ContainsAny(next, "\r\n") {
		next = "/"
	}
	http.Redirect(w, r, next, http.StatusFound)
}
