package tests

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engine/api"
	"engine/auth"
	"engine/caddy"
	"engine/config"
	"engine/core"
	"engine/cron"
	"engine/crypto"
	"engine/jobs"
	"engine/system"
)

func newApplianceTestServer(t *testing.T, hostname string) (*api.Server, *core.DB, *config.Config, string, string) {
	t.Helper()
	ctx := context.Background()
	tmp := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(tmp, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	key := make([]byte, 32)
	copy(key, []byte("0123456789abcdef0123456789abcdef"))
	cipher, err := crypto.NewCipher(key)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	cfgPath := filepath.Join(tmp, "config.yaml")
	cfg := &config.Config{
		APIAddr:        "127.0.0.1:9090",
		PanelAddr:      "127.0.0.1:3000",
		InternalSocket: filepath.Join(tmp, "internal.sock"),
		Hostname:       hostname,
		UIOrigin:       "",
		DataDir:        tmp,
	}
	if hostname != "" {
		cfg.UIOrigin = "https://" + hostname
	}
	runner, err := jobs.NewRunner(db, filepath.Join(tmp, "logs"))
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	queue := jobs.NewQueue(runner)
	ce, err := cron.NewEngine(db, cipher, nil, runner, nil, cfgPath, "", filepath.Join(tmp, "backups"))
	if err != nil {
		t.Fatalf("cron new: %v", err)
	}
	ce.Start(ctx)
	t.Cleanup(func() { ce.Stop() })

	srv := api.NewServer(api.Deps{
		Version:    "1.1.2-rc",
		Config:     cfg,
		ConfigPath: cfgPath,
		DB:         db,
		Cipher:     cipher,
		Runner:     runner,
		Queue:      queue,
		Cron:       ce,
	})
	return srv, db, cfg, cfgPath, tmp
}

func TestInternalSocketAuthAndScopedAPIKeys(t *testing.T) {
	srv, db, _, _, _ := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	// Seed owner user + session.
	uid, _ := crypto.NewID()
	pwHash, _ := auth.HashPassword("StrongPassword!12345")
	if err := db.CreateUser(ctx, &core.User{
		ID: uid, Email: "owner@example.com", Username: "owner", Name: "Owner",
		PasswordHash: pwHash, Role: "owner", PasswordEnabled: true,
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	sid, _ := crypto.NewID()
	sessTok, _ := crypto.NewToken()
	if err := db.CreateSession(ctx, &core.Session{
		ID: sid, UserID: uid, TokenHash: crypto.HashToken(sessTok),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("create session: %v", err)
	}

	internal := srv.InternalHandler()

	// Unauthenticated request over internal socket MUST still return 401.
	req := httptest.NewRequest(http.MethodGet, "/v1/orgs", nil)
	rec := httptest.NewRecorder()
	internal.ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without session over internal socket, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Authenticated session over internal socket succeeds without static API_KEY.
	req = httptest.NewRequest(http.MethodGet, "/v1/orgs", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	internal.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with session over internal socket, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Create scoped API key with expiry via session.
	body, _ := json.Marshal(map[string]any{
		"name":            "ci-token",
		"scope":           "viewer",
		"expires_in_days": 30,
	})
	req = httptest.NewRequest(http.MethodPost, "/v1/keys", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+sessTok)
	req.Header.Set("Content-Type", "application/json")
	rec = httptest.NewRecorder()
	internal.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	var created struct {
		Key   core.Key `json:"key"`
		Token string   `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode key: %v", err)
	}
	if created.Token == "" || created.Key.Prefix == "" || created.Key.ExpiresAt == "" {
		t.Fatalf("expected token, prefix, and expires_at on created key: %+v", created)
	}

	// Public /v1/* enforces scope on API key (viewer denied on admin-only /v1/system/info, allowed on /v1/orgs).
	req = httptest.NewRequest(http.MethodGet, "/v1/system/info", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer API key on /v1/system/info, got %d (%s)", rec.Code, rec.Body.String())
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/orgs", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid viewer API key on /v1/orgs, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Force-expire key in SQLite and verify 401 api key expired.
	expired := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if _, err := db.SQL().ExecContext(ctx, `UPDATE keys SET expires_at = ? WHERE id = ?`, expired, created.Key.ID); err != nil {
		t.Fatalf("expire key: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/orgs", nil)
	req.Header.Set("Authorization", "Bearer "+created.Token)
	rec = httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), "expired") {
		t.Fatalf("expected 401 expired, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Revoke key and verify deletion.
	req = httptest.NewRequest(http.MethodDelete, "/v1/keys/"+created.Key.ID, nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	internal.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent && rec.Code != http.StatusOK {
		t.Fatalf("delete key expected 200/204, got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestFirstRunHostnameAndSingleHostnameCaddyCompile(t *testing.T) {
	srv, _, cfg, cfgPath, _ := newApplianceTestServer(t, "")
	if !cfg.NeedsHostnameSetup() {
		t.Fatal("expected NeedsHostnameSetup() == true for empty hostname")
	}

	// Write initial config without hostname (matching install.sh fresh install) and reload via LoadForServe.
	initialYAML := "api_addr: 127.0.0.1:9090\npanel_addr: 127.0.0.1:3000\ndata_dir: " + filepath.Dir(cfgPath) + "\n"
	if err := os.WriteFile(cfgPath, []byte(initialYAML), 0o600); err != nil {
		t.Fatalf("write cfg: %v", err)
	}
	loaded, err := config.LoadForServe(cfgPath)
	if err != nil {
		t.Fatalf("LoadForServe should allow empty hostname: %v", err)
	}
	if !loaded.NeedsHostnameSetup() {
		t.Fatal("loaded config should still need hostname setup")
	}

	// First-run POST /v1/system/hostname sets hostname without auth when unconfigured.
	payload := `{"hostname":"panel.acme.test","skip_dns":true}`
	req := httptest.NewRequest(http.MethodPost, "/v1/system/hostname", strings.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.InternalHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("set hostname expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	if cfg.Hostname != "panel.acme.test" || cfg.UIOrigin != "https://panel.acme.test" {
		t.Fatalf("unexpected cfg after set hostname: %+v", cfg)
	}

	// Single-hostname Caddy compilation routes /v1/* + /health* + /__lightr/callback -> API, /* -> panel.
	compiled, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		APIHostname: "panel.acme.test",
		APIAddr:     "127.0.0.1:9090",
		PanelAddr:   "127.0.0.1:3000",
	})
	if err != nil {
		t.Fatalf("caddy.Compile: %v", err)
	}
	raw, _ := json.Marshal(compiled)
	s := string(raw)
	for _, want := range []string{"/v1/*", "/health", "/healthz", "/__lightr/callback", "127.0.0.1:9090", "127.0.0.1:3000"} {
		if !strings.Contains(s, want) {
			t.Fatalf("compiled caddy config missing %q: %s", want, s)
		}
	}
}

func TestJobsConfigPersistenceAndSchedules(t *testing.T) {
	srv, db, _, _, tmp := newApplianceTestServer(t, "panel.example.com")
	ctx := context.Background()

	uid, _ := crypto.NewID()
	pwHash, _ := auth.HashPassword("StrongPassword!12345")
	_ = db.CreateUser(ctx, &core.User{
		ID: uid, Email: "admin@example.com", Username: "admin", Name: "Admin",
		PasswordHash: pwHash, Role: "owner", PasswordEnabled: true,
	})
	sid, _ := crypto.NewID()
	sessTok, _ := crypto.NewToken()
	_ = db.CreateSession(ctx, &core.Session{
		ID: sid, UserID: uid, TokenHash: crypto.HashToken(sessTok),
		ExpiresAt: time.Now().UTC().Add(time.Hour).Format(time.RFC3339),
	})

	// Update queue config via PUT /v1/jobs/config.
	reqBody := `{"concurrency":3,"timeout_sec":600,"max_retries":2,"backoff_sec":45,"retention_days":7,"max_history":250}`
	req := httptest.NewRequest(http.MethodPut, "/v1/jobs/config", strings.NewReader(reqBody))
	req.Header.Set("Authorization", "Bearer "+sessTok)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	srv.InternalHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("put jobs config expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	var gotCfg jobs.QueueConfig
	if err := json.Unmarshal(rec.Body.Bytes(), &gotCfg); err != nil {
		t.Fatalf("decode jobs config: %v", err)
	}
	if gotCfg.Concurrency != 3 || gotCfg.TimeoutSec != 600 || gotCfg.MaxRetries != 2 || gotCfg.RetentionDays != 7 {
		t.Fatalf("unexpected jobs config: %+v", gotCfg)
	}

	// Create http/prune/reconcile schedules and verify next_run_at returned.
	for _, kind := range []string{"http", "prune", "reconcile"} {
		body, _ := json.Marshal(map[string]any{
			"name":    "sched-" + kind,
			"kind":    kind,
			"cron":    "*/15 * * * *",
			"enabled": true,
			"command": "https://example.com/hook",
		})
		req = httptest.NewRequest(http.MethodPost, "/v1/schedules", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+sessTok)
		req.Header.Set("Content-Type", "application/json")
		rec = httptest.NewRecorder()
		srv.InternalHandler().ServeHTTP(rec, req)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create %s schedule expected 201, got %d (%s)", kind, rec.Code, rec.Body.String())
		}
	}

	req = httptest.NewRequest(http.MethodGet, "/v1/schedules", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	srv.InternalHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("list schedules expected 200, got %d", rec.Code)
	}
	var listResp struct {
		Schedules []map[string]any `json:"schedules"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("decode schedules: %v", err)
	}
	if len(listResp.Schedules) != 3 {
		t.Fatalf("expected 3 schedules, got %d", len(listResp.Schedules))
	}
	for _, s := range listResp.Schedules {
		if nr, _ := s["next_run_at"].(string); nr == "" {
			t.Fatalf("expected non-empty next_run_at for schedule %v", s)
		}
	}

	// Verify job logs endpoint reads JSONL log file cleanly.
	jid, _ := crypto.NewID()
	logPath := filepath.Join(tmp, "logs", jid+".jsonl")
	_ = os.MkdirAll(filepath.Dir(logPath), 0o700)
	_ = os.WriteFile(logPath, []byte(`{"stream":"stdout","line":"build ok"}`+"\n"), 0o600)
	if err := db.CreateJob(ctx, &core.Job{
		ID: jid, Kind: "deploy", Status: core.JobSucceeded, LogPath: logPath,
	}); err != nil {
		t.Fatalf("create job: %v", err)
	}
	req = httptest.NewRequest(http.MethodGet, "/v1/jobs/"+jid+"/logs", nil)
	req.Header.Set("Authorization", "Bearer "+sessTok)
	rec = httptest.NewRecorder()
	srv.InternalHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "build ok") {
		t.Fatalf("expected job logs containing 'build ok', got %d (%s)", rec.Code, rec.Body.String())
	}
}

func TestReleaseManifestAndSHA256Verification(t *testing.T) {
	tmp := t.TempDir()
	bundle := filepath.Join(tmp, "lightr-1.1.2-linux-amd64.tar.gz")
	content := []byte("lightr-release-archive-test-payload")
	if err := os.WriteFile(bundle, content, 0o644); err != nil {
		t.Fatalf("write bundle: %v", err)
	}
	sum := sha256.Sum256(content)
	hexSum := hex.EncodeToString(sum[:])

	manifestRaw, _ := json.Marshal(map[string]any{
		"version":     "1.1.2",
		"channel":     "rc",
		"released_at": "2026-12-28T00:00:00Z",
		"commit":      "abc1234",
		"tarball_url": "https://releases.example.com/1.1.2/lightr-1.1.2-linux-amd64.tar.gz",
		"sha256":      hexSum,
		"size_bytes":  len(content),
	})
	m, err := system.ParseReleaseManifest(manifestRaw)
	if err != nil {
		t.Fatalf("ParseReleaseManifest valid failed: %v", err)
	}
	if m.Channel != "rc" || m.SHA256 != hexSum {
		t.Fatalf("unexpected manifest: %+v", m)
	}
	if err := system.VerifyFileSHA256(bundle, m.SHA256); err != nil {
		t.Fatalf("VerifyFileSHA256 should succeed: %v", err)
	}
	if err := system.VerifyFileSHA256(bundle, strings.Repeat("0", 64)); err == nil {
		t.Fatal("VerifyFileSHA256 should fail on mismatch")
	}

	if _, err := system.ParseReleaseManifest([]byte(`{"version":"1.0.0","channel":"invalid","sha256":"` + hexSum + `"}`)); err == nil {
		t.Fatal("expected invalid channel error")
	}
	if _, err := system.ParseReleaseManifest([]byte(`{"version":"1.0.0","channel":"rc","sha256":"short"}`)); err == nil {
		t.Fatal("expected invalid sha256 error")
	}
}
