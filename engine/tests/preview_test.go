package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"engine/caddy"
	"engine/core"
	"engine/crypto"
)

var (
	strictSixCharPreviewRe = regexp.MustCompile(`^[a-z0-9]{6}\.pre\.example\.com$`)
	strictSixCharDBRe      = regexp.MustCompile(`^[a-z0-9]{6}\.db\.example\.com$`)
)

func TestPreviewAutoAssignReconcileAndProdSeparation(t *testing.T) {
	srv, db, _, _, _ := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	uid, _ := crypto.NewID()
	oid, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: oid, Name: "Acme", Slug: "acme"})
	_ = db.CreateUser(ctx, &core.User{
		ID: uid, Email: "owner@example.com", Username: "owner", Name: "Owner",
		PasswordHash: "unused", Role: "owner", PasswordEnabled: true,
	})
	_ = db.CreateMember(ctx, &core.Member{OrgID: oid, UserID: uid, Role: "owner"})
	sid, _ := crypto.NewID()
	sessTok, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{
		ID: sid, UserID: uid, TokenHash: crypto.HashToken(sessTok),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})

	// 1. Seed existing app with a production custom domain BEFORE wildcard preview is configured.
	existingID, _ := crypto.NewID()
	if err := db.CreateService(ctx, &core.Service{
		ID: existingID, OrgID: oid, NodeID: core.LocalNodeID, Kind: "app",
		Engine: "auto", Name: "legacy-app", Environment: "production",
		State: "running", Port: 3000, AutoPort: true,
	}); err != nil {
		t.Fatalf("create existing app: %v", err)
	}
	prodDomID, _ := crypto.NewID()
	if err := db.CreateDomain(ctx, &core.Domain{
		ID: prodDomID, ServiceID: existingID, Hostname: "legacy.acme.com",
		Kind: "prod", Port: 3000, HTTPS: true, DNSStatus: "verified",
	}); err != nil {
		t.Fatalf("create prod domain: %v", err)
	}

	// Verify /internal/caddy/ask rejects production custom domain.
	askReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=legacy.acme.com", nil)
	askReq.RemoteAddr = "127.0.0.1:45678"
	askRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(askRec, askReq)
	if askRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 from /internal/caddy/ask for prod domain, got %d", askRec.Code)
	}

	// 2. Save wildcard preview domain — reconciles existing app automatically with strictly 6-char prefix.
	body := `{"wildcard_domain":"*.pre.example.com","verified":true}`
	req := httptest.NewRequest(http.MethodPut, "/v1/preview/domain", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+sessTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/preview/domain expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var setResp struct {
		AssignedPreviews int `json:"assigned_previews"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &setResp)
	if setResp.AssignedPreviews != 1 {
		t.Fatalf("expected 1 auto-assigned preview on wildcard save, got %d (%s)", setResp.AssignedPreviews, rec.Body.String())
	}

	doms, err := db.ListDomains(ctx, existingID)
	if err != nil {
		t.Fatalf("list domains: %v", err)
	}
	var gotProd, gotPreview string
	for _, d := range doms {
		if d.Kind == "prod" {
			gotProd = d.Hostname
		} else if d.Kind == "preview" {
			gotPreview = d.Hostname
		}
	}
	if gotProd != "legacy.acme.com" {
		t.Fatalf("production domain altered: %q", gotProd)
	}
	if !strictSixCharPreviewRe.MatchString(gotPreview) {
		t.Fatalf("expected strictly 6-char preview domain under pre.example.com, got %q", gotPreview)
	}

	// Verify /internal/caddy/ask approves the 6-char preview domain.
	askReq = httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain="+url.QueryEscape(gotPreview), nil)
	askReq.RemoteAddr = "127.0.0.1:45679"
	askRec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(askRec, askReq)
	if askRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /internal/caddy/ask for %s, got %d (%s)", gotPreview, askRec.Code, askRec.Body.String())
	}

	// 3. Auto-rotation on new build generates a fresh 6-char preview hostname and retires the old one.
	existingSvc, _ := db.GetService(ctx, existingID)
	rotated, err := caddy.RotatePreviewDomain(ctx, db, existingSvc)
	if err != nil || rotated == nil {
		t.Fatalf("RotatePreviewDomain failed: %v", err)
	}
	if !strictSixCharPreviewRe.MatchString(rotated.Hostname) || rotated.Hostname == gotPreview {
		t.Fatalf("expected fresh 6-char preview hostname != %q, got %q", gotPreview, rotated.Hostname)
	}
	askOld := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain="+url.QueryEscape(gotPreview), nil)
	askOld.RemoteAddr = "127.0.0.1:45680"
	askOldRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(askOldRec, askOld)
	if askOldRec.Code != http.StatusForbidden {
		t.Fatalf("expected retired preview domain %q to be revoked (403), got %d", gotPreview, askOldRec.Code)
	}

	// 4. Create brand new app via POST /v1/services -> strictly 6-char preview URL.
	createBody, _ := json.Marshal(map[string]any{
		"org_id":      oid,
		"kind":        "app",
		"name":        "new-web",
		"engine":      "auto",
		"auto_deploy": false,
	})
	req = httptest.NewRequest(http.MethodPost, "/v1/services", bytes.NewReader(createBody))
	req.Header.Set("Authorization", "Bearer "+sessTok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /v1/services expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var created struct {
		Service struct {
			ID string `json:"id"`
		} `json:"service"`
		Domain *core.Domain `json:"domain"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	if created.Domain == nil || created.Domain.Kind != "preview" || !strictSixCharPreviewRe.MatchString(created.Domain.Hostname) {
		t.Fatalf("expected strictly 6-char preview domain on create, got %+v", created.Domain)
	}

	// 5. Even when legacy magic_base_domain is set, POST magicdomain stays kind="preview" 6-char.
	_, _ = db.SetSetting(ctx, "magic_base_domain", "legacy-magic.example.com")
	req = httptest.NewRequest(http.MethodPost, "/v1/services/"+created.Service.ID+"/magicdomain", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST magicdomain expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var extraDom core.Domain
	_ = json.Unmarshal(rec.Body.Bytes(), &extraDom)
	if extraDom.Kind != "preview" || !strictSixCharPreviewRe.MatchString(extraDom.Hostname) {
		t.Fatalf("expected kind=preview strictly 6-char domain, got %+v", extraDom)
	}

	// 6. GET /v1/domains?service_id=... reconciles missing preview on an existing app.
	bareID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{
		ID: bareID, OrgID: oid, NodeID: core.LocalNodeID, Kind: "app",
		Engine: "auto", Name: "bare-app", Environment: "production", State: "stopped", Port: 8080,
	})
	req = httptest.NewRequest(http.MethodGet, "/v1/domains?service_id="+bareID, nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/domains expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var domList struct {
		Domains []core.Domain `json:"domains"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &domList)
	if len(domList.Domains) != 1 || domList.Domains[0].Kind != "preview" || !strictSixCharPreviewRe.MatchString(domList.Domains[0].Hostname) {
		t.Fatalf("expected GET /v1/domains to assign 6-char preview domain, got %+v", domList.Domains)
	}

	// 7. ReconcileAutoPreviewDomains is idempotent.
	assigned, err := caddy.ReconcileAutoPreviewDomains(ctx, db)
	if err != nil || assigned != 0 {
		t.Fatalf("expected idempotent 0 newly assigned previews, got %d err=%v", assigned, err)
	}
}

func TestPreviewForwardAuthHandshakeAndNoIndex(t *testing.T) {
	srv, db, _, _, _ := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	oid1, _ := crypto.NewID()
	oid2, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: oid1, Name: "Org1", Slug: "org1"})
	_ = db.CreateOrg(ctx, &core.Org{ID: oid2, Name: "Org2", Slug: "org2"})

	u1, _ := crypto.NewID()
	u2, _ := crypto.NewID()
	_ = db.CreateUser(ctx, &core.User{ID: u1, Email: "u1@example.com", Username: "u1", Name: "U1", PasswordHash: "x", Role: "member", PasswordEnabled: true})
	_ = db.CreateUser(ctx, &core.User{ID: u2, Email: "u2@example.com", Username: "u2", Name: "U2", PasswordHash: "x", Role: "member", PasswordEnabled: true})
	_ = db.CreateMember(ctx, &core.Member{OrgID: oid1, UserID: u1, Role: "admin"})
	_ = db.CreateMember(ctx, &core.Member{OrgID: oid2, UserID: u2, Role: "admin"})

	s1, _ := crypto.NewID()
	t1, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{ID: s1, UserID: u1, TokenHash: crypto.HashToken(t1), ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339)})
	s2, _ := crypto.NewID()
	t2, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{ID: s2, UserID: u2, TokenHash: crypto.HashToken(t2), ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339)})

	appID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: appID, OrgID: oid1, NodeID: core.LocalNodeID, Kind: "app", Engine: "auto", Name: "priv-app", State: "running", Port: 3000})
	pvHost := "a1b2c3.pre.example.com"
	pvDomID, _ := crypto.NewID()
	pvDom := &core.Domain{ID: pvDomID, ServiceID: appID, Hostname: pvHost, Kind: "preview", Port: 3000, HTTPS: true, DNSStatus: "verified"}
	_ = db.CreateDomain(ctx, pvDom)

	// 1. Unauthenticated non-browser bot receives 401 + X-Robots-Tag.
	req := httptest.NewRequest(http.MethodGet, "/internal/caddy/preview-auth", nil)
	req.RemoteAddr = "127.0.0.1:40001"
	req.Header.Set("X-Forwarded-Host", pvHost)
	req.Header.Set("X-Forwarded-Uri", "/secret")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("expected 401 + noindex for bot, got %d hdr=%q", rec.Code, rec.Header().Get("X-Robots-Tag"))
	}

	// 2. Unauthenticated browser redirects to panel handoff + X-Robots-Tag.
	req = httptest.NewRequest(http.MethodGet, "/internal/caddy/preview-auth", nil)
	req.RemoteAddr = "127.0.0.1:40002"
	req.Header.Set("Accept", "text/html")
	req.Header.Set("X-Forwarded-Host", pvHost)
	req.Header.Set("X-Forwarded-Uri", "/app")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/v1/preview/handoff") || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("expected 302 handoff + noindex, got %d loc=%q hdr=%q", rec.Code, rec.Header().Get("Location"), rec.Header().Get("X-Robots-Tag"))
	}

	// 3. Other-org user is denied (403).
	req = httptest.NewRequest(http.MethodGet, "/internal/caddy/preview-auth", nil)
	req.RemoteAddr = "127.0.0.1:40003"
	req.Header.Set("Authorization", "Bearer "+t2)
	req.Header.Set("X-Forwarded-Host", pvHost)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for cross-org user, got %d", rec.Code)
	}

	// 4. Open-redirect target blocked (403) on /v1/preview/handoff.
	req = httptest.NewRequest(http.MethodGet, "/v1/preview/handoff?redirect="+url.QueryEscape("https://evil.example.com/phish"), nil)
	req.Header.Set("Authorization", "Bearer "+t1)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for open redirect target, got %d", rec.Code)
	}

	// 5. Owning-org user completes signed cross-domain handshake -> /__lightr_preview_cb -> cookie -> 200.
	req = httptest.NewRequest(http.MethodGet, "/v1/preview/handoff?redirect="+url.QueryEscape("https://"+pvHost+"/dash"), nil)
	req.Header.Set("Authorization", "Bearer "+t1)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusFound || !strings.Contains(rec.Header().Get("Location"), "/__lightr_preview_cb?token=") {
		t.Fatalf("expected signed callback redirect, got %d loc=%q", rec.Code, rec.Header().Get("Location"))
	}
	cbURL, _ := url.Parse(rec.Header().Get("Location"))
	cbReq := httptest.NewRequest(http.MethodGet, cbURL.RequestURI(), nil)
	cbReq.Host = pvHost
	cbRec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound || len(cbRec.Result().Cookies()) == 0 {
		t.Fatalf("expected callback to set scoped preview cookie, got %d", cbRec.Code)
	}
	pvCookie := cbRec.Result().Cookies()[0]
	if !pvCookie.HttpOnly || !pvCookie.Secure || !strings.Contains(cbRec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("unexpected cookie/header: %+v hdr=%q", pvCookie, cbRec.Header().Get("X-Robots-Tag"))
	}

	// Authenticated preview-auth with scoped cookie returns 200.
	req = httptest.NewRequest(http.MethodGet, "/internal/caddy/preview-auth", nil)
	req.RemoteAddr = "127.0.0.1:40004"
	req.Header.Set("X-Forwarded-Host", pvHost)
	req.AddCookie(pvCookie)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("X-Robots-Tag"), "noindex") {
		t.Fatalf("expected 200 for authorized preview cookie, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 6. Verify Caddy compilation includes /robots.txt Disallow: /, X-Robots-Tag, /__lightr_preview_cb, and /internal/caddy/preview-auth.
	compiled, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		APIHostname: "panel.example.com",
		APIAddr:     "127.0.0.1:9090",
		Domains:     []core.Domain{*pvDom},
		Upstreams:   map[string]string{pvDom.ID: "172.18.0.2:3000"},
	})
	if err != nil {
		t.Fatalf("caddy.Compile: %v", err)
	}
	raw, _ := json.Marshal(compiled)
	s := string(raw)
	for _, want := range []string{"/robots.txt", "Disallow: /", "X-Robots-Tag", "noindex, nofollow, noarchive, nosnippet", "/__lightr_preview_cb", "/internal/caddy/preview-auth"} {
		if !strings.Contains(s, want) {
			t.Fatalf("compiled preview caddy config missing %q: %s", want, s)
		}
	}
}

func TestDefaultDatabaseDomainStrictSeparationAndLifecycle(t *testing.T) {
	srv, db, _, _, _ := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	oid, _ := crypto.NewID()
	uid, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: oid, Name: "DBOrg", Slug: "dborg"})
	_ = db.CreateUser(ctx, &core.User{ID: uid, Email: "dbowner@example.com", Username: "dbowner", Name: "DBOwner", PasswordHash: "x", Role: "owner", PasswordEnabled: true})
	_ = db.CreateMember(ctx, &core.Member{OrgID: oid, UserID: uid, Role: "owner"})
	sid, _ := crypto.NewID()
	tok, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{ID: sid, UserID: uid, TokenHash: crypto.HashToken(tok), ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339)})

	// Configure ONLY the Preview wildcard domain (NO Default Database Domain yet).
	_, _ = db.SetSetting(ctx, "preview_wildcard_domain", "pre.example.com")
	_, _ = db.SetSetting(ctx, "preview_wildcard_verified", "true")

	dbID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{
		ID: dbID, OrgID: oid, NodeID: core.LocalNodeID, Kind: "database",
		Engine: "postgres", Name: "prod-pg", State: "running", Port: 5432,
		SpecJSON: `{"version":"19","username":"postgres","db_name":"app"}`,
	})

	// 1. Enabling external access MUST fail (never fall back to *.pre.example.com!).
	req := httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/access", strings.NewReader(`{"expose_external":true}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Default Database Domain") {
		t.Fatalf("expected 400 refusing preview fallback for DB, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Configure dedicated Default Database Wildcard Domain (*.db.example.com).
	putBody, _ := json.Marshal(map[string]any{"org_id": oid, "wildcard_domain": "*.db.example.com", "verified": true})
	req = httptest.NewRequest(http.MethodPut, "/v1/domains/database", bytes.NewReader(putBody))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /v1/domains/database expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Enable external access -> assigns permanent strictly 6-char hostname under db.example.com.
	req = httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/access", strings.NewReader(`{"expose_external":true}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PATCH access expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var acc1 struct {
		ExternalDomain string `json:"external_domain"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc1)
	if !strictSixCharDBRe.MatchString(acc1.ExternalDomain) {
		t.Fatalf("expected strictly 6-char DB domain under db.example.com, got %q", acc1.ExternalDomain)
	}

	// 4. Re-saving access keeps the exact same permanent hostname (never auto-rotates).
	req = httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/access", strings.NewReader(`{"expose_external":true}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var acc2 struct {
		ExternalDomain string `json:"external_domain"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &acc2)
	if acc2.ExternalDomain != acc1.ExternalDomain {
		t.Fatalf("DB hostname mutated unexpectedly: %q -> %q", acc1.ExternalDomain, acc2.ExternalDomain)
	}

	// 5. Edit subdomain prefix.
	req = httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/database-domain", strings.NewReader(`{"action":"edit_prefix","prefix":"cust1"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "cust1.db.example.com") {
		t.Fatalf("edit_prefix failed: %d (%s)", rec.Code, rec.Body.String())
	}

	// 6. Regenerate new random 6-char prefix.
	req = httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/database-domain", strings.NewReader(`{"action":"regenerate"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	var regResp struct {
		Domain core.Domain `json:"domain"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &regResp)
	if rec.Code != http.StatusOK || !strictSixCharDBRe.MatchString(regResp.Domain.Hostname) {
		t.Fatalf("regenerate failed: %d (%s)", rec.Code, rec.Body.String())
	}

	// 7. Replace with custom domain.
	req = httptest.NewRequest(http.MethodPatch, "/v1/services/"+dbID+"/database-domain", strings.NewReader(`{"action":"custom","hostname":"pg.customer.com"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "pg.customer.com") {
		t.Fatalf("custom replace failed: %d (%s)", rec.Code, rec.Body.String())
	}

	// 8. Delete assigned DB hostname immediately disables external access.
	req = httptest.NewRequest(http.MethodDelete, "/v1/services/"+dbID+"/database-domain", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"expose_external":false`) {
		t.Fatalf("delete DB domain failed: %d (%s)", rec.Code, rec.Body.String())
	}
	if doms, _ := db.ListDomains(ctx, dbID); len(doms) != 0 {
		t.Fatalf("expected 0 domains after delete, got %+v", doms)
	}
}

func TestPreviewProxyStripsFrameHeadersAndRewritesLocalhostRedirects(t *testing.T) {
	var leakedAuth, leakedCookie, leakedInternal string
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		leakedAuth = r.Header.Get("Authorization")
		leakedCookie = r.Header.Get("Cookie")
		leakedInternal = r.Header.Get("X-Lightr-Internal")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'")
		if r.URL.Path == "/redirect-local" {
			w.Header().Set("Location", "http://localhost:3000/dashboard?tab=home")
			w.WriteHeader(http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>hello preview</body></html>"))
	}))
	defer upstream.Close()
	upURL, _ := url.Parse(upstream.URL)
	upPort, _ := strconv.Atoi(upURL.Port())

	srv, db, _, _, _ := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	uid, _ := crypto.NewID()
	oid, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: oid, Name: "Acme", Slug: "acme"})
	_ = db.CreateUser(ctx, &core.User{
		ID: uid, Email: "owner2@example.com", Username: "owner2", Name: "Owner2",
		PasswordHash: "unused", Role: "owner", PasswordEnabled: true,
	})
	_ = db.CreateMember(ctx, &core.Member{OrgID: oid, UserID: uid, Role: "owner"})
	sid, _ := crypto.NewID()
	sessTok, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{
		ID: sid, UserID: uid, TokenHash: crypto.HashToken(sessTok),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})

	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{
		ID: svcID, OrgID: oid, NodeID: core.LocalNodeID, Kind: "app",
		Engine: "auto", Name: "proxy-app", Environment: "production",
		State: "running", ContainerID: "c123", ContainerIP: "127.0.0.1", Port: upPort,
	})

	req := httptest.NewRequest(http.MethodGet, "/v1/services/"+svcID+"/preview-proxy/", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	req.Header.Set("Cookie", "lightr_session=secret")
	req.Header.Set("X-Lightr-Internal", "1")
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "hello preview") {
		t.Fatalf("expected 200 HTML from preview-proxy, got %d (%s)", rec.Code, rec.Body.String())
	}
	if leakedAuth != "" || leakedCookie != "" || leakedInternal != "" {
		t.Fatalf("security leak to user container: auth=%q cookie=%q internal=%q", leakedAuth, leakedCookie, leakedInternal)
	}
	if rec.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("expected upstream X-Frame-Options stripped, got %q", rec.Header().Get("X-Frame-Options"))
	}
	if strings.Contains(strings.ToLower(rec.Header().Get("Content-Security-Policy")), "frame-ancestors") {
		t.Fatalf("expected frame-ancestors stripped, got %q", rec.Header().Get("Content-Security-Policy"))
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/services/"+svcID+"/preview-proxy/redirect-local", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	wantLoc := "/api/preview/" + svcID + "/dashboard?tab=home"
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != wantLoc {
		t.Fatalf("expected 302 Location=%q, got %d Location=%q", wantLoc, rec.Code, rec.Header().Get("Location"))
	}
}
