package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"engine/api"
	"engine/caddy"
	"engine/config"
	"engine/core"
	"engine/crypto"
	"engine/docker"
)

func TestNetworkIsolationAndEdgeAttachment(t *testing.T) {
	if docker.OrgNetwork("org-a") == docker.OrgNetwork("org-b") {
		t.Fatal("distinct orgs must have distinct networks")
	}
	if docker.OrgNetwork("org-a") != "lightr_net_org-a" {
		t.Fatalf("unexpected org network name: %q", docker.OrgNetwork("org-a"))
	}

	appNets := docker.ServiceExtraNetworks("app", []string{"custom-net"})
	if !slices.Contains(appNets, docker.EdgeNetwork) {
		t.Fatalf("expected app workload to attach %q, got %v", docker.EdgeNetwork, appNets)
	}
	if !slices.Contains(appNets, "custom-net") {
		t.Fatalf("expected custom network preserved, got %v", appNets)
	}

	dbNets := docker.ServiceExtraNetworks("database", []string{docker.EdgeNetwork, "custom-net"})
	if slices.Contains(dbNets, docker.EdgeNetwork) {
		t.Fatalf("database MUST NOT attach %q, got %v", docker.EdgeNetwork, dbNets)
	}
}

func TestManagedExternalDBPortPool(t *testing.T) {
	used := map[int]string{
		20000: "db-a",
		20001: "db-b",
	}
	port, err := docker.AllocateExternalDBPort(used, func(int) bool { return true })
	if err != nil {
		t.Fatalf("unexpected allocation error: %v", err)
	}
	if port != 20002 {
		t.Fatalf("want first free port 20002, got %d", port)
	}

	// Reject reserved system ports
	for _, sysPort := range []int{22, 80, 443, 2019, 9090} {
		if err := docker.ValidateExternalDBPort(sysPort, used, "db-c"); err == nil {
			t.Fatalf("expected system port %d to be rejected", sysPort)
		}
	}

	// Reject collision with another DB
	if err := docker.ValidateExternalDBPort(20000, used, "db-c"); err == nil {
		t.Fatal("expected allocated port 20000 to be rejected for different DB")
	}

	// Reject out-of-range
	if err := docker.ValidateExternalDBPort(80, used, "db-c"); err == nil {
		t.Fatal("expected port < 1024 to be rejected")
	}
}

func TestDBMinimalCapsAndPG19VolumePath(t *testing.T) {
	required := []string{"CHOWN", "DAC_OVERRIDE", "FOWNER", "SETGID", "SETUID", "SETPCAP"}
	for _, capName := range required {
		if !slices.Contains(docker.DBMinimalCaps, capName) {
			t.Fatalf("DBMinimalCaps missing required cap %q: %v", capName, docker.DBMinimalCaps)
		}
	}
	for _, capName := range []string{"CHOWN", "SETGID", "SETUID", "SETPCAP", "NET_BIND_SERVICE"} {
		if !slices.Contains(docker.AppMinimalCaps, capName) {
			t.Fatalf("AppMinimalCaps missing required cap %q: %v", capName, docker.AppMinimalCaps)
		}
	}
	for _, forbidden := range []string{"NET_RAW", "SYS_ADMIN", "SYS_PTRACE", "ALL"} {
		if slices.Contains(docker.DBMinimalCaps, forbidden) {
			t.Fatalf("DBMinimalCaps must not include %q", forbidden)
		}
		if slices.Contains(docker.AppMinimalCaps, forbidden) {
			t.Fatalf("AppMinimalCaps must not include %q", forbidden)
		}
	}
	if got := docker.DBVolumePath("postgres", "19"); got != "/var/lib/postgresql" {
		t.Fatalf("postgres 19 volume path: want /var/lib/postgresql, got %q", got)
	}
	if got := docker.DBVolumePath("postgres", "17"); got != "/var/lib/postgresql/data" {
		t.Fatalf("postgres 17 volume path: want /var/lib/postgresql/data, got %q", got)
	}
}

func TestMapContainerStateHonestReporting(t *testing.T) {
	st, det := docker.MapContainerState(false, true, false, "restarting", 2, 1)
	if st != "restarting" || !strings.Contains(det, "exit=1") {
		t.Fatalf("want restarting with exit=1, got %q (%q)", st, det)
	}

	st, _ = docker.MapContainerState(false, false, false, "exited", 4, 1)
	if st != "crashloop" {
		t.Fatalf("want crashloop for exit=1 restarts=4, got %q", st)
	}

	st, _ = docker.MapContainerState(false, false, true, "exited", 1, 137)
	if st != "crashloop" {
		t.Fatalf("want crashloop for OOMKilled, got %q", st)
	}

	st, _ = docker.MapContainerState(true, false, false, "running", 0, 0)
	if st != "running" {
		t.Fatalf("want running, got %q", st)
	}

	st, _ = docker.MapContainerState(false, false, false, "exited", 0, 0)
	if st != "stopped" {
		t.Fatalf("want stopped, got %q", st)
	}
}

func TestSplitDockerTimestamp(t *testing.T) {
	ts, msg := docker.SplitDockerTimestamp("2026-12-27T18:20:01.123456789Z chmod: '/run/postgresql': Operation not permitted")
	if ts != "2026-12-27T18:20:01.123Z" {
		t.Fatalf("unexpected ts: %q", ts)
	}
	if msg != "chmod: '/run/postgresql': Operation not permitted" {
		t.Fatalf("unexpected msg: %q", msg)
	}

	ts2, msg2 := docker.SplitDockerTimestamp("plain message without timestamp")
	if ts2 == "" || msg2 != "plain message without timestamp" {
		t.Fatalf("plain line altered: ts=%q msg=%q", ts2, msg2)
	}
}

func TestCaddyTLSAutoHTTPSAndWildcardError(t *testing.T) {
	cfg, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		APIHostname: "api.example.com",
		APIAddr:     "127.0.0.1:9090",
		ACMEEmail:   "ops@example.com",
		Domains: []core.Domain{
			{ID: "d1", Hostname: "app.example.com", TLSMode: "auto", Kind: "prod"},
		},
		Upstreams: map[string]string{"d1": "172.18.0.5:3000"},
	})
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	apps := cfg["apps"].(map[string]any)
	httpApp := apps["http"].(map[string]any)
	srv := httpApp["servers"].(map[string]any)["lightr_edge"].(map[string]any)
	autoHTTPS := srv["automatic_https"].(map[string]any)
	if autoHTTPS["disable"] != false {
		t.Fatalf("automatic_https.disable must be false, got %v", autoHTTPS)
	}
	tlsApp, ok := apps["tls"].(map[string]any)
	if !ok {
		t.Fatal("expected apps.tls automation section to be emitted")
	}
	automation := tlsApp["automation"].(map[string]any)
	policies := automation["policies"].([]map[string]any)
	if len(policies) == 0 {
		t.Fatal("expected ACME automation policy")
	}

	// Verify actionable error when dns01 wildcard lacks cloudflare module.
	_, err = caddy.Compile(caddy.Options{
		AdminListen:      "127.0.0.1:2019",
		ACMEEmail:        "ops@example.com",
		HasCloudflareDNS: false,
		Domains: []core.Domain{
			{ID: "d2", Hostname: "*.preview.example.com", TLSMode: "dns01", Kind: "prod"},
		},
	})
	if err == nil || !strings.Contains(err.Error(), "dns.providers.cloudflare") {
		t.Fatalf("expected actionable cloudflare module error, got: %v", err)
	}
}

func TestHTTPAccessRuleCompilationAndExecResolution(t *testing.T) {
	// Basic auth
	ba, err := caddy.CompileRule("basic_auth", `{"accounts":[{"username":"admin","password":"secret"}]}`, false)
	if err != nil || len(ba) != 1 || ba[0]["handler"] != "authentication" {
		t.Fatalf("basic_auth compile failed: %v %v", ba, err)
	}
	// IP allow/deny
	ipf, err := caddy.CompileRule("ip_filter", `{"mode":"allow","ranges":["203.0.113.0/24"]}`, false)
	if err != nil || len(ipf) != 1 || ipf[0]["handler"] != "subroute" {
		t.Fatalf("ip_filter compile failed: %v %v", ipf, err)
	}
	// Redirect
	red, err := caddy.CompileRule("redirect", `{"location":"https://example.com","status_code":301}`, false)
	if err != nil || len(red) != 1 {
		t.Fatalf("redirect compile failed: %v %v", red, err)
	}
	// Response header
	hdr, err := caddy.CompileRule("header", `{"response_set":{"X-Frame-Options":"DENY"}}`, false)
	if err != nil || len(hdr) != 1 {
		t.Fatalf("header compile failed: %v %v", hdr, err)
	}

	// Shell exec command prefers bash with sh fallback
	shCmd := docker.DefaultShellCmd()
	if len(shCmd) != 3 || !strings.Contains(shCmd[2], "bash") || !strings.Contains(shCmd[2], "exec sh") {
		t.Fatalf("unexpected DefaultShellCmd: %v", shCmd)
	}

	// DB console CLI resolution keeps passwords out of argv
	dbCmd, dbEnv, err := docker.DBConsoleCmd("postgres", "app", "mydb", "pw123")
	if err != nil || len(dbCmd) == 0 || dbCmd[0] != "psql" {
		t.Fatalf("unexpected DBConsoleCmd for postgres: %v %v", dbCmd, err)
	}
	if !slices.Contains(dbEnv, "PGPASSWORD=pw123") {
		t.Fatalf("missing PGPASSWORD env: %v", dbEnv)
	}
	for _, arg := range dbCmd {
		if strings.Contains(arg, "pw123") {
			t.Fatalf("password leaked in argv: %v", dbCmd)
		}
	}
}

func TestOrgScopedProjectsWithoutFolderLayer(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	// Verify projects table is dropped by 004_org_scoped_resources.sql.
	var cnt int
	_ = db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='projects'`).Scan(&cnt)
	if cnt != 0 {
		t.Fatalf("expected projects table to be dropped, found %d", cnt)
	}

	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	rawKey, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: "root", Hash: crypto.HashToken(rawKey), Name: "root", Scope: "owner"})
	_ = db.CreateOrg(ctx, &core.Org{ID: "orgA", Name: "Org A", Slug: "org-a"})
	_ = db.CreateOrg(ctx, &core.Org{ID: "orgB", Name: "Org B", Slug: "org-b"})

	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir}, DB: db, Cipher: cipher})
	h := srv.Handler()

	// Old folder /v1/projects route must return 404.
	oldRec := httptest.NewRecorder()
	oldReq := httptest.NewRequest(http.MethodGet, "/v1/projects", nil)
	oldReq.Header.Set("Authorization", "Bearer "+rawKey)
	h.ServeHTTP(oldRec, oldReq)
	if oldRec.Code != http.StatusNotFound {
		t.Fatalf("expected /v1/projects removed (404), got %d", oldRec.Code)
	}

	// Create an app (Project) directly under orgA with zero project_id.
	appRec := httptest.NewRecorder()
	appReq := httptest.NewRequest(http.MethodPost, "/v1/services", bytes.NewBufferString(`{"org_id":"orgA","kind":"app","engine":"auto","name":"web-a"}`))
	appReq.Header.Set("Authorization", "Bearer "+rawKey)
	appReq.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(appRec, appReq)
	if appRec.Code != http.StatusCreated {
		t.Fatalf("create org-scoped app failed: %d %s", appRec.Code, appRec.Body.String())
	}
	var appDTO api.ServiceDTO
	_ = json.Unmarshal(appRec.Body.Bytes(), &appDTO)
	if appDTO.OrgID != "orgA" {
		t.Fatalf("expected org_id=orgA, got %q", appDTO.OrgID)
	}

	// List services strictly scoped by org_id.
	listARec := httptest.NewRecorder()
	listAReq := httptest.NewRequest(http.MethodGet, "/v1/services?org_id=orgA", nil)
	listAReq.Header.Set("Authorization", "Bearer "+rawKey)
	h.ServeHTTP(listARec, listAReq)
	if !strings.Contains(listARec.Body.String(), "web-a") {
		t.Fatalf("orgA listing missing web-a: %s", listARec.Body.String())
	}
	listBRec := httptest.NewRecorder()
	listBReq := httptest.NewRequest(http.MethodGet, "/v1/services?org_id=orgB", nil)
	listBReq.Header.Set("Authorization", "Bearer "+rawKey)
	h.ServeHTTP(listBRec, listBReq)
	if strings.Contains(listBRec.Body.String(), "web-a") {
		t.Fatalf("orgB listing leaked orgA app web-a: %s", listBRec.Body.String())
	}
}
