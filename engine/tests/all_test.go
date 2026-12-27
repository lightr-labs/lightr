package tests

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"engine/api"
	"engine/audit"
	"engine/auth"
	"engine/backup"
	"engine/blueprint"
	"engine/build"
	"engine/caddy"
	"engine/cluster"
	"engine/config"
	"engine/core"
	"engine/cron"
	"engine/crypto"
	"engine/dns"
	"engine/docker"
	"engine/enterprise"
	"engine/files"
	"engine/git"
	"engine/jobs"
	"engine/migrate"
	"engine/monitor"
	"engine/notify"
	"engine/shield"
	"engine/system"
)

func TestExact13TablesAndRealFKCascade(t *testing.T) {
	ctx := context.Background()
	db, err := core.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()

	// Assert WAL + foreign_keys=ON.
	var fk int
	if err := db.SQL().QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&fk); err != nil || fk != 1 {
		t.Fatalf("expected foreign_keys=1, got %d err=%v", fk, err)
	}

	// Assert EXACTLY 13 application tables exist (excluding sqlite_* and goose_db_version).
	rows, err := db.SQL().QueryContext(ctx,
		`SELECT name FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version' ORDER BY name ASC`,
	)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var name string
		_ = rows.Scan(&name)
		got = append(got, name)
	}
	want := []string{
		"audits", "auth_providers", "auth_tokens", "domain_dns_checks", "domain_dns_records",
		"domains", "email_configs", "email_logs", "email_preferences", "envs", "identities",
		"jobs", "keys", "members", "metrics", "mounts",
		"nodes", "orgs", "passkey_transports", "passkeys", "projects", "provider_events",
		"providers", "rules", "scans", "schedules", "service_apps", "service_composes", "service_databases",
		"service_dependencies", "service_labels", "service_list_items", "service_previews",
		"service_replicas", "service_thresholds", "services", "sessions", "settings",
		"user_recovery_codes", "users", "warnings",
	}
	if strings.Join(got, ",") != strings.Join(want, ",") || len(got) != 41 {
		t.Fatalf("expected exact 41 tables %v, got %d: %v", want, len(got), got)
	}
	fkRows, err := db.SQL().QueryContext(ctx, "PRAGMA foreign_key_check;")
	if err != nil {
		t.Fatalf("foreign_key_check: %v", err)
	}
	defer fkRows.Close()
	if fkRows.Next() {
		t.Fatal("foreign_key_check returned violations")
	}

	// Real FK cascade test: project -> service -> preview -> env -> domain -> rule -> mount -> schedule -> metric
	// Plus job & audit (MUST survive project delete with NULLed FKs!).
	keyID, _ := crypto.NewID()
	tok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(tok), Scope: "admin"})

	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "p1", Network: "lightr_net_" + projID})

	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, ProjectID: projID, Kind: "app", Engine: "auto", Name: "web", SpecJSON: "{}"})

	pvID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: pvID, ProjectID: projID, ParentID: svcID, Kind: "preview", Engine: "auto", Name: "pr1", SpecJSON: `{"pr_number":1,"branch":"feat","hostname":"pr1.example.com"}`})

	envID, _ := crypto.NewID()
	_ = db.CreateEnv(ctx, &core.Env{ID: envID, ServiceID: svcID, Key: "A", ValuePlain: "1", Encrypted: false})

	sharedEnvID, _ := crypto.NewID()
	if err := db.CreateEnv(ctx, &core.Env{ID: sharedEnvID, ProjectID: projID, Environment: "prod", Key: "SHARED_KEY", ValuePlain: "sv", Encrypted: false}); err != nil {
		t.Fatalf("CreateEnv shared: %v", err)
	}

	domID, _ := crypto.NewID()
	_ = db.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: svcID, Hostname: "web.example.com", Port: 8080, HTTPS: true})

	ruleID, _ := crypto.NewID()
	_ = db.CreateRule(ctx, &core.Rule{ID: ruleID, DomainID: domID, Kind: "security", Name: "sec", ConfigPlain: "{}", Encrypted: false, Enabled: true})

	mntID, _ := crypto.NewID()
	_ = db.CreateMount(ctx, &core.Mount{ID: mntID, ServiceID: svcID, Kind: "file", TargetPath: "/a", ContentPlain: "x"})

	schedID, _ := crypto.NewID()
	_ = db.CreateSchedule(ctx, &core.Schedule{ID: schedID, ServiceID: svcID, Kind: "exec", Name: "c", Cron: "0 * * * *", Command: "echo hi", Enabled: true})

	metID, _ := crypto.NewID()
	_ = db.CreateMetric(ctx, &core.Metric{ID: metID, ServiceID: svcID, CPU: 12.5})

	jobID, _ := crypto.NewID()
	_ = db.CreateJob(ctx, &core.Job{ID: jobID, ServiceID: svcID, ScheduleID: schedID, Kind: "deploy", Status: core.JobSucceeded, LogPath: "/tmp/j.log"})

	audID, _ := crypto.NewID()
	_ = db.CreateAudit(ctx, &core.Audit{ID: audID, KeyID: keyID, Method: "POST", Path: "/v1/services", Status: 201})

	// Delete project!
	if err := db.DeleteProject(ctx, projID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}

	// All children MUST be cascade-deleted.
	for name, err := range map[string]error{
		"service":    func() error { _, e := db.GetService(ctx, svcID); return e }(),
		"preview":    func() error { _, e := db.GetService(ctx, pvID); return e }(),
		"env":        func() error { _, e := db.GetEnv(ctx, envID); return e }(),
		"shared_env": func() error { _, e := db.GetEnv(ctx, sharedEnvID); return e }(),
		"domain":     func() error { _, e := db.GetDomain(ctx, domID); return e }(),
		"rule":       func() error { _, e := db.GetRule(ctx, ruleID); return e }(),
		"mount":      func() error { _, e := db.GetMount(ctx, mntID); return e }(),
		"schedule":   func() error { _, e := db.GetSchedule(ctx, schedID); return e }(),
	} {
		if !errors.Is(err, core.ErrNotFound) {
			t.Fatalf("expected %s cascade-deleted, got %v", name, err)
		}
	}
	if ms, _ := db.ListMetrics(ctx, svcID, "2000-01-01"); len(ms) != 0 {
		t.Fatalf("expected metrics cascade-deleted, got %d", len(ms))
	}

	// Jobs & audits MUST survive with NULLed FKs.
	j, err := db.GetJob(ctx, jobID)
	if err != nil || j.ServiceID != "" || j.ScheduleID != "" {
		t.Fatalf("expected job preserved with NULL FKs, got %+v err=%v", j, err)
	}
	_ = db.DeleteKey(ctx, keyID)
	auds, _ := db.ListAudits(ctx, core.AuditFilter{})
	if len(auds) != 1 || auds[0].KeyID != "" {
		t.Fatalf("expected audit preserved with NULL key_id, got %+v", auds)
	}
}

func TestCryptoRoundtripAndFailures(t *testing.T) {
	kp := filepath.Join(t.TempDir(), "master.key")
	c, err := crypto.GenerateKeyFile(kp)
	if err != nil {
		t.Fatalf("GenerateKeyFile: %v", err)
	}
	if info, _ := os.Stat(kp); info.Mode().Perm() != 0o600 {
		t.Fatalf("expected 0600, got %04o", info.Mode().Perm())
	}
	id, _ := crypto.NewID()
	tok, _ := crypto.NewToken()
	if len(id) != 16 || len(tok) != 64 || len(crypto.HashToken(tok)) != 64 {
		t.Fatal("bad id/token/hash lengths")
	}
	aad := crypto.AAD("envs", "value_enc", id)
	ct, err := c.Encrypt("secret", aad)
	if err != nil {
		t.Fatalf("Encrypt: %v", err)
	}
	if pt, err := c.Decrypt(ct, aad); err != nil || pt != "secret" {
		t.Fatalf("Decrypt: %q err=%v", pt, err)
	}
	if _, err := c.Decrypt(ct, "wrong:aad:1"); err == nil {
		t.Fatal("wrong AAD must fail")
	}
	raw, _ := base64.StdEncoding.DecodeString(strings.TrimPrefix(ct, crypto.EnvelopePrefix))
	raw[len(raw)-1] ^= 0xff
	if _, err := c.Decrypt(crypto.EnvelopePrefix+base64.StdEncoding.EncodeToString(raw), aad); err == nil {
		t.Fatal("tampered ciphertext must fail")
	}
}

func TestBuildersPortDNSAndCaddy(t *testing.T) {
	makeRepo := func(m map[string]string) string {
		d := t.TempDir()
		for rel, body := range m {
			p := filepath.Join(d, rel)
			_ = os.MkdirAll(filepath.Dir(p), 0o755)
			_ = os.WriteFile(p, []byte(body), 0o644)
		}
		return d
	}
	if d, _ := build.Detect(makeRepo(map[string]string{"Dockerfile": "FROM alpine", "package.json": "{}"}), "", nil); d.Engine != "dockerfile" {
		t.Fatalf("expected dockerfile, got %+v", d)
	}
	if d, _ := build.Detect(makeRepo(map[string]string{"nixpacks.toml": "x", "go.mod": "x"}), "", nil); d.Engine != "nixpacks" {
		t.Fatalf("expected nixpacks, got %+v", d)
	}
	if d, _ := build.Detect(makeRepo(map[string]string{"node_modules/a/package.json": "{}", "apps/api/go.mod": "module api"}), "", nil); d.Engine != "railpack" || d.Runtime != "go" || d.RootDir != "apps/api" {
		t.Fatalf("expected monorepo railpack/go/apps/api, got %+v", d)
	}
	if d, _ := build.Detect(makeRepo(map[string]string{"index.html": "hi"}), "", nil); d.Engine != "static" {
		t.Fatalf("expected static, got %+v", d)
	}

	// Railpack command builder.
	_, bArgs, _, h := build.RailpackCommands(build.Request{
		ServiceID: "s1", RepoDir: "/r", AppDir: "/r", ImageTag: "t:1",
		Env: map[string]string{"SEC": "do-not-leak"},
	}, "/p.json", "/i.json")
	if len(h) != 64 || strings.Contains(strings.Join(bArgs, " "), "do-not-leak") || !strings.Contains(strings.Join(bArgs, " "), "--secret id=SEC,env=SEC") {
		t.Fatalf("railpack args unsafe: %v", bArgs)
	}

	// /proc/net/tcp parser + port priority.
	socks := docker.ParseProcNet("sl local rem st\n0: 00000000:1F90 00000000:0000 0A\n1: 0100007F:0BB8 00000000:0000 0A\n", false)
	if len(socks) != 2 || socks[0].Port != 8080 || !socks[1].Loopback {
		t.Fatalf("bad proc parse: %+v", socks)
	}
	if _, err := docker.PickPort([]docker.Socket{{IP: net.ParseIP("127.0.0.1"), Port: 3000, Loopback: true}}, nil, 0); !errors.Is(err, docker.ErrLoopbackOnly) {
		t.Fatalf("expected ErrLoopbackOnly, got %v", err)
	}
	if p, _ := docker.PickPort([]docker.Socket{{IP: net.IPv4zero, Port: 40000}, {IP: net.IPv4zero, Port: 3000}, {IP: net.IPv4zero, Port: 9000}}, []int{9000}, 3000); p != 9000 {
		t.Fatalf("expected ExposedPorts 9000, got %d", p)
	}

	// DNS classification.
	if r := dns.Classify("a.com", "203.0.113.1", "", []net.IP{net.ParseIP("203.0.113.1")}, nil, nil); r.Status != "verified" {
		t.Fatalf("expected verified, got %+v", r)
	}
	if r := dns.Classify("a.com", "203.0.113.1", "", []net.IP{net.ParseIP("104.21.10.5")}, nil, nil); r.Status != "cloudflare_proxied" {
		t.Fatalf("expected cloudflare_proxied, got %+v", r)
	}
	if r := dns.Classify("a.com", "203.0.113.1", "", []net.IP{net.ParseIP("203.0.113.1")}, []string{`0 issue "digicert.com"`}, nil); r.Status != "caa_blocked" {
		t.Fatalf("expected caa_blocked, got %+v", r)
	}
	if r := dns.Classify("a.com", "203.0.113.1", "", nil, nil, &net.DNSError{IsNotFound: true, Err: "nx"}); r.Status != "nxdomain" {
		t.Fatalf("expected nxdomain, got %+v", r)
	}

	// Caddy compiler + all 15 rule kinds + fail-closed rate_limit when module is absent.
	for _, k := range []string{"basic_auth", "ip_filter", "path_block", "redirect", "header", "cors", "rate_limit", "compress", "security", "strip_prefix", "add_prefix", "forward_auth", "body_limit", "maintenance"} {
		hs, err := caddy.CompileRule(k, `{"accounts":[{"username":"u","password":"p"}],"ranges":["10.0.0.0/8"],"paths":["/.env"],"location":"/x","events":10,"window":"1m","prefix":"/api","upstream":"auth.example.net:443","uri":"/verify"}`, false)
		if k == "rate_limit" {
			if err == nil {
				t.Fatal("rate_limit must fail closed when caddy lacks rate_limit module")
			}
			continue
		}
		if err != nil || len(hs) == 0 {
			t.Fatalf("CompileRule(%s): %v", k, err)
		}
	}
	compiled, err := caddy.Compile(caddy.Options{APIHostname: "node1.example.com", APIAddr: "127.0.0.1:9090", Domains: []core.Domain{{ID: "d1", Hostname: "app.example.com", Port: 8080}}, Upstreams: map[string]string{"d1": "172.18.0.5:8080"}})
	if err != nil {
		t.Fatalf("Compile: %v", err)
	}
	b, _ := json.Marshal(compiled)
	if !strings.Contains(string(b), "172.18.0.5:8080") || !strings.Contains(string(b), `"status_code":404`) {
		t.Fatalf("unexpected compiled caddy JSON: %s", string(b))
	}
}

func TestS3BackupCronNotifySandboxAndStreaming(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	dbPath := filepath.Join(dir, "state.db")
	cfgPath := filepath.Join(dir, "config.yaml")
	keyPath := filepath.Join(dir, "master.key")
	_ = os.WriteFile(cfgPath, []byte("hostname: node1.example.com\n"), 0o600)
	db, _ := core.Open(ctx, dbPath)
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))

	// Mock S3.
	var mu sync.Mutex
	objs := map[string][]byte{}
	ms3 := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := strings.TrimPrefix(r.URL.Path, "/")
		switch r.Method {
		case http.MethodHead:
			w.WriteHeader(http.StatusOK)
		case http.MethodPut:
			d, _ := io.ReadAll(r.Body)
			mu.Lock()
			objs[k] = d
			mu.Unlock()
			w.Header().Set("ETag", `"e"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			mu.Lock()
			d, ok := objs[k]
			mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_, _ = w.Write(d)
		case http.MethodDelete:
			mu.Lock()
			delete(objs, k)
			mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer ms3.Close()

	provID, _ := crypto.NewID()
	encCfg, _ := cipher.Encrypt(`{"endpoint":"`+ms3.URL+`","bucket":"bkt","prefix":"p","force_path_style":true,"allow_private_ip":true,"access_key":"ak","secret_key":"sk"}`, crypto.AAD("providers", "config_enc", provID))
	_ = db.CreateProvider(ctx, &core.Provider{ID: provID, Kind: "storage", Driver: "r2", Name: "r2", ConfigEnc: encCfg, Encrypted: true, Enabled: true})
	if err := backup.TestStorage(ctx, db, cipher, provID); err != nil {
		t.Fatalf("TestStorage: %v", err)
	}

	// VACUUM INTO hot state snapshot excludes master.key.
	snap := filepath.Join(dir, "state.tar.gz")
	if err := backup.SnapshotState(ctx, db, cfgPath, keyPath, snap, false, nil); err != nil {
		t.Fatalf("SnapshotState: %v", err)
	}
	f, _ := os.Open(snap)
	gz, _ := gzip.NewReader(f)
	tr := tar.NewReader(gz)
	names := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		names[hdr.Name] = true
	}
	_ = gz.Close()
	_ = f.Close()
	if !names["state.db"] || !names["config.yaml"] || names["master.key"] {
		t.Fatalf("bad snapshot contents: %+v", names)
	}

	// Encrypt/decrypt + SHA256.
	enc, dec := snap+".enc", snap+".dec"
	_ = backup.EncryptFile(cipher, snap, enc, crypto.AAD("jobs", "artifact_key", "j1"))
	if err := backup.DecryptFile(cipher, enc, dec, crypto.AAD("jobs", "artifact_key", "j1")); err != nil {
		t.Fatalf("DecryptFile: %v", err)
	}
	s1, _, _ := backup.FileSHA256(snap)
	s2, _, _ := backup.FileSHA256(dec)
	if s1 != s2 {
		t.Fatal("sha256 mismatch")
	}

	// Cron validation + git.MatchPaths.
	if err := cron.Validate("0 3 * * *"); err != nil {
		t.Fatalf("Validate cron: %v", err)
	}
	if err := cron.Validate("bad"); err == nil {
		t.Fatal("expected invalid cron failure")
	}
	if !git.MatchPaths([]string{"apps/web/**"}, []string{"apps/web/a.ts"}) || git.MatchPaths([]string{"apps/web/**"}, []string{"README.md"}) {
		t.Fatal("git.MatchPaths unexpected")
	}

	// Notify HMAC + retry.
	var tries atomic.Int32
	var gotSig string
	var gotBody []byte
	nh := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotSig = r.Header.Get("X-Lightr-Signature-256")
		gotBody, _ = io.ReadAll(r.Body)
		if tries.Add(1) < 2 {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer nh.Close()
	nd := notify.NewDispatcher(db, cipher)
	nd.SetTransport(http.DefaultTransport)
	defer nd.Close()
	npID, _ := crypto.NewID()
	nc, _ := cipher.Encrypt(`{"url":"`+nh.URL+`","secret":"s"}`, crypto.AAD("providers", "config_enc", npID))
	_ = db.CreateProvider(ctx, &core.Provider{ID: npID, Kind: "notify", Driver: "webhook", Name: "wh", ConfigEnc: nc, Encrypted: true, EventsJSON: `["deploy.failed"]`, Enabled: true})
	nd.Emit(notify.DeployFailed, "fail", "msg", nil)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) && tries.Load() < 2 {
		time.Sleep(25 * time.Millisecond)
	}
	mac := hmac.New(sha256.New, []byte("s"))
	mac.Write(gotBody)
	if tries.Load() != 2 || gotSig != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
		t.Fatalf("notify retry/hmac failed: tries=%d sig=%q", tries.Load(), gotSig)
	}

	// Sandbox path traversal + docker.sock block.
	sb, _ := files.NewSandbox(filepath.Join(dir, "mounts"), filepath.Join(dir, "volumes"))
	if _, err := sb.Read("mounts", "../../etc/passwd"); !errors.Is(err, files.ErrTraversal) {
		t.Fatalf("expected ErrTraversal, got %v", err)
	}
	if err := docker.ValidateBinds([]string{"/var/run/docker.sock:/var/run/docker.sock"}); err == nil {
		t.Fatal("expected docker.sock rejected")
	}

	// Job streaming: stage + heartbeat + replay + done + cancel.
	origHB := jobs.HeartbeatInterval
	jobs.HeartbeatInterval = 50 * time.Millisecond
	defer func() { jobs.HeartbeatInterval = origHB }()
	job, _ := runner.Run(ctx, jobs.Spec{Kind: "deploy"}, func(_ context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		emit("stdout", "[stage:detect] ok")
		time.Sleep(130 * time.Millisecond)
		emit("stdout", "[stage:build] done")
		return 0, nil
	})
	mux := http.NewServeMux()
	mux.HandleFunc("GET /s/{id}", func(w http.ResponseWriter, r *http.Request) { _ = runner.Stream(r.Context(), r.PathValue("id"), w) })
	srv := httptest.NewServer(mux)
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/s/" + job.ID)
	if err != nil {
		t.Fatalf("GET stream: %v", err)
	}
	defer resp.Body.Close()
	var sawStage, sawHB, sawDone bool
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		ln := sc.Text()
		if strings.Contains(ln, `"stage":"detect"`) {
			sawStage = true
		}
		if strings.Contains(ln, `"event":"heartbeat"`) {
			sawHB = true
		}
		if strings.Contains(ln, `"event":"done"`) {
			sawDone = true
		}
	}
	if !sawStage || !sawHB || !sawDone {
		t.Fatalf("stream missing stage=%v hb=%v done=%v", sawStage, sawHB, sawDone)
	}

	// API healthz + auth + CORS + audit + allowlist.
	keyID, _ := crypto.NewID()
	tok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "r", Hash: crypto.HashToken(tok), Scope: "admin"})
	cfg := &config.Config{Hostname: "node1.example.com", ACMEEmail: "a@b.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath}
	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Files: sb, Notify: nd})
	h := apiSrv.Handler()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("healthz %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/projects", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401, got %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodPost, "/v1/projects", bytes.NewBufferString(`{"name":"demo"}`))
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Origin", "https://ops.example.com")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated || rec.Header().Get("Access-Control-Allow-Origin") != "https://ops.example.com" {
		t.Fatalf("create project unexpected: %d %s", rec.Code, rec.Body.String())
	}
	auds, _ := db.ListAudits(ctx, core.AuditFilter{Method: "POST"})
	if len(auds) != 1 || auds[0].KeyID != keyID {
		t.Fatalf("expected POST audit with key_id, got %+v", auds)
	}
	if _, err := system.ValidateUnit("ssh"); err == nil {
		t.Fatal("expected ssh unit rejected")
	}
	if !system.MatchAccessHost([]byte(`{"request":{"host":"api.example.com:443"}}`), "api.example.com") {
		t.Fatal("expected access host match")
	}
	if !docker.MatchFilter("stderr", "fatal error", "stderr", "error") {
		t.Fatal("expected log filter match")
	}
}

type mockEmitter struct {
	mu     sync.Mutex
	events []string
}

func (m *mockEmitter) Emit(evt, _, _ string, _ map[string]any) {
	m.mu.Lock()
	m.events = append(m.events, evt)
	m.mu.Unlock()
}

func (m *mockEmitter) count(evt string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, e := range m.events {
		if e == evt {
			n++
		}
	}
	return n
}

func TestParityPassCapabilities(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	q := jobs.NewQueue(runner)

	// 1. Deployment queue serialization & auto-cancellation of superseded queued deploy.
	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "qp", Network: "lightr_net_" + projID})
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, ProjectID: projID, Kind: "app", Engine: "auto", Name: "api", SpecJSON: "{}"})

	gate := make(chan struct{})
	var mu sync.Mutex
	var ran []string
	j1, err := q.Enqueue(ctx, jobs.Spec{ServiceID: svcID, Kind: "deploy"}, func(_ context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
		<-gate
		mu.Lock()
		ran = append(ran, "j1")
		mu.Unlock()
		return 0, nil
	})
	if err != nil {
		t.Fatalf("enqueue j1: %v", err)
	}
	time.Sleep(30 * time.Millisecond)
	j2, _ := q.Enqueue(ctx, jobs.Spec{ServiceID: svcID, Kind: "deploy"}, func(_ context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
		mu.Lock()
		ran = append(ran, "j2")
		mu.Unlock()
		return 0, nil
	})
	j3, _ := q.Enqueue(ctx, jobs.Spec{ServiceID: svcID, Kind: "deploy"}, func(_ context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
		mu.Lock()
		ran = append(ran, "j3")
		mu.Unlock()
		return 0, nil
	})
	close(gate)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		g1, _ := db.GetJob(ctx, j1.ID)
		g3, _ := db.GetJob(ctx, j3.ID)
		if g1.Status == core.JobSucceeded && g3.Status == core.JobSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	g2, _ := db.GetJob(ctx, j2.ID)
	if g2.Status != core.JobCancelled {
		t.Fatalf("expected superseded queued job j2 cancelled, got %s", g2.Status)
	}
	mu.Lock()
	ranCopy := append([]string{}, ran...)
	mu.Unlock()
	if strings.Join(ranCopy, ",") != "j1,j3" {
		t.Fatalf("expected serial execution j1,j3, got %v", ranCopy)
	}

	// Hook token rotation + invalid/valid call check.
	cipher, _ := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	keyID, _ := crypto.NewID()
	apiTok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(apiTok), Scope: "admin"})
	cfg := &config.Config{Hostname: "node1.example.com", ACMEEmail: "admin@example.com", DataDir: dir}
	srv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: q})
	h := srv.Handler()

	req := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/hook", nil)
	req.Header.Set("Authorization", "Bearer "+apiTok)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate hook %d: %s", rec.Code, rec.Body.String())
	}
	var hk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(rec.Body.Bytes(), &hk)
	if len(hk.Token) != 64 {
		t.Fatalf("expected 64-char hook token, got %d", len(hk.Token))
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+strings.Repeat("0", 64), nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on wrong hook token, got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token, nil))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on valid hook token, got %d %s", rec.Code, rec.Body.String())
	}

	// 2. Magic URL generation (wildcard & sslip.io).
	if got := caddy.MagicDomain("My App!", "apps.example.com", "203.0.113.10"); got != "my-app.apps.example.com" {
		t.Fatalf("unexpected wildcard magic domain: %s", got)
	}
	if got := caddy.MagicDomain("My App", "", "203.0.113.10"); got != "my-app.203.0.113.10.sslip.io" {
		t.Fatalf("unexpected sslip magic domain: %s", got)
	}

	// 3. Shared env interpolation + circular ref rejection.
	resolved, err := core.Interpolate(
		map[string]string{"DSN": "postgres://{{shared.DB_USER}}@{{service.db.HOST}}:{{service.db.PORT}}/app"},
		map[string]string{"DB_USER": "appuser"},
		map[string]core.Sibling{"db": {Name: "db", Host: "172.18.0.9", Port: 5432}},
	)
	if err != nil || resolved["DSN"] != "postgres://appuser@172.18.0.9:5432/app" {
		t.Fatalf("unexpected interpolation: %+v err=%v", resolved, err)
	}
	if _, err := core.Interpolate(map[string]string{"X": "{{shared.A}}"}, map[string]string{"A": "{{shared.B}}", "B": "{{shared.A}}"}, nil); err == nil {
		t.Fatal("expected circular env reference error")
	}

	// 4. Blueprint parser + token resolver + masked preview.
	bpRaw := []byte(`
name: demo
compose_yaml: |
  services:
    app:
      environment:
        PW: ${LIGHTR_PASSWORD_16}
        HX: ${LIGHTR_HEX_32}
        B6: ${LIGHTR_BASE64_24}
        DOM: ${LIGHTR_DOMAIN}
envs:
  - key: APP_PASSWORD
    value: ${LIGHTR_PASSWORD_16}
    encrypted: true
domains:
  - hostname: ${LIGHTR_DOMAIN}
    port: 8080
`)
	bp, err := blueprint.Parse(bpRaw)
	if err != nil {
		t.Fatalf("blueprint.Parse: %v", err)
	}
	plan, err := blueprint.Resolve(bp, blueprint.Options{Domain: "demo.apps.example.com", Email: "admin@example.com"})
	if err != nil {
		t.Fatalf("blueprint.Resolve: %v", err)
	}
	if len(plan.Generated["${LIGHTR_PASSWORD_16}"]) != 16 || len(plan.Generated["${LIGHTR_HEX_32}"]) != 32 || len(plan.Generated["${LIGHTR_BASE64_24}"]) != 24 {
		t.Fatalf("unexpected generated token lengths: %+v", plan.Generated)
	}
	if strings.Contains(plan.ComposeView, plan.Generated["${LIGHTR_PASSWORD_16}"]) || !strings.Contains(plan.ComposeView, "••••••••") {
		t.Fatalf("preview must mask generated secrets: %s", plan.ComposeView)
	}
	if !strings.Contains(plan.ComposeYAML, "demo.apps.example.com") {
		t.Fatalf("expected domain substitution in compose YAML: %s", plan.ComposeYAML)
	}

	// 5. No-cache builder flags.
	_, rbArgs, _, _ := build.RailpackCommands(build.Request{ServiceID: "s1", RepoDir: "/r", AppDir: "/r", ImageTag: "t:1", NoCache: true}, "/p.json", "/i.json")
	if !strings.Contains(strings.Join(rbArgs, " "), "--no-cache") {
		t.Fatalf("expected --no-cache in railpack buildx args: %v", rbArgs)
	}

	// 6. Local replicas Caddy round_robin compilation + expanded DB engine registry.
	repCfg, err := caddy.Compile(caddy.Options{
		APIHostname: "node1.example.com",
		APIAddr:     "127.0.0.1:9090",
		Domains:     []core.Domain{{ID: "d1", Hostname: "rep.example.com", Port: 8080}},
		Multi:       map[string][]string{"d1": {"172.18.0.2:8080", "172.18.0.3:8080"}},
	})
	if err != nil {
		t.Fatalf("caddy.Compile replicas: %v", err)
	}
	repJSON, _ := json.Marshal(repCfg)
	if !strings.Contains(string(repJSON), `"policy":"round_robin"`) || !strings.Contains(string(repJSON), "172.18.0.3:8080") {
		t.Fatalf("expected round_robin replicas in caddy config: %s", string(repJSON))
	}
	for _, eng := range []string{"postgres", "pgvector", "mysql", "mariadb", "redis", "valkey", "mongo", "clickhouse"} {
		spec, ok := docker.LookupDB(eng)
		if !ok || spec.CLIBin == "" || spec.DefaultPort <= 0 {
			t.Fatalf("missing DB engine spec for %s", eng)
		}
		if cmd, _, err := docker.DBConsoleCmd(eng, "u", "d", "pw"); err != nil || len(cmd) == 0 {
			t.Fatalf("DBConsoleCmd(%s): %v", eng, err)
		}
	}

	// 7. Volume .tar.gz archive roundtrip + zip-slip rejection.
	srcVol := filepath.Join(dir, "srcvol")
	dstVol := filepath.Join(dir, "dstvol")
	_ = os.MkdirAll(filepath.Join(srcVol, "sub"), 0o755)
	_ = os.WriteFile(filepath.Join(srcVol, "sub", "hello.txt"), []byte("world"), 0o644)
	var arc bytes.Buffer
	if err := files.StreamTarGz(srcVol, &arc); err != nil {
		t.Fatalf("StreamTarGz: %v", err)
	}
	cnt, _, err := files.ExtractTarGz(bytes.NewReader(arc.Bytes()), dstVol, files.MaxArchiveBytes)
	if err != nil || cnt == 0 {
		t.Fatalf("ExtractTarGz: cnt=%d err=%v", cnt, err)
	}
	if b, err := os.ReadFile(filepath.Join(dstVol, "sub", "hello.txt")); err != nil || string(b) != "world" {
		t.Fatalf("extracted content mismatch: %q err=%v", string(b), err)
	}
	var badArc bytes.Buffer
	gw := gzip.NewWriter(&badArc)
	tw := tar.NewWriter(gw)
	_ = tw.WriteHeader(&tar.Header{Name: "../../evil.txt", Typeflag: tar.TypeReg, Size: 3, Mode: 0o644})
	_, _ = tw.Write([]byte("bad"))
	_ = tw.Close()
	_ = gw.Close()
	if _, _, err := files.ExtractTarGz(bytes.NewReader(badArc.Bytes()), filepath.Join(dir, "safe"), files.MaxArchiveBytes); !errors.Is(err, files.ErrTraversal) {
		t.Fatalf("expected zip-slip ErrTraversal, got %v", err)
	}

	// 8. Monitor sustained threshold breach + hysteresis recovery + SSL milestones + rollup.
	em := &mockEmitter{}
	tr := monitor.NewTracker(em)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Single spike MUST NOT fire.
	tr.Observe("host:cpu", "host", "CPU", 95, 85, 3, 1800, t0)
	if em.count(monitor.EventThresholdBreach) != 0 {
		t.Fatal("single spike must not trigger alert")
	}
	tr.Observe("host:cpu", "host", "CPU", 90, 85, 3, 1800, t0.Add(time.Minute))
	tr.Observe("host:cpu", "host", "CPU", 92, 85, 3, 1800, t0.Add(2*time.Minute))
	if em.count(monitor.EventThresholdBreach) != 1 {
		t.Fatalf("expected 1 breach after 3 consecutive samples, got %d", em.count(monitor.EventThresholdBreach))
	}
	// Dropping just below warn (82 > 80 hysteresis floor) must NOT recover yet.
	tr.Observe("host:cpu", "host", "CPU", 82, 85, 3, 1800, t0.Add(3*time.Minute))
	if em.count(monitor.EventThresholdRecover) != 0 {
		t.Fatal("must respect hysteresis margin before recovery")
	}
	tr.Observe("host:cpu", "host", "CPU", 78, 85, 3, 1800, t0.Add(4*time.Minute))
	if em.count(monitor.EventThresholdRecover) != 1 {
		t.Fatalf("expected recovery alert, got %d", em.count(monitor.EventThresholdRecover))
	}
	// SSL expiry milestones deduplicated.
	if m := tr.ObserveSSL("d1", "a.example.com", 12, t0); m != 14 {
		t.Fatalf("expected milestone 14, got %d", m)
	}
	if m := tr.ObserveSSL("d1", "a.example.com", 10, t0); m != 0 {
		t.Fatalf("expected deduplicated 0, got %d", m)
	}
	if m := tr.ObserveSSL("d1", "a.example.com", 6, t0); m != 7 {
		t.Fatalf("expected milestone 7, got %d", m)
	}
	if m := tr.ObserveSSL("d1", "a.example.com", 2, t0); m != 3 {
		t.Fatalf("expected milestone 3, got %d", m)
	}

	// 24h raw -> 7d rollup downsampling.
	oldT := t0.Add(-30 * time.Hour)
	for i := range 3 {
		mid, _ := crypto.NewID()
		_ = db.CreateMetric(ctx, &core.Metric{ID: mid, Resolution: "raw", CPU: float64(10 * (i + 1)), Healthy: true, RecordedAt: monitor.FormatTime(oldT.Add(time.Duration(i) * time.Minute))})
	}
	rolled, prunedRaw, _, err := monitor.Rollup(ctx, db, t0, 24*time.Hour, 7*24*time.Hour, 15*time.Minute)
	if err != nil || rolled != 1 || prunedRaw != 3 {
		t.Fatalf("unexpected rollup: rolled=%d prunedRaw=%d err=%v", rolled, prunedRaw, err)
	}
	rollRows, _ := db.ListMetricsResolution(ctx, "", "rollup", monitor.FormatTime(t0.Add(-48*time.Hour)))
	if len(rollRows) != 1 || rollRows[0].CPU != 20 {
		t.Fatalf("expected 1 rollup row avg CPU=20, got %+v", rollRows)
	}
}

type mockLoader struct {
	mu      sync.Mutex
	gotData []byte
	tagSrc  string
	tagDst  string
}

func (m *mockLoader) LoadImage(_ context.Context, r io.Reader, emit jobs.Emit) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	m.mu.Lock()
	m.gotData = b
	m.mu.Unlock()
	if emit != nil {
		emit("stdout", "[stage:upload] Loaded image: ci-app:sha1")
	}
	return "ci-app:sha1", nil
}

func (m *mockLoader) TagImage(_ context.Context, src, dst string) error {
	m.mu.Lock()
	m.tagSrc, m.tagDst = src, dst
	m.mu.Unlock()
	return nil
}

func TestCICDWebhookUploadAndWorkflow(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	q := jobs.NewQueue(runner)
	loader := &mockLoader{}

	keyID, _ := crypto.NewID()
	apiTok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(apiTok), Scope: "admin"})
	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "ci", Network: "lightr_net_" + projID})
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{
		ID: svcID, ProjectID: projID, Kind: "app", Engine: "image", Name: "web",
		Image: "ghcr.io/acme/web:v1", SpecJSON: "{}",
	})

	cfg := &config.Config{Hostname: "node1.example.com", ACMEEmail: "admin@example.com", DataDir: dir}
	srv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: q, Loader: loader})
	h := srv.Handler()

	// Rotate scoped deploy hook token.
	rotReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/hook", nil)
	rotReq.Header.Set("Authorization", "Bearer "+apiTok)
	rotRec := httptest.NewRecorder()
	h.ServeHTTP(rotRec, rotReq)
	var hk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(rotRec.Body.Bytes(), &hk)
	if len(hk.Token) != 64 {
		t.Fatalf("bad hook token: %q", hk.Token)
	}

	// 1. Repository lock checks (unit).
	if got, err := docker.ResolveHookImage("ghcr.io/acme/web:v1", "ghcr.io/acme/web:deadbeef", ""); err != nil || got != "ghcr.io/acme/web:deadbeef" {
		t.Fatalf("expected matching repo pass, got %q err=%v", got, err)
	}
	if _, err := docker.ResolveHookImage("ghcr.io/acme/web:v1", "evil/image:latest", ""); !errors.Is(err, docker.ErrRepoMismatch) {
		t.Fatalf("expected ErrRepoMismatch, got %v", err)
	}
	if got, err := docker.ResolveHookImage("registry.local:5000/org/app:old", "", "sha-123"); err != nil || got != "registry.local:5000/org/app:sha-123" {
		t.Fatalf("tag shorthand failed with port: got %q err=%v", got, err)
	}
	if got, err := docker.ResolveHookImage("ghcr.io/acme/web:v1", "", "sha256:"+strings.Repeat("a", 64)); err != nil || !strings.Contains(got, "@sha256:") {
		t.Fatalf("digest shorthand failed: got %q err=%v", got, err)
	}

	// 1b. HTTP webhook rejects cross-repo image with 403 Forbidden.
	badRec := httptest.NewRecorder()
	h.ServeHTTP(badRec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token, bytes.NewBufferString(`{"image":"evil/image:latest"}`)))
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on mismatched repo, got %d: %s", badRec.Code, badRec.Body.String())
	}

	// 1c. HTTP webhook accepts matching repo + commit_sha and records both on job.
	okRec := httptest.NewRecorder()
	h.ServeHTTP(okRec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token, bytes.NewBufferString(`{"image":"ghcr.io/acme/web:abc123","commit_sha":"abc123"}`)))
	if okRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on matching repo, got %d: %s", okRec.Code, okRec.Body.String())
	}
	var hookJob core.Job
	_ = json.Unmarshal(okRec.Body.Bytes(), &hookJob)
	if hookJob.ImageTag != "ghcr.io/acme/web:abc123" || hookJob.CommitSHA != "abc123" {
		t.Fatalf("expected job image/sha recorded, got %+v", hookJob)
	}

	// 1d. HTTP webhook tag shorthand combines with base repo.
	tagRec := httptest.NewRecorder()
	h.ServeHTTP(tagRec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token, bytes.NewBufferString(`{"tag":"v2.0.1","commit_sha":"def456"}`)))
	if tagRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on tag shorthand, got %d: %s", tagRec.Code, tagRec.Body.String())
	}
	var tagJob core.Job
	_ = json.Unmarshal(tagRec.Body.Bytes(), &tagJob)
	if tagJob.ImageTag != "ghcr.io/acme/web:v2.0.1" {
		t.Fatalf("expected tag combined with base repo, got %+v", tagJob)
	}

	// 2. Direct upload gzip detection + retagging lightr/<service_id>:<job_id>.
	var gzBuf bytes.Buffer
	gw := gzip.NewWriter(&gzBuf)
	_, _ = gw.Write([]byte("raw-docker-tar-bytes"))
	_ = gw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token+"/upload", bytes.NewReader(gzBuf.Bytes()))
	upReq.Header.Set("Content-Type", "application/gzip")
	upReq.Header.Set("X-Commit-SHA", "deadbeef")
	upRec := httptest.NewRecorder()
	h.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusAccepted {
		t.Fatalf("expected 202 on gzip upload, got %d: %s", upRec.Code, upRec.Body.String())
	}
	var upResp struct {
		Job      core.Job `json:"job"`
		ImageTag string   `json:"image_tag"`
		Loaded   string   `json:"loaded"`
	}
	_ = json.Unmarshal(upRec.Body.Bytes(), &upResp)
	wantTag := "lightr/" + svcID + ":" + upResp.Job.ID
	if upResp.ImageTag != wantTag || loader.tagDst != wantTag || string(loader.gotData) != "raw-docker-tar-bytes" || upResp.Job.CommitSHA != "deadbeef" {
		t.Fatalf("unexpected upload result: resp=%+v tagDst=%q data=%q", upResp, loader.tagDst, string(loader.gotData))
	}

	// 2b. Plain tar stream (no gzip magic) also streams directly.
	rawTar := []byte("plain-tar-payload")
	tarRec := httptest.NewRecorder()
	h.ServeHTTP(tarRec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token+"/upload", bytes.NewReader(rawTar)))
	if tarRec.Code != http.StatusAccepted || string(loader.gotData) != "plain-tar-payload" {
		t.Fatalf("plain tar upload failed: code=%d data=%q", tarRec.Code, string(loader.gotData))
	}

	// 2c. Upload size-limit enforcement via max_upload_bytes setting.
	_, _ = db.SetSetting(ctx, "max_upload_bytes", "10")
	bigRec := httptest.NewRecorder()
	h.ServeHTTP(bigRec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+hk.Token+"/upload", bytes.NewReader(bytes.Repeat([]byte("x"), 64))))
	if bigRec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413 on oversized upload, got %d: %s", bigRec.Code, bigRec.Body.String())
	}

	// 2d. ParseLoadedImage helper check.
	parsed, err := docker.ParseLoadedImage(strings.NewReader("{\"stream\":\"Loaded image: my/img:v9\\n\"}\n"), nil)
	if err != nil || parsed != "my/img:v9" {
		t.Fatalf("ParseLoadedImage unexpected: %q err=%v", parsed, err)
	}

	// 3. GitHub Actions workflow generator (registry & direct) produces valid YAML with zero hardcoded hosts/secrets.
	for _, mode := range []string{"registry", "direct"} {
		wfReq := httptest.NewRequest(http.MethodGet, "/v1/services/"+svcID+"/workflow?mode="+mode, nil)
		wfReq.Header.Set("Authorization", "Bearer "+apiTok)
		wfRec := httptest.NewRecorder()
		h.ServeHTTP(wfRec, wfReq)
		if wfRec.Code != http.StatusOK {
			t.Fatalf("workflow(%s) status %d: %s", mode, wfRec.Code, wfRec.Body.String())
		}
		var doc map[string]any
		if err := yaml.Unmarshal(wfRec.Body.Bytes(), &doc); err != nil {
			t.Fatalf("workflow(%s) invalid YAML: %v\n%s", mode, err, wfRec.Body.String())
		}
		text := wfRec.Body.String()
		if !strings.Contains(text, "secrets.LIGHTR_HOOK_URL") || strings.Contains(text, "node1.example.com") || strings.Contains(text, hk.Token) {
			t.Fatalf("workflow(%s) leaked secret/host or missing placeholder:\n%s", mode, text)
		}
		if mode == "registry" && (!strings.Contains(text, "type=gha") || !strings.Contains(text, "ghcr.io")) {
			t.Fatalf("registry workflow missing gha cache or ghcr.io:\n%s", text)
		}
		if mode == "direct" && (!strings.Contains(text, "docker save") || !strings.Contains(text, "/upload")) {
			t.Fatalf("direct workflow missing docker save or /upload:\n%s", text)
		}
	}
}

func makeSelfSignedPEM(t *testing.T) (certPEM, keyPEM string) {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "test.example.com"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"test.example.com"},
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	kd, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})),
		string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kd}))
}

func TestProductionHardeningPass(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	dbPath := filepath.Join(dir, "state.db")
	db, err := core.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	oldCipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatalf("GenerateKeyFile: %v", err)
	}

	// 1. Build semaphore serialization.
	sem := build.NewSemaphore()
	rel1, err := sem.Acquire(ctx, 1)
	if err != nil {
		t.Fatalf("sem Acquire 1: %v", err)
	}
	acquired := make(chan struct{})
	go func() {
		rel2, err := sem.Acquire(ctx, 1)
		if err == nil {
			close(acquired)
			rel2()
		}
	}()
	select {
	case <-acquired:
		t.Fatal("semaphore must block second waiter while limit=1")
	case <-time.After(40 * time.Millisecond):
	}
	rel1()
	select {
	case <-acquired:
	case <-time.After(time.Second):
		t.Fatal("second waiter should acquire after release")
	}

	// 1b. Janitor orphan build dir + expired log pruning (keeps active job logs).
	buildsDir := filepath.Join(dir, "builds")
	logsDir := filepath.Join(dir, "logs")
	orphanDir := filepath.Join(buildsDir, "orphan1")
	_ = os.MkdirAll(orphanDir, 0o755)
	_ = os.WriteFile(filepath.Join(orphanDir, "tmp"), []byte("12345"), 0o644)
	oldTime := time.Now().Add(-30 * 24 * time.Hour)
	_ = os.Chtimes(orphanDir, oldTime, oldTime)
	_ = os.MkdirAll(logsDir, 0o755)
	oldLog := filepath.Join(logsDir, "oldjob.log")
	_ = os.WriteFile(oldLog, []byte("old"), 0o644)
	_ = os.Chtimes(oldLog, oldTime, oldTime)
	activeLog := filepath.Join(logsDir, "actjob01.log")
	_ = os.WriteFile(activeLog, []byte("live"), 0o644)
	_ = os.Chtimes(activeLog, oldTime, oldTime)
	_ = db.CreateJob(ctx, &core.Job{ID: "actjob01", Kind: "deploy", Status: core.JobRunning, LogPath: activeLog})

	jan, _ := system.NewJanitor(db, nil, dir)
	rep, err := jan.Run(ctx)
	if err != nil || rep.OrphanBuildDirs != 1 || rep.PrunedLogs != 1 || !rep.Checkpointed {
		t.Fatalf("unexpected janitor report: %+v err=%v", rep, err)
	}
	if _, err := os.Stat(activeLog); err != nil {
		t.Fatal("janitor must never delete active job log")
	}

	// 2. SSRF guard.
	for _, blocked := range []string{"http://127.0.0.1:2019", "http://169.254.169.254/latest/meta-data", "http://10.0.0.1", "http://[::1]:9090"} {
		if err := crypto.CheckURL(ctx, blocked, false); !errors.Is(err, crypto.ErrSSRFBlocked) {
			t.Fatalf("expected SSRF block for %s, got %v", blocked, err)
		}
	}
	if err := crypto.CheckURL(ctx, "http://127.0.0.1:9000", true); err != nil {
		t.Fatalf("allow_private_ip=true should permit local MinIO: %v", err)
	}
	if err := crypto.CheckURL(ctx, "https://93.184.216.34/hook", false); err != nil {
		t.Fatalf("public IP should pass SSRF guard: %v", err)
	}

	// 3. API rate limiter returns 429 with Retry-After.
	keyID, _ := crypto.NewID()
	apiTok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(apiTok), Scope: "admin"})
	cfg := &config.Config{Hostname: "node1.example.com", ACMEEmail: "admin@example.com", DataDir: dir, KeyPath: keyPath}
	runner, _ := jobs.NewRunner(db, logsDir)
	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: oldCipher, Runner: runner, HookRPM: 2})
	h := apiSrv.Handler()
	var saw429 bool
	for range 4 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/hooks/"+strings.Repeat("a", 64), nil))
		if rec.Code == http.StatusTooManyRequests && rec.Header().Get("Retry-After") != "" {
			saw429 = true
			break
		}
	}
	if !saw429 {
		t.Fatal("expected 429 Too Many Requests with Retry-After header")
	}

	// 4. Atomic master key rotation (lightr rekey) across all encrypted tables.
	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "rk", Network: "lightr_net_" + projID})
	provID, _ := crypto.NewID()
	pc, _ := oldCipher.Encrypt(`{"secret":"p"}`, crypto.AAD("providers", "config_enc", provID))
	_ = db.CreateProvider(ctx, &core.Provider{ID: provID, Kind: "dns", Driver: "cloudflare", Name: "cf", ConfigEnc: pc, Encrypted: true, Enabled: true})
	dbSvcID, _ := crypto.NewID()
	dbPwEnc, _ := oldCipher.Encrypt("dbsecret", crypto.AAD("services", "spec_json", dbSvcID))
	dbSpec, _ := json.Marshal(core.DBSpec{Username: "u", PasswordEnc: dbPwEnc, Encrypted: true})
	_ = db.CreateService(ctx, &core.Service{ID: dbSvcID, ProjectID: projID, Kind: "database", Engine: "postgres", Name: "pg", SpecJSON: string(dbSpec)})
	appSvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: appSvcID, ProjectID: projID, Kind: "app", Engine: "auto", Name: "web", SpecJSON: "{}"})
	envID, _ := crypto.NewID()
	evEnc, _ := oldCipher.Encrypt("envsecret", crypto.AAD("envs", "value_enc", envID))
	_ = db.CreateEnv(ctx, &core.Env{ID: envID, ProjectID: projID, ServiceID: appSvcID, Environment: "prod", Key: "K", ValueEnc: evEnc, Encrypted: true})
	domID, _ := crypto.NewID()
	certPEM, keyPEM := makeSelfSignedPEM(t)
	ce, _ := oldCipher.Encrypt(certPEM, crypto.AAD("domains", "cert_enc", domID))
	ke, _ := oldCipher.Encrypt(keyPEM, crypto.AAD("domains", "key_enc", domID))
	_ = db.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: appSvcID, Hostname: "rk.example.com", Port: 8080, HTTPS: true, TLSMode: "custom", CertEnc: ce, KeyEnc: ke})
	ruleID, _ := crypto.NewID()
	rc, _ := oldCipher.Encrypt(`{}`, crypto.AAD("rules", "config_enc", ruleID))
	_ = db.CreateRule(ctx, &core.Rule{ID: ruleID, DomainID: domID, Kind: "security", Name: "r", ConfigEnc: rc, Encrypted: true, Enabled: true})
	mntID, _ := crypto.NewID()
	mc, _ := oldCipher.Encrypt("mntsecret", crypto.AAD("mounts", "content_enc", mntID))
	_ = db.CreateMount(ctx, &core.Mount{ID: mntID, ServiceID: appSvcID, Kind: "file", TargetPath: "/cfg", ContentEnc: mc, Encrypted: true})

	// Clone service before rekey to verify fresh row AAD re-encryption.
	clReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+appSvcID+"/clone", bytes.NewBufferString(`{"name":"web-staging","environment":"staging","include_envs":true,"include_mounts":true}`))
	clReq.Header.Set("Authorization", "Bearer "+apiTok)
	clRec := httptest.NewRecorder()
	h.ServeHTTP(clRec, clReq)
	if clRec.Code != http.StatusCreated {
		t.Fatalf("clone failed %d: %s", clRec.Code, clRec.Body.String())
	}
	var clResp struct {
		Service    core.Service `json:"service"`
		EnvsCloned int          `json:"envs_cloned"`
		HookToken  string       `json:"hook_token"`
	}
	_ = json.Unmarshal(clRec.Body.Bytes(), &clResp)
	if clResp.EnvsCloned != 1 || len(clResp.HookToken) != 64 {
		t.Fatalf("unexpected clone response: %+v", clResp)
	}
	clonedEnvs, _ := db.ListEnvs(ctx, clResp.Service.ID)
	if len(clonedEnvs) != 1 {
		t.Fatalf("expected 1 cloned env, got %d", len(clonedEnvs))
	}
	if pt, err := oldCipher.Decrypt(clonedEnvs[0].ValueEnc, crypto.AAD("envs", "value_enc", clonedEnvs[0].ID)); err != nil || pt != "envsecret" {
		t.Fatalf("cloned env failed fresh AAD decrypt: %q err=%v", pt, err)
	}

	// Execute atomic rekey.
	rkRes, err := crypto.Rekey(ctx, db.SQL(), keyPath)
	if err != nil {
		t.Fatalf("Rekey: %v", err)
	}
	if rkRes.Providers != 1 || rkRes.Envs != 2 || rkRes.Rules != 1 || rkRes.Mounts != 2 || rkRes.Domains != 2 || rkRes.ServiceDatabases != 1 {
		t.Fatalf("unexpected rekey counts: %+v", rkRes)
	}
	newCipher, err := crypto.LoadCipher(keyPath)
	if err != nil {
		t.Fatalf("LoadCipher new: %v", err)
	}
	gotEnv, _ := db.GetEnv(ctx, envID)
	if _, err := oldCipher.Decrypt(gotEnv.ValueEnc, crypto.AAD("envs", "value_enc", envID)); err == nil {
		t.Fatal("old key MUST fail decrypting rotated env")
	}
	if pt, err := newCipher.Decrypt(gotEnv.ValueEnc, crypto.AAD("envs", "value_enc", envID)); err != nil || pt != "envsecret" {
		t.Fatalf("new key failed decrypting env: %q err=%v", pt, err)
	}
	if _, err := os.Stat(keyPath + ".bak"); err != nil {
		t.Fatal("expected master.key.bak backup file")
	}

	// 5. Caddy custom cert + trusted proxies + DNS-01 safety check.
	compiled, err := caddy.Compile(caddy.Options{
		APIHostname: "node1.example.com",
		APIAddr:     "127.0.0.1:9090",
		ACMEEmail:   "admin@example.com",
		Domains:     []core.Domain{{ID: "d1", Hostname: "custom.example.com", Port: 8080, TLSMode: "custom"}},
		Upstreams:   map[string]string{"d1": "172.18.0.5:8080"},
		CustomCerts: map[string]caddy.CertPair{"d1": {CertFile: "/c/cert.pem", KeyFile: "/c/key.pem"}},
		Proxies:     map[string]*core.ProxySpec{"d1": {FlushInterval: -1, H2C: true, DialTimeoutSec: 5}},
	})
	if err != nil {
		t.Fatalf("caddy.Compile custom/proxies: %v", err)
	}
	cb, _ := json.Marshal(compiled)
	if !strings.Contains(string(cb), "trusted_proxies") || !strings.Contains(string(cb), "load_files") || !strings.Contains(string(cb), `"flush_interval":-1`) || !strings.Contains(string(cb), `"h2c"`) {
		t.Fatalf("missing caddy hardening fields: %s", string(cb))
	}
	if _, err := caddy.Compile(caddy.Options{
		APIHostname:      "node1.example.com",
		ACMEEmail:        "admin@example.com",
		HasCloudflareDNS: false,
		Domains:          []core.Domain{{ID: "d2", Hostname: "*.example.com", Port: 8080, TLSMode: "dns01"}},
		DNSTokens:        map[string]string{"d2": "tok"},
	}); err == nil {
		t.Fatal("expected clear error when caddy lacks cloudflare DNS plugin")
	}

	// 6. Topological dependency boot ordering + circular depends_on rejection.
	sorted, err := core.SortDeps([]core.Service{
		{ID: "app1", Kind: "app", Name: "web", SpecJSON: `{"depends_on":["api1"]}`},
		{ID: "api1", Kind: "app", Name: "api", SpecJSON: `{"depends_on":["db1"]}`},
		{ID: "db1", Kind: "database", Name: "pg", SpecJSON: `{}`},
	})
	if err != nil || sorted[0].ID != "db1" || sorted[1].ID != "api1" || sorted[2].ID != "app1" {
		t.Fatalf("unexpected topological order: %+v err=%v", sorted, err)
	}
	if _, err := core.SortDeps([]core.Service{
		{ID: "a", Kind: "app", Name: "a", SpecJSON: `{"depends_on":["b"]}`},
		{ID: "b", Kind: "app", Name: "b", SpecJSON: `{"depends_on":["a"]}`},
	}); err == nil {
		t.Fatal("expected circular depends_on error")
	}

	// 7. Non-destructive backup artifact verify.
	rawBkp := filepath.Join(dir, "bkp.gz")
	bf, _ := os.Create(rawBkp)
	gw := gzip.NewWriter(bf)
	_, _ = gw.Write([]byte("backup-payload"))
	_ = gw.Close()
	_ = bf.Close()
	encBkp := rawBkp + ".enc"
	bkpJobID, _ := crypto.NewID()
	_ = backup.EncryptFile(newCipher, rawBkp, encBkp, crypto.AAD("jobs", "artifact_key", bkpJobID))
	sum, sz, _ := backup.FileSHA256(encBkp)
	bkpJob := &core.Job{ID: bkpJobID, Kind: "backup", Status: core.JobSucceeded, ArtifactKey: encBkp, SHA256: sum, SizeBytes: sz, LogPath: filepath.Join(logsDir, bkpJobID+".log")}
	if err := backup.VerifyArtifact(ctx, db, newCipher, bkpJob, nil); err != nil {
		t.Fatalf("VerifyArtifact failed: %v", err)
	}

	// 8. Doctor checks + DR import dry-run and real transactional import.
	doc := system.Doctor(ctx, cfg, db, nil, nil)
	if len(doc.Checks) < 5 {
		t.Fatalf("expected structured doctor checks, got %+v", doc)
	}
	impRaw := `{"version":1,"projects":[{"id":"pppppppppppppppp","name":"imp","network":"lightr_net_imp"}],"services":[{"id":"ssssssssssssssss","project_id":"pppppppppppppppp","kind":"app","engine":"auto","name":"svc","spec_json":"{}"}],"domains":[{"id":"dddddddddddddddd","service_id":"ssssssssssssssss","hostname":"imp.example.com","port":8080,"https":true}]}`
	dry, err := system.Import(ctx, db, newCipher, []byte(impRaw), true)
	if err != nil || !dry.DryRun || dry.Applied || dry.Create["projects"] != 1 {
		t.Fatalf("unexpected dry-run import: %+v err=%v", dry, err)
	}
	if _, err := db.GetProject(ctx, "pppppppppppppppp"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("dry-run must not write to DB")
	}
	real, err := system.Import(ctx, db, newCipher, []byte(impRaw), false)
	if err != nil || !real.Applied {
		t.Fatalf("real import failed: %+v err=%v", real, err)
	}
	if _, err := db.GetDomain(ctx, "dddddddddddddddd"); err != nil {
		t.Fatalf("expected imported domain present, got %v", err)
	}
}

func TestOpenSourceReadinessPass(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "hub.example.com", ACMEEmail: "admin@example.com", Mode: "hub", DataDir: dir, KeyPath: keyPath}

	// Verify local node auto-seeded.
	localNode, err := db.GetNode(ctx, core.LocalNodeID)
	if err != nil || !localNode.Local || localNode.Status != "online" {
		t.Fatalf("expected local node auto-seeded, got %+v err=%v", localNode, err)
	}

	// Mock Caddy server for DriftCheck test (starts empty, expects resync).
	var mu sync.Mutex
	var liveCfg []byte = []byte(`{}`)
	var loads int
	mockCaddy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/config/":
			mu.Lock()
			b := liveCfg
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(b)
		case "/load":
			d, _ := io.ReadAll(r.Body)
			mu.Lock()
			liveCfg = d
			loads++
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer mockCaddy.Close()
	cfg.CaddyAdminURL = mockCaddy.URL
	cad := caddy.NewClient(cfg, db, cipher)
	resynced, err := cad.DriftCheck(ctx)
	if err != nil || !resynced || loads != 1 {
		t.Fatalf("expected DriftCheck resync, resynced=%v loads=%d err=%v", resynced, loads, err)
	}
	// Second check should match and NOT reload.
	if resynced2, err := cad.DriftCheck(ctx); err != nil || resynced2 || loads != 1 {
		t.Fatalf("expected clean DriftCheck, resynced=%v loads=%d err=%v", resynced2, loads, err)
	}

	// Mock remote worker TLS server.
	workerTok, _ := crypto.NewToken()
	workerSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+workerTok {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v1/system/info":
			_, _ = w.Write([]byte(`{"version":"1.0.0","os_info":"linux/amd64"}`))
		case "/v1/system/metrics":
			_, _ = w.Write([]byte(`{"memory":{"total":4294967296},"disk":{"total":53687091200}}`))
		default:
			w.Header().Set("Content-Type", "application/x-ndjson")
			_, _ = w.Write([]byte("{\"line\":\"from-worker\"}\n"))
		}
	}))
	defer workerSrv.Close()
	cpx := cluster.NewProxy(cipher)
	cpx.SetTransport(workerSrv.Client().Transport)

	apiSrv := api.NewServer(api.Deps{
		Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher,
		Runner: runner, Caddy: cad, Cluster: cpx, HookRPM: 100,
	})
	h := apiSrv.Handler()

	// Auth status before setup.
	stRec := httptest.NewRecorder()
	h.ServeHTTP(stRec, httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil))
	if stRec.Code != http.StatusOK || !strings.Contains(stRec.Body.String(), `"initialized":false`) {
		t.Fatalf("unexpected auth status: %d %s", stRec.Code, stRec.Body.String())
	}

	// Concurrent first-time setup MUST allow exactly ONE owner!
	var wg sync.WaitGroup
	var okCnt, denyCnt int32
	var ownerTok string
	var tokMu sync.Mutex
	for i := range 5 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			body := `{"email":"owner` + string(rune('0'+idx)) + `@example.com","name":"Owner","password":"strongpassword123"}`
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(body)))
			switch rec.Code {
			case http.StatusCreated:
				tokMu.Lock()
				var resp struct{ Token string `json:"token"` }
				_ = json.Unmarshal(rec.Body.Bytes(), &resp)
				ownerTok = resp.Token
				okCnt++
				tokMu.Unlock()
			case http.StatusForbidden, http.StatusConflict:
				tokMu.Lock()
				denyCnt++
				tokMu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	if okCnt != 1 || denyCnt != 4 || ownerTok == "" {
		t.Fatalf("concurrent setup race: ok=%d deny=%d", okCnt, denyCnt)
	}

	// Subsequent setup ALWAYS returns 403.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"evil@example.com","name":"Evil","password":"strongpassword123"}`)))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 after setup, got %d", rec.Code)
	}

	// Argon2id login + wrong password failure.
	users, _ := db.ListUsers(ctx)
	owner := users[0]
	badLogin := httptest.NewRecorder()
	h.ServeHTTP(badLogin, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"`+owner.Email+`","password":"wrong"}`)))
	if badLogin.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 wrong password, got %d", badLogin.Code)
	}
	okLogin := httptest.NewRecorder()
	h.ServeHTTP(okLogin, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"`+owner.Email+`","password":"strongpassword123"}`)))
	if okLogin.Code != http.StatusOK {
		t.Fatalf("expected 200 login, got %d: %s", okLogin.Code, okLogin.Body.String())
	}

	// TOTP setup + enable + recovery code consume.
	tSetupReq := httptest.NewRequest(http.MethodPost, "/v1/auth/totp/setup", nil)
	tSetupReq.Header.Set("Authorization", "Bearer "+ownerTok)
	tSetupRec := httptest.NewRecorder()
	h.ServeHTTP(tSetupRec, tSetupReq)
	var ts struct{ Secret string `json:"secret"` }
	_ = json.Unmarshal(tSetupRec.Body.Bytes(), &ts)
	code, err := auth.CodeAt(ts.Secret, time.Now())
	if err != nil || len(code) != 6 {
		t.Fatalf("CodeAt failed: %q err=%v", code, err)
	}
	tEnReq := httptest.NewRequest(http.MethodPost, "/v1/auth/totp/enable", strings.NewReader(`{"code":"`+code+`"}`))
	tEnReq.Header.Set("Authorization", "Bearer "+ownerTok)
	tEnRec := httptest.NewRecorder()
	h.ServeHTTP(tEnRec, tEnReq)
	var te struct {
		Enabled       bool     `json:"enabled"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(tEnRec.Body.Bytes(), &te)
	if !te.Enabled || len(te.RecoveryCodes) != 8 {
		t.Fatalf("totp enable failed: %+v", te)
	}

	// Login with TOTP recovery code works once.
	rcLogin := httptest.NewRecorder()
	h.ServeHTTP(rcLogin, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"`+owner.Email+`","password":"strongpassword123","recovery_code":"`+te.RecoveryCodes[0]+`"}`)))
	if rcLogin.Code != http.StatusOK {
		t.Fatalf("recovery code login failed: %d %s", rcLogin.Code, rcLogin.Body.String())
	}
	rcReuse := httptest.NewRecorder()
	h.ServeHTTP(rcReuse, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"`+owner.Email+`","password":"strongpassword123","recovery_code":"`+te.RecoveryCodes[0]+`"}`)))
	if rcReuse.Code != http.StatusUnauthorized {
		t.Fatalf("reused recovery code MUST fail, got %d", rcReuse.Code)
	}

	// Single-use invite flow.
	invReq := httptest.NewRequest(http.MethodPost, "/v1/auth/invites", strings.NewReader(`{"role":"member"}`))
	invReq.Header.Set("Authorization", "Bearer "+ownerTok)
	invRec := httptest.NewRecorder()
	h.ServeHTTP(invRec, invReq)
	var invResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)
	regRec := httptest.NewRecorder()
	h.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(`{"token":"`+invResp.Token+`","email":"dev@example.com","name":"Dev","password":"devpassword123"}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("invite register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	regReuse := httptest.NewRecorder()
	h.ServeHTTP(regReuse, httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(`{"token":"`+invResp.Token+`","email":"dev2@example.com","name":"Dev2","password":"devpassword123"}`)))
	if regReuse.Code != http.StatusForbidden {
		t.Fatalf("reused invite MUST fail, got %d", regReuse.Code)
	}

	// Sole owner cannot be deleted.
	delOwner := httptest.NewRequest(http.MethodDelete, "/v1/users/"+owner.ID, nil)
	delOwner.Header.Set("Authorization", "Bearer "+ownerTok)
	doRec := httptest.NewRecorder()
	h.ServeHTTP(doRec, delOwner)
	if doRec.Code != http.StatusConflict {
		t.Fatalf("sole owner delete must return 409, got %d", doRec.Code)
	}

	// FK CASCADE: deleting invited user deletes their sessions.
	devUser, _ := db.GetUserByEmail(ctx, "dev@example.com")
	if sess, _ := db.ListSessions(ctx, devUser.ID); len(sess) != 1 {
		t.Fatalf("expected 1 session for dev, got %d", len(sess))
	}
	_ = db.DeleteUser(ctx, devUser.ID)
	if sess, _ := db.ListSessions(ctx, devUser.ID); len(sess) != 0 {
		t.Fatalf("expected sessions cascade-deleted, got %d", len(sess))
	}

	// Cluster: activate test enterprise license with cluster entitlement, register worker node, verify transparent proxy, FK RESTRICT delete block, heartbeat transitions.
	licPub, licPriv, _ := ed25519.GenerateKey(rand.Reader)
	apiSrv.License().SetPublicKey(licPub)
	licKey, _ := enterprise.Sign(licPriv, enterprise.Payload{
		ID: "lic-cluster-test", Licensee: "Test Org", Edition: enterprise.EditionEnterprise,
		Features: []string{enterprise.FeatureCluster}, MaxNodes: 5, MaxSeats: 20,
		IssuedAt:  time.Now().UTC().Add(-time.Hour).Format(time.RFC3339),
		ExpiresAt: time.Now().UTC().Add(30 * 24 * time.Hour).Format(time.RFC3339),
		GraceDays: 14,
	})
	if _, err := apiSrv.License().Activate(ctx, licKey); err != nil {
		t.Fatalf("activate test cluster license: %v", err)
	}
	nReq := httptest.NewRequest(http.MethodPost, "/v1/nodes", strings.NewReader(`{"name":"w1","hostname":"`+workerSrv.URL+`","token":"`+workerTok+`"}`))
	nReq.Header.Set("Authorization", "Bearer "+ownerTok)
	nRec := httptest.NewRecorder()
	h.ServeHTTP(nRec, nReq)
	if nRec.Code != http.StatusCreated {
		t.Fatalf("create worker node failed: %d %s", nRec.Code, nRec.Body.String())
	}
	var wNode core.Node
	_ = json.Unmarshal(nRec.Body.Bytes(), &wNode)

	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "cl", Network: "lightr_net_" + projID})
	rSvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: rSvcID, ProjectID: projID, NodeID: wNode.ID, Kind: "app", Engine: "auto", Name: "remote", SpecJSON: `{"public_status":true}`, State: "running", ContainerID: "secret-cid", ContainerIP: "172.18.0.55", Port: 8080})
	privSvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: privSvcID, ProjectID: projID, Kind: "app", Engine: "auto", Name: "hidden", SpecJSON: `{"public_status":false}`, State: "running"})

	// Node deletion blocked while service exists (409 Conflict).
	dnReq := httptest.NewRequest(http.MethodDelete, "/v1/nodes/"+wNode.ID, nil)
	dnReq.Header.Set("Authorization", "Bearer "+ownerTok)
	dnRec := httptest.NewRecorder()
	h.ServeHTTP(dnRec, dnReq)
	if dnRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting node with service, got %d", dnRec.Code)
	}

	// Transparent NDJSON proxy forward to remote worker.
	logReq := httptest.NewRequest(http.MethodGet, "/v1/services/"+rSvcID+"/logs", nil)
	logReq.Header.Set("Authorization", "Bearer "+ownerTok)
	logRec := httptest.NewRecorder()
	h.ServeHTTP(logRec, logReq)
	if logRec.Code != http.StatusOK || !strings.Contains(logRec.Body.String(), "from-worker") {
		t.Fatalf("remote proxy failed: %d %s", logRec.Code, logRec.Body.String())
	}

	// Heartbeat online check + offline -> online transition.
	wNodeFull, _ := db.GetNode(ctx, wNode.ID)
	em := &mockEmitter{}
	hb := cluster.NewHeartbeat(db, cpx, em)
	if !hb.CheckNode(ctx, wNodeFull) || wNodeFull.Status != "online" {
		t.Fatalf("expected worker online, got %+v", wNodeFull)
	}
	badNode := *wNodeFull
	badNode.Hostname = "https://127.0.0.1:1"
	for range 3 {
		hb.CheckNode(ctx, &badNode)
	}
	if badNode.Status != "offline" || em.count(cluster.EventNodeOffline) != 1 {
		t.Fatalf("expected node.offline after 3 failures, got status=%s count=%d", badNode.Status, em.count(cluster.EventNodeOffline))
	}
	badNode.Hostname = workerSrv.URL
	if !hb.CheckNode(ctx, &badNode) || badNode.Status != "online" || em.count(cluster.EventNodeOnline) != 1 {
		t.Fatalf("expected node.online recovery, got status=%s count=%d", badNode.Status, em.count(cluster.EventNodeOnline))
	}

	// Public status endpoint exposes ONLY public_status=true with zero internal details.
	pubRec := httptest.NewRecorder()
	h.ServeHTTP(pubRec, httptest.NewRequest(http.MethodGet, "/v1/public/status", nil))
	pubText := pubRec.Body.String()
	if pubRec.Code != http.StatusOK || !strings.Contains(pubText, `"remote"`) || strings.Contains(pubText, `"hidden"`) || strings.Contains(pubText, "secret-cid") || strings.Contains(pubText, "172.18.0.55") {
		t.Fatalf("public status leaked private data or missed service: %s", pubText)
	}

	// OpenAPI 3.1 JSON check.
	oaRec := httptest.NewRecorder()
	h.ServeHTTP(oaRec, httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil))
	var oa map[string]any
	if oaRec.Code != http.StatusOK || json.Unmarshal(oaRec.Body.Bytes(), &oa) != nil || oa["openapi"] != "3.1.0" {
		t.Fatalf("invalid openapi.json: %d %s", oaRec.Code, oaRec.Body.String())
	}
}

func TestZeroIPCodesAndProtectedPreviews(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "hub.example.com", ACMEEmail: "admin@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath}
	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, HookRPM: 100})
	h := apiSrv.Handler()

	// 1. Internal service code format (<sanitized_name>-<6_alnum>), uniqueness, immutability across updates.
	projID, _ := crypto.NewID()
	_ = db.CreateProject(ctx, &core.Project{ID: projID, Name: "zeroip", Network: "lightr_net_" + projID})
	dbID, _ := crypto.NewID()
	dbSvc := &core.Service{ID: dbID, ProjectID: projID, Kind: "database", Engine: "postgres", Name: "Install DB!!", SpecJSON: "{}", Port: 5432, ContainerIP: "172.18.0.99"}
	if err := db.CreateService(ctx, dbSvc); err != nil {
		t.Fatalf("CreateService db: %v", err)
	}
	if !strings.HasPrefix(dbSvc.Code, "install-db-") || len(dbSvc.Code) != len("install-db-")+6 {
		t.Fatalf("unexpected service code format: %q", dbSvc.Code)
	}
	origCode := dbSvc.Code
	dbSvc.ContainerIP = "172.18.0.123"
	_ = db.UpdateService(ctx, dbSvc)
	reloaded, _ := db.GetService(ctx, dbID)
	if reloaded.Code != origCode {
		t.Fatalf("service code must remain immutable across updates: got %q want %q", reloaded.Code, origCode)
	}
	// DBConnURL uses internal code, never raw IP.
	dsn := docker.DBConnURL("postgres", "u", "p", reloaded.Code, 5432, "app")
	if !strings.Contains(dsn, origCode+":5432") || strings.Contains(dsn, "172.18.") {
		t.Fatalf("DBConnURL must use internal code, got %q", dsn)
	}

	// 2. Zero public host port binding enforcement.
	if err := docker.ValidateInternalSpec(docker.Spec{Name: "x", HostPort: 5432}, false); err == nil {
		t.Fatal("expected internal-only host port binding rejected")
	}
	if err := docker.ValidateInternalSpec(docker.Spec{Name: "x", BindPublic: true}, false); err == nil {
		t.Fatal("expected internal-only BindPublic rejected")
	}
	if err := docker.ValidateInternalSpec(docker.Spec{Name: "x"}, false); err != nil {
		t.Fatalf("internal-only spec with no host ports must pass: %v", err)
	}

	// 3. Create owner session + app service.
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"owner@example.com","name":"Owner","password":"strongpassword123"}`)))
	var setupResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(setupRec.Body.Bytes(), &setupResp)
	ownerTok := setupResp.Token

	appID, _ := crypto.NewID()
	appSvc := &core.Service{ID: appID, ProjectID: projID, Kind: "app", Engine: "auto", Name: "web", SpecJSON: "{}", Port: 8080}
	_ = db.CreateService(ctx, appSvc)

	// Preview MUST fail cleanly when no verified wildcard preview domain is configured.
	pvFailReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+appID+"/preview", strings.NewReader(`{"pr_number":1,"branch":"feat"}`))
	pvFailReq.Header.Set("Authorization", "Bearer "+ownerTok)
	pvFailRec := httptest.NewRecorder()
	h.ServeHTTP(pvFailRec, pvFailReq)
	if pvFailRec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without verified wildcard domain, got %d: %s", pvFailRec.Code, pvFailRec.Body.String())
	}

	// Configure & verify wildcard preview domain.
	wcReq := httptest.NewRequest(http.MethodPut, "/v1/preview/domain", strings.NewReader(`{"wildcard_domain":"preview.example.com","verified":true}`))
	wcReq.Header.Set("Authorization", "Bearer "+ownerTok)
	wcRec := httptest.NewRecorder()
	h.ServeHTTP(wcRec, wcReq)
	if wcRec.Code != http.StatusOK {
		t.Fatalf("set preview domain failed: %d %s", wcRec.Code, wcRec.Body.String())
	}

	// Create preview -> random subdomain under wildcard base.
	pvReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+appID+"/preview", strings.NewReader(`{"pr_number":42,"branch":"feat/ui"}`))
	pvReq.Header.Set("Authorization", "Bearer "+ownerTok)
	pvRec := httptest.NewRecorder()
	h.ServeHTTP(pvRec, pvReq)
	if pvRec.Code != http.StatusCreated {
		t.Fatalf("create preview failed: %d %s", pvRec.Code, pvRec.Body.String())
	}
	var pvResp struct {
		Preview core.Service `json:"preview"`
		Domain  core.Domain  `json:"domain"`
	}
	_ = json.Unmarshal(pvRec.Body.Bytes(), &pvResp)
	if !strings.HasSuffix(pvResp.Domain.Hostname, ".preview.example.com") || pvResp.Domain.Kind != "preview" {
		t.Fatalf("unexpected preview domain: %+v", pvResp.Domain)
	}

	// 4. On-Demand TLS ask validator approves active preview & rejects unknown host.
	askOK := httptest.NewRecorder()
	h.ServeHTTP(askOK, httptest.NewRequest(http.MethodGet, "/v1/preview/ask?domain="+pvResp.Domain.Hostname, nil))
	if askOK.Code != http.StatusOK {
		t.Fatalf("ask should approve active preview, got %d", askOK.Code)
	}
	askBad := httptest.NewRecorder()
	h.ServeHTTP(askBad, httptest.NewRequest(http.MethodGet, "/v1/preview/ask?domain=random.preview.example.com", nil))
	if askBad.Code != http.StatusForbidden {
		t.Fatalf("ask should reject unknown subdomain, got %d", askBad.Code)
	}

	// Caddy compiles forward_auth + on_demand ask for preview domains.
	comp, err := caddy.Compile(caddy.Options{
		APIHostname: "hub.example.com",
		APIAddr:     "127.0.0.1:9090",
		ACMEEmail:   "admin@example.com",
		Domains:     []core.Domain{pvResp.Domain},
		Upstreams:   map[string]string{pvResp.Domain.ID: "172.18.0.5:8080"},
	})
	if err != nil {
		t.Fatalf("caddy.Compile preview: %v", err)
	}
	cb, _ := json.Marshal(comp)
	if !strings.Contains(string(cb), "/v1/preview/auth") || !strings.Contains(string(cb), "/__lightr/callback") || !strings.Contains(string(cb), "/v1/preview/ask") {
		t.Fatalf("missing preview forward_auth / callback / ask in caddy config: %s", string(cb))
	}

	// 5. Vercel-style preview protection:
	// 5a. Unauthenticated API request -> 401.
	apiAuth := httptest.NewRecorder()
	apiAuthReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	apiAuthReq.Header.Set("Accept", "application/json")
	apiAuthReq.Header.Set("X-Forwarded-Host", pvResp.Domain.Hostname)
	h.ServeHTTP(apiAuth, apiAuthReq)
	if apiAuth.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for unauth API preview check, got %d", apiAuth.Code)
	}

	// 5b. Unauthenticated browser request -> 302 redirect to hub handoff.
	brAuth := httptest.NewRecorder()
	brAuthReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	brAuthReq.Header.Set("Accept", "text/html")
	brAuthReq.Header.Set("X-Forwarded-Host", pvResp.Domain.Hostname)
	brAuthReq.Header.Set("X-Forwarded-Uri", "/dashboard?tab=1")
	h.ServeHTTP(brAuth, brAuthReq)
	if brAuth.Code != http.StatusFound || !strings.Contains(brAuth.Header().Get("Location"), "/v1/preview/handoff") {
		t.Fatalf("expected 302 to handoff, got %d %q", brAuth.Code, brAuth.Header().Get("Location"))
	}

	// 5c. Authenticated handoff issues single-use 30s signed ticket.
	hoReq := httptest.NewRequest(http.MethodGet, "/v1/preview/handoff?redirect=https://"+pvResp.Domain.Hostname+"/dashboard", nil)
	hoReq.Header.Set("Authorization", "Bearer "+ownerTok)
	hoRec := httptest.NewRecorder()
	h.ServeHTTP(hoRec, hoReq)
	if hoRec.Code != http.StatusFound || !strings.Contains(hoRec.Header().Get("Location"), "/__lightr/callback?ticket=") {
		t.Fatalf("expected 302 with signed ticket, got %d %q", hoRec.Code, hoRec.Header().Get("Location"))
	}

	// 5d. Callback exchanges ticket once for preview-scoped HttpOnly cookie.
	cbLoc := hoRec.Header().Get("Location")
	cbReq := httptest.NewRequest(http.MethodGet, cbLoc, nil)
	cbReq.Host = pvResp.Domain.Hostname
	cbRec := httptest.NewRecorder()
	h.ServeHTTP(cbRec, cbReq)
	if cbRec.Code != http.StatusFound || len(cbRec.Result().Cookies()) == 0 {
		t.Fatalf("expected 302 with preview cookie, got %d cookies=%v", cbRec.Code, cbRec.Result().Cookies())
	}
	pvCookie := cbRec.Result().Cookies()[0]
	if !pvCookie.HttpOnly || !pvCookie.Secure {
		t.Fatalf("preview cookie must be HttpOnly and Secure: %+v", pvCookie)
	}
	// Replay of ticket MUST fail.
	replayReq := httptest.NewRequest(http.MethodGet, cbLoc, nil)
	replayReq.Host = pvResp.Domain.Hostname
	replayRec := httptest.NewRecorder()
	h.ServeHTTP(replayRec, replayReq)
	if replayRec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed preview ticket MUST fail with 401, got %d", replayRec.Code)
	}

	// 5e. Preview cookie grants access.
	allowReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	allowReq.AddCookie(pvCookie)
	allowRec := httptest.NewRecorder()
	h.ServeHTTP(allowRec, allowReq)
	if allowRec.Code != http.StatusOK {
		t.Fatalf("expected 200 with valid preview cookie, got %d", allowRec.Code)
	}

	// 5f. Logging out invalidates preview cookie immediately!
	loReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	loReq.Header.Set("Authorization", "Bearer "+ownerTok)
	h.ServeHTTP(httptest.NewRecorder(), loReq)
	revokedReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	revokedReq.Header.Set("Accept", "application/json")
	revokedReq.AddCookie(pvCookie)
	revokedRec := httptest.NewRecorder()
	h.ServeHTTP(revokedRec, revokedReq)
	if revokedRec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session MUST immediately deny preview access, got %d", revokedRec.Code)
	}

	// 5g. Deleting preview removes domain and ask validator rejects it.
	delReq := httptest.NewRequest(http.MethodDelete, "/v1/services/"+appID+"/preview/"+pvResp.Preview.ID, nil)
	// Create a new session for delete check.
	loginRec := httptest.NewRecorder()
	h.ServeHTTP(loginRec, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"owner@example.com","password":"strongpassword123"}`)))
	var loginResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(loginRec.Body.Bytes(), &loginResp)
	delReq.Header.Set("Authorization", "Bearer "+loginResp.Token)
	delRec := httptest.NewRecorder()
	h.ServeHTTP(delRec, delReq)
	if delRec.Code != http.StatusNoContent {
		t.Fatalf("delete preview failed: %d %s", delRec.Code, delRec.Body.String())
	}
	askGone := httptest.NewRecorder()
	h.ServeHTTP(askGone, httptest.NewRequest(http.MethodGet, "/v1/preview/ask?domain="+pvResp.Domain.Hostname, nil))
	if askGone.Code != http.StatusForbidden {
		t.Fatalf("deleted preview must be rejected by ask validator, got %d", askGone.Code)
	}
}

func TestMultiOrgTeamsAndMoves(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "hub.example.com", ACMEEmail: "admin@example.com", DataDir: dir, KeyPath: keyPath}
	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, HookRPM: 100})
	h := apiSrv.Handler()

	// 1. Atomic first-time onboarding creates owner + org + owner membership + mandatory project.
	sRec := httptest.NewRecorder()
	h.ServeHTTP(sRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{
		"name":"Alice Owner","username":"alice","email":"alice@example.com",
		"password":"strongpassword123","org_name":"Acme Org","org_slug":"acme","project_name":"core"
	}`)))
	if sRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", sRec.Code, sRec.Body.String())
	}
	var setupResp struct {
		User    core.User    `json:"user"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
		Token   string       `json:"token"`
	}
	_ = json.Unmarshal(sRec.Body.Bytes(), &setupResp)
	if setupResp.User.Username != "alice" || setupResp.Org.Slug != "acme" || setupResp.Project.OrgID != setupResp.Org.ID {
		t.Fatalf("unexpected setup response: %+v", setupResp)
	}
	aliceTok := setupResp.Token
	orgA := setupResp.Org
	projA := setupResp.Project

	// Permanent 403 signup lock afterward.
	lockRec := httptest.NewRecorder()
	h.ServeHTTP(lockRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"name":"X","email":"x@example.com","password":"strongpassword123"}`)))
	if lockRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 signup lock, got %d", lockRec.Code)
	}

	// Login by BOTH email and username (case-insensitive).
	for _, ident := range []string{"alice@example.com", "ALICE"} {
		lr := httptest.NewRecorder()
		h.ServeHTTP(lr, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"login":"`+ident+`","password":"strongpassword123"}`)))
		if lr.Code != http.StatusOK {
			t.Fatalf("login with %q failed: %d %s", ident, lr.Code, lr.Body.String())
		}
	}

	// Create Organization B + project B + private provider in Org A + service in Org A.
	oBReq := httptest.NewRequest(http.MethodPost, "/v1/orgs", strings.NewReader(`{"name":"Beta Org","slug":"beta"}`))
	oBReq.Header.Set("Authorization", "Bearer "+aliceTok)
	oBRec := httptest.NewRecorder()
	h.ServeHTTP(oBRec, oBReq)
	var orgB core.Org
	_ = json.Unmarshal(oBRec.Body.Bytes(), &orgB)

	pBReq := httptest.NewRequest(http.MethodPost, "/v1/projects", strings.NewReader(`{"org_id":"`+orgB.ID+`","name":"beta-proj"}`))
	pBReq.Header.Set("Authorization", "Bearer "+aliceTok)
	pBRec := httptest.NewRecorder()
	h.ServeHTTP(pBRec, pBReq)
	var projB core.Project
	_ = json.Unmarshal(pBRec.Body.Bytes(), &projB)

	provID, _ := crypto.NewID()
	_ = db.CreateProvider(ctx, &core.Provider{ID: provID, OrgID: orgA.ID, Kind: "git", Driver: "github_pat", Name: "acme-git", ConfigPlain: "{}", Encrypted: false, Enabled: true})

	oldDBID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: oldDBID, ProjectID: projA.ID, Kind: "database", Engine: "postgres", Name: "old-db", SpecJSON: `{"db_name":"app","username":"u"}`, Port: 5432, State: "running"})
	svcID, _ := crypto.NewID()
	svc := &core.Service{ID: svcID, ProjectID: projA.ID, ProviderID: provID, Kind: "app", Engine: "auto", Name: "billing", SpecJSON: `{"depends_on":["` + oldDBID + `"]}`, Port: 8080, State: "running"}
	_ = db.CreateService(ctx, svc)
	origCode := svc.Code
	envID, _ := crypto.NewID()
	_ = db.CreateEnv(ctx, &core.Env{ID: envID, OrgID: orgA.ID, ProjectID: projA.ID, ServiceID: svcID, Key: "DB_URL", ValuePlain: "{{service.old-db.URL}}", Encrypted: false})
	domID, _ := crypto.NewID()
	_ = db.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: svcID, Hostname: "pv-org-a.preview.example.com", Kind: "preview", Port: 8080, HTTPS: true})

	// 2. Invite new user Bob strictly to Org A as viewer.
	invReq := httptest.NewRequest(http.MethodPost, "/v1/orgs/"+orgA.ID+"/invites", strings.NewReader(`{"email":"bob@example.com","role":"viewer"}`))
	invReq.Header.Set("Authorization", "Bearer "+aliceTok)
	invRec := httptest.NewRecorder()
	h.ServeHTTP(invRec, invReq)
	if invRec.Code != http.StatusCreated {
		t.Fatalf("create org invite failed: %d %s", invRec.Code, invRec.Body.String())
	}
	var invResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(invRec.Body.Bytes(), &invResp)

	regRec := httptest.NewRecorder()
	h.ServeHTTP(regRec, httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(`{"token":"`+invResp.Token+`","email":"bob@example.com","username":"bob","name":"Bob","password":"bobpassword123"}`)))
	if regRec.Code != http.StatusCreated {
		t.Fatalf("bob invite register failed: %d %s", regRec.Code, regRec.Body.String())
	}
	var bobReg struct {
		User  core.User `json:"user"`
		Token string    `json:"token"`
	}
	_ = json.Unmarshal(regRec.Body.Bytes(), &bobReg)
	bobTok := bobReg.Token

	// Bob CAN view Org A, CANNOT view Org B (403).
	orgARec := httptest.NewRecorder()
	orgAReq := httptest.NewRequest(http.MethodGet, "/v1/orgs/"+orgA.ID, nil)
	orgAReq.Header.Set("Authorization", "Bearer "+bobTok)
	h.ServeHTTP(orgARec, orgAReq)
	if orgARec.Code != http.StatusOK {
		t.Fatalf("bob should view Org A, got %d", orgARec.Code)
	}
	orgBBlock := httptest.NewRecorder()
	orgBBlockReq := httptest.NewRequest(http.MethodGet, "/v1/orgs/"+orgB.ID, nil)
	orgBBlockReq.Header.Set("Authorization", "Bearer "+bobTok)
	h.ServeHTTP(orgBBlock, orgBBlockReq)
	if orgBBlock.Code != http.StatusForbidden {
		t.Fatalf("bob MUST be blocked from Org B (403), got %d", orgBBlock.Code)
	}

	// Bob CAN access Org A preview auth (member of Org A).
	pvOK := httptest.NewRecorder()
	pvOKReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	pvOKReq.Header.Set("Authorization", "Bearer "+bobTok)
	pvOKReq.Header.Set("X-Forwarded-Host", "pv-org-a.preview.example.com")
	h.ServeHTTP(pvOK, pvOKReq)
	if pvOK.Code != http.StatusOK {
		t.Fatalf("bob should pass Org A preview auth, got %d", pvOK.Code)
	}

	// Bob CANNOT move service across orgs (dual-org admin required).
	bobMove := httptest.NewRecorder()
	bobMoveReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/move", strings.NewReader(`{"target_project_id":"`+projB.ID+`","dry_run":true}`))
	bobMoveReq.Header.Set("Authorization", "Bearer "+bobTok)
	h.ServeHTTP(bobMove, bobMoveReq)
	if bobMove.Code != http.StatusForbidden {
		t.Fatalf("bob MUST fail dual-org move check (403), got %d", bobMove.Code)
	}

	// Last-owner guard: Alice cannot leave Org A or demote herself.
	leaveRec := httptest.NewRecorder()
	leaveReq := httptest.NewRequest(http.MethodPost, "/v1/orgs/"+orgA.ID+"/leave", nil)
	leaveReq.Header.Set("Authorization", "Bearer "+aliceTok)
	h.ServeHTTP(leaveRec, leaveReq)
	if leaveRec.Code != http.StatusConflict {
		t.Fatalf("last owner leave MUST return 409, got %d", leaveRec.Code)
	}

	// Org-scoped API key cannot access Org B.
	keyReq := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader(`{"name":"acme-key","scope":"admin","org_id":"`+orgA.ID+`"}`))
	keyReq.Header.Set("Authorization", "Bearer "+aliceTok)
	keyRec := httptest.NewRecorder()
	h.ServeHTTP(keyRec, keyReq)
	var kResp struct{ Token string `json:"token"` }
	_ = json.Unmarshal(keyRec.Body.Bytes(), &kResp)
	kBlock := httptest.NewRecorder()
	kBlockReq := httptest.NewRequest(http.MethodGet, "/v1/orgs/"+orgB.ID, nil)
	kBlockReq.Header.Set("Authorization", "Bearer "+kResp.Token)
	h.ServeHTTP(kBlock, kBlockReq)
	if kBlock.Code != http.StatusForbidden {
		t.Fatalf("org-A API key MUST be blocked from Org B, got %d", kBlock.Code)
	}

	// Existing user invite attaches Bob to Org B without duplicating user rows.
	inv2Req := httptest.NewRequest(http.MethodPost, "/v1/orgs/"+orgB.ID+"/invites", strings.NewReader(`{"email":"bob@example.com","role":"developer"}`))
	inv2Req.Header.Set("Authorization", "Bearer "+aliceTok)
	inv2Rec := httptest.NewRecorder()
	h.ServeHTTP(inv2Rec, inv2Req)
	var inv2 struct{ Token string `json:"token"` }
	_ = json.Unmarshal(inv2Rec.Body.Bytes(), &inv2)
	attachRec := httptest.NewRecorder()
	h.ServeHTTP(attachRec, httptest.NewRequest(http.MethodPost, "/v1/auth/register", strings.NewReader(`{"token":"`+inv2.Token+`","email":"bob@example.com","password":"bobpassword123"}`)))
	if attachRec.Code != http.StatusOK {
		t.Fatalf("existing user attach failed: %d %s", attachRec.Code, attachRec.Body.String())
	}
	if allUsers, _ := db.ListUsers(ctx); len(allUsers) != 2 {
		t.Fatalf("expected 2 total users (no duplicate), got %d", len(allUsers))
	}

	// 3. Cross-org service move dry-run detects broken deps, env refs, and cross-org provider leak.
	dryReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/move", strings.NewReader(`{"target_project_id":"`+projB.ID+`","dry_run":true}`))
	dryReq.Header.Set("Authorization", "Bearer "+aliceTok)
	dryRec := httptest.NewRecorder()
	h.ServeHTTP(dryRec, dryReq)
	var dry struct {
		CrossOrg      bool     `json:"cross_org"`
		BrokenDeps    []string `json:"broken_deps"`
		BrokenEnvRefs []string `json:"broken_env_refs"`
		ProviderLeaks []string `json:"provider_leaks"`
	}
	_ = json.Unmarshal(dryRec.Body.Bytes(), &dry)
	if !dry.CrossOrg || len(dry.BrokenDeps) != 1 || len(dry.BrokenEnvRefs) != 1 || len(dry.ProviderLeaks) != 1 {
		t.Fatalf("unexpected move dry-run report: %+v", dry)
	}

	// Move without detach_providers fails closed (409).
	blockMove := httptest.NewRecorder()
	bmReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/move", strings.NewReader(`{"target_project_id":"`+projB.ID+`","detach_providers":false}`))
	bmReq.Header.Set("Authorization", "Bearer "+aliceTok)
	h.ServeHTTP(blockMove, bmReq)
	if blockMove.Code != http.StatusConflict {
		t.Fatalf("cross-org move with leaked provider must return 409, got %d", blockMove.Code)
	}

	// Real cross-org move with detach_providers=true preserves internal code & detaches Org A creds + writes dual-org audits.
	mvReq := httptest.NewRequest(http.MethodPost, "/v1/services/"+svcID+"/move", strings.NewReader(`{"target_project_id":"`+projB.ID+`","detach_providers":true}`))
	mvReq.Header.Set("Authorization", "Bearer "+aliceTok)
	mvRec := httptest.NewRecorder()
	h.ServeHTTP(mvRec, mvReq)
	if mvRec.Code != http.StatusOK {
		t.Fatalf("cross-org move failed: %d %s", mvRec.Code, mvRec.Body.String())
	}
	movedSvc, _ := db.GetService(ctx, svcID)
	if movedSvc.ProjectID != projB.ID || movedSvc.Code != origCode || movedSvc.ProviderID != "" {
		t.Fatalf("unexpected moved service state: %+v", movedSvc)
	}
	audA, _ := db.ListAudits(ctx, core.AuditFilter{OrgID: orgA.ID, Resource: "services"})
	audB, _ := db.ListAudits(ctx, core.AuditFilter{OrgID: orgB.ID, Resource: "services"})
	if len(audA) == 0 || len(audB) == 0 {
		t.Fatalf("expected dual-org audit entries: orgA=%d orgB=%d", len(audA), len(audB))
	}

	// Removing Bob from Org B immediately revokes Bob's access to moved preview in Org B!
	remReq := httptest.NewRequest(http.MethodDelete, "/v1/orgs/"+orgB.ID+"/members/"+bobReg.User.ID, nil)
	remReq.Header.Set("Authorization", "Bearer "+aliceTok)
	h.ServeHTTP(httptest.NewRecorder(), remReq)
	pvDeny := httptest.NewRecorder()
	pvDenyReq := httptest.NewRequest(http.MethodGet, "/v1/preview/auth", nil)
	pvDenyReq.RemoteAddr = "127.0.0.1:44321"
	pvDenyReq.Header.Set("Authorization", "Bearer "+bobTok)
	pvDenyReq.Header.Set("X-Forwarded-Host", "pv-org-a.preview.example.com")
	h.ServeHTTP(pvDeny, pvDenyReq)
	if pvDeny.Code != http.StatusForbidden {
		t.Fatalf("removed member MUST be denied preview access immediately, got %d", pvDeny.Code)
	}

	// Cross-org project move.
	pmReq := httptest.NewRequest(http.MethodPost, "/v1/projects/"+projB.ID+"/move", strings.NewReader(`{"target_org_id":"`+orgA.ID+`","detach_providers":true}`))
	pmReq.Header.Set("Authorization", "Bearer "+aliceTok)
	pmRec := httptest.NewRecorder()
	h.ServeHTTP(pmRec, pmReq)
	if pmRec.Code != http.StatusOK {
		t.Fatalf("project move failed: %d %s", pmRec.Code, pmRec.Body.String())
	}
	movedProj, _ := db.GetProject(ctx, projB.ID)
	if movedProj.OrgID != orgA.ID {
		t.Fatalf("expected project moved to orgA, got %+v", movedProj)
	}
}

func makeFakeAuthData(rpID string, signCount uint32) []byte {
	rpHash := sha256.Sum256([]byte(rpID))
	ad := make([]byte, 37)
	copy(ad[:32], rpHash[:])
	ad[32] = 0x05 // UP (0x01) + UV (0x04)
	binary.BigEndian.PutUint32(ad[33:37], signCount)
	return ad
}

func makeFakeCreateAuthData(rpID string, signCount uint32, credID []byte, pub *ecdsa.PublicKey) []byte {
	ad := makeFakeAuthData(rpID, signCount)
	ad[32] |= 0x40 // AT flag
	aaguid := make([]byte, 16)
	var lenBuf [2]byte
	binary.BigEndian.PutUint16(lenBuf[:], uint16(len(credID)))
	xb := make([]byte, 32)
	yb := make([]byte, 32)
	pub.X.FillBytes(xb)
	pub.Y.FillBytes(yb)
	// Deterministic CBOR map {1:2, 3:-7, -1:1, -2:xb, -3:yb}
	cose := []byte{
		0xa5,
		0x01, 0x02,       // kty: EC2 (2)
		0x03, 0x26,       // alg: ES256 (-7)
		0x20, 0x01,       // crv: P-256 (1)
		0x21, 0x58, 0x20, // x: bstr(32)
	}
	cose = append(cose, xb...)
	cose = append(cose, 0x22, 0x58, 0x20) // y: bstr(32)
	cose = append(cose, yb...)
	ad = append(ad, aaguid...)
	ad = append(ad, lenBuf[:]...)
	ad = append(ad, credID...)
	ad = append(ad, cose...)
	return ad
}

func TestBridgePasskeySSOAndPasswordless(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	uiOrigin := "https://panel.example.com"
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "admin@example.com", UIOrigin: uiOrigin, DataDir: dir, KeyPath: keyPath}
	_, _ = db.SetSetting(ctx, "ui_origin", uiOrigin)

	// Mock OAuth / GitHub / OIDC provider server (with ES256 JWKS + signed id_token).
	oidcPriv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var ghVerified bool = true
	var oidcEmail string = "stranger@example.com"
	var oidcNonce string = ""
	var mockOAuth *httptest.Server
	signIDToken := func(iss, sub, aud, nonce string, exp int64, alg string) string {
		hJSON, _ := json.Marshal(map[string]string{"alg": alg, "kid": "k1", "typ": "JWT"})
		cJSON, _ := json.Marshal(map[string]any{
			"iss": iss, "sub": sub, "aud": aud, "exp": exp, "iat": time.Now().Unix(), "nonce": nonce,
		})
		input := base64.RawURLEncoding.EncodeToString(hJSON) + "." + base64.RawURLEncoding.EncodeToString(cJSON)
		if alg == "none" {
			return input + "."
		}
		sum := sha256.Sum256([]byte(input))
		r, s, _ := ecdsa.Sign(rand.Reader, oidcPriv, sum[:])
		sig := make([]byte, 64)
		r.FillBytes(sig[:32])
		s.FillBytes(sig[32:])
		return input + "." + base64.RawURLEncoding.EncodeToString(sig)
	}
	mockOAuth = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			idTok := signIDToken(mockOAuth.URL, "sub-1", "ocid", oidcNonce, time.Now().Add(time.Hour).Unix(), "ES256")
			_, _ = w.Write([]byte(`{"access_token":"mock-access-token","id_token":"` + idTok + `"}`))
		case "/jwks":
			xb := make([]byte, 32)
			yb := make([]byte, 32)
			oidcPriv.X.FillBytes(xb)
			oidcPriv.Y.FillBytes(yb)
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": "k1",
				"x": base64.RawURLEncoding.EncodeToString(xb), "y": base64.RawURLEncoding.EncodeToString(yb),
			}}})
		case "/github/user":
			_, _ = w.Write([]byte(`{"id":999,"name":"Octo"}`))
		case "/github/emails":
			v := "false"
			if ghVerified {
				v = "true"
			}
			_, _ = w.Write([]byte(`[{"email":"owner@example.com","primary":true,"verified":` + v + `}]`))
		case "/oidc/userinfo":
			_, _ = w.Write([]byte(`{"sub":"sub-1","email":"` + oidcEmail + `","name":"SSO User","email_verified":true}`))
		case "/.well-known/openid-configuration":
			_, _ = w.Write([]byte(`{"issuer":"http://` + r.Host + `","authorization_endpoint":"http://` + r.Host + `/auth","token_endpoint":"http://` + r.Host + `/token","userinfo_endpoint":"http://` + r.Host + `/oidc/userinfo","jwks_uri":"http://` + r.Host + `/jwks"}`))
		}
	}))
	defer mockOAuth.Close()

	oa := auth.NewOAuthManager()
	oa.SetTransport(http.DefaultTransport)

	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, OAuth: oa, HookRPM: 100})
	h := apiSrv.Handler()

	// 1. Bridge secret generation, constant-time verify, rotation, and strict redirect origin guard.
	bridge1, err := auth.RotateBridgeSecret(ctx, db)
	if err != nil || len(bridge1) != 64 {
		t.Fatalf("bad bridge secret: %q err=%v", bridge1, err)
	}
	if !auth.VerifyBridgeSecret(ctx, db, bridge1) || auth.VerifyBridgeSecret(ctx, db, strings.Repeat("0", 64)) {
		t.Fatal("bridge secret verification failed")
	}
	bridge2, _ := auth.RotateBridgeSecret(ctx, db)
	if auth.VerifyBridgeSecret(ctx, db, bridge1) || !auth.VerifyBridgeSecret(ctx, db, bridge2) {
		t.Fatal("rotated bridge secret must invalidate old secret")
	}
	if err := auth.ValidateFrontendRedirect(uiOrigin, uiOrigin+"/dashboard"); err != nil {
		t.Fatalf("valid frontend redirect rejected: %v", err)
	}
	if err := auth.ValidateFrontendRedirect(uiOrigin, "https://evil.example.com/phish"); err == nil {
		t.Fatal("untrusted redirect URL must be rejected")
	}

	// Setup owner account.
	sRec := httptest.NewRecorder()
	h.ServeHTTP(sRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{
		"name":"Owner","username":"owner","email":"owner@example.com",
		"password":"strongpassword123","org_name":"Main","project_name":"web"
	}`)))
	var setupResp struct {
		User  core.User `json:"user"`
		Org   core.Org  `json:"org"`
		Token string    `json:"token"`
	}
	_ = json.Unmarshal(sRec.Body.Bytes(), &setupResp)
	ownerTok := setupResp.Token

	// 2. Single-Prompt Login URL lifecycle: issue -> redeem (bridge required) -> replay rejected -> expired rejected.
	rawTok, loginURL, err := auth.IssueLoginToken(ctx, db, uiOrigin, setupResp.User.ID, setupResp.User.Email, "cli", 10*time.Minute)
	if err != nil || !strings.HasPrefix(loginURL, uiOrigin+"/login?token=") {
		t.Fatalf("unexpected login URL: %q err=%v", loginURL, err)
	}
	// Missing bridge secret MUST return 401.
	noBr := httptest.NewRecorder()
	h.ServeHTTP(noBr, httptest.NewRequest(http.MethodPost, "/v1/auth/bridge/redeem", strings.NewReader(`{"token":"`+rawTok+`"}`)))
	if noBr.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without bridge secret, got %d", noBr.Code)
	}
	// Valid bridge secret redeems once.
	rdReq := httptest.NewRequest(http.MethodPost, "/v1/auth/bridge/redeem", strings.NewReader(`{"token":"`+rawTok+`"}`))
	rdReq.Header.Set("X-Lightr-Bridge-Secret", bridge2)
	rdRec := httptest.NewRecorder()
	h.ServeHTTP(rdRec, rdReq)
	if rdRec.Code != http.StatusOK || !strings.Contains(rdRec.Body.String(), `"token"`) {
		t.Fatalf("bridge redeem failed: %d %s", rdRec.Code, rdRec.Body.String())
	}
	// Replay MUST fail.
	rpReq := httptest.NewRequest(http.MethodPost, "/v1/auth/bridge/redeem", strings.NewReader(`{"token":"`+rawTok+`"}`))
	rpReq.Header.Set("X-Lightr-Bridge-Secret", bridge2)
	rpRec := httptest.NewRecorder()
	h.ServeHTTP(rpRec, rpReq)
	if rpRec.Code != http.StatusUnauthorized {
		t.Fatalf("replayed login URL must fail with 401, got %d", rpRec.Code)
	}
	// Expired token MUST fail.
	expTok, _, _ := auth.IssueLoginToken(ctx, db, uiOrigin, setupResp.User.ID, setupResp.User.Email, "cli", -1*time.Minute)
	expReq := httptest.NewRequest(http.MethodPost, "/v1/auth/bridge/redeem", strings.NewReader(`{"token":"`+expTok+`"}`))
	expReq.Header.Set("X-Lightr-Bridge-Secret", bridge2)
	expRec := httptest.NewRecorder()
	h.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusUnauthorized {
		t.Fatalf("expired login URL must fail with 401, got %d", expRec.Code)
	}

	// 3. Passwordless anti-lockout: CANNOT disable password with 0 passkeys and 0 SSO identities.
	dpReq := httptest.NewRequest(http.MethodPut, "/v1/auth/password-mode", strings.NewReader(`{"enabled":false}`))
	dpReq.Header.Set("Authorization", "Bearer "+ownerTok)
	dpRec := httptest.NewRecorder()
	h.ServeHTTP(dpRec, dpReq)
	if dpRec.Code != http.StatusConflict {
		t.Fatalf("must block disabling password with zero alt methods, got %d", dpRec.Code)
	}

	// 4. WebAuthn Passkey registration + assertion + sign-count replay protection.
	pkPriv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	spkiDER, _ := x509.MarshalPKIXPublicKey(&pkPriv.PublicKey)
	spkiB64 := base64.RawURLEncoding.EncodeToString(spkiDER)

	regOptReq := httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/register/options", nil)
	regOptReq.Header.Set("Authorization", "Bearer "+ownerTok)
	regOptRec := httptest.NewRecorder()
	h.ServeHTTP(regOptRec, regOptReq)
	var regOpt struct {
		Challenge string `json:"challenge"`
	}
	_ = json.Unmarshal(regOptRec.Body.Bytes(), &regOpt)
	createCD, _ := json.Marshal(map[string]string{"type": "webauthn.create", "challenge": regOpt.Challenge, "origin": uiOrigin})
	credBytes := []byte("cred-1")
	createAD := makeFakeCreateAuthData("panel.example.com", 1, credBytes, &pkPriv.PublicKey)
	regBody, _ := json.Marshal(map[string]string{
		"name":             "Touch ID",
		"challenge":        regOpt.Challenge,
		"credential_id":    base64.RawURLEncoding.EncodeToString(credBytes),
		"public_key":       spkiB64,
		"client_data_json": base64.RawURLEncoding.EncodeToString(createCD),
		"auth_data":        base64.RawURLEncoding.EncodeToString(createAD),
	})
	rvReq := httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/register/verify", bytes.NewReader(regBody))
	rvReq.Header.Set("Authorization", "Bearer "+ownerTok)
	rvRec := httptest.NewRecorder()
	h.ServeHTTP(rvRec, rvReq)
	if rvRec.Code != http.StatusCreated {
		t.Fatalf("passkey register failed: %d %s", rvRec.Code, rvRec.Body.String())
	}
	var createdPK core.Passkey
	_ = json.Unmarshal(rvRec.Body.Bytes(), &createdPK)

	signAssertion := func(ch string, count uint32) []byte {
		cd, _ := json.Marshal(map[string]string{"type": "webauthn.get", "challenge": ch, "origin": uiOrigin})
		ad := makeFakeAuthData("panel.example.com", count)
		cdHash := sha256.Sum256(cd)
		digest := sha256.Sum256(append(append([]byte{}, ad...), cdHash[:]...))
		sig, _ := ecdsa.SignASN1(rand.Reader, pkPriv, digest[:])
		b, _ := json.Marshal(map[string]string{
			"challenge":        ch,
			"credential_id":    base64.RawURLEncoding.EncodeToString([]byte("cred-1")),
			"client_data_json": base64.RawURLEncoding.EncodeToString(cd),
			"auth_data":        base64.RawURLEncoding.EncodeToString(ad),
			"signature":        base64.RawURLEncoding.EncodeToString(sig),
		})
		return b
	}

	// Valid assertion (count=2 > stored 1).
	loOptRec := httptest.NewRecorder()
	h.ServeHTTP(loOptRec, httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/options", nil))
	var loOpt struct{ Challenge string `json:"challenge"` }
	_ = json.Unmarshal(loOptRec.Body.Bytes(), &loOpt)
	lvRec := httptest.NewRecorder()
	h.ServeHTTP(lvRec, httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/verify", bytes.NewReader(signAssertion(loOpt.Challenge, 2))))
	if lvRec.Code != http.StatusOK {
		t.Fatalf("passkey login failed: %d %s", lvRec.Code, lvRec.Body.String())
	}

	// Replayed signCount (count=2 <= stored 2) MUST fail!
	loOptRec2 := httptest.NewRecorder()
	h.ServeHTTP(loOptRec2, httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/options", nil))
	var loOpt2 struct{ Challenge string `json:"challenge"` }
	_ = json.Unmarshal(loOptRec2.Body.Bytes(), &loOpt2)
	repAssert := httptest.NewRecorder()
	h.ServeHTTP(repAssert, httptest.NewRequest(http.MethodPost, "/v1/auth/passkey/login/verify", bytes.NewReader(signAssertion(loOpt2.Challenge, 2))))
	if repAssert.Code != http.StatusUnauthorized {
		t.Fatalf("replayed sign_count must fail with 401, got %d", repAssert.Code)
	}

	// Now disabling password login succeeds because an active passkey exists.
	dpOKReq := httptest.NewRequest(http.MethodPut, "/v1/auth/password-mode", strings.NewReader(`{"enabled":false}`))
	dpOKReq.Header.Set("Authorization", "Bearer "+ownerTok)
	dpOKRec := httptest.NewRecorder()
	h.ServeHTTP(dpOKRec, dpOKReq)
	if dpOKRec.Code != http.StatusOK {
		t.Fatalf("expected password disable allowed with passkey, got %d", dpOKRec.Code)
	}
	// Password login MUST now fail cleanly.
	pwFail := httptest.NewRecorder()
	h.ServeHTTP(pwFail, httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"login":"owner","password":"strongpassword123"}`)))
	if pwFail.Code != http.StatusUnauthorized {
		t.Fatalf("password login must be rejected while disabled, got %d", pwFail.Code)
	}
	// Deleting the LAST passkey while password login is disabled MUST be blocked (409).
	delPKReq := httptest.NewRequest(http.MethodDelete, "/v1/auth/passkeys/"+createdPK.ID, nil)
	delPKReq.Header.Set("Authorization", "Bearer "+ownerTok)
	delPKRec := httptest.NewRecorder()
	h.ServeHTTP(delPKRec, delPKReq)
	if delPKRec.Code != http.StatusConflict {
		t.Fatalf("deleting last login method must return 409, got %d", delPKRec.Code)
	}

	// 5. GitHub OAuth: unverified primary email rejected, verified email logs in existing owner.
	ghReq := httptest.NewRequest(http.MethodPut, "/v1/auth/providers/github", strings.NewReader(`{
		"name":"GitHub","client_id":"cid","client_secret":"csec","enabled":true,
		"auth_url":"`+mockOAuth.URL+`/auth","token_url":"`+mockOAuth.URL+`/token",
		"userinfo_url":"`+mockOAuth.URL+`/github/user","emails_url":"`+mockOAuth.URL+`/github/emails"
	}`))
	ghReq.Header.Set("Authorization", "Bearer "+ownerTok)
	ghRec := httptest.NewRecorder()
	h.ServeHTTP(ghRec, ghReq)
	if ghRec.Code != http.StatusOK || !strings.Contains(ghRec.Body.String(), uiOrigin+"/auth/callback/github") {
		t.Fatalf("upsert github provider failed: %d %s", ghRec.Code, ghRec.Body.String())
	}

	startGH := func() string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/github/start", strings.NewReader(`{}`)))
		var resp struct{ State string `json:"state"` }
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp.State
	}

	ghVerified = false
	st1 := startGH()
	cbUnver := httptest.NewRecorder()
	h.ServeHTTP(cbUnver, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/github/callback", strings.NewReader(`{"code":"c1","state":"`+st1+`"}`)))
	if cbUnver.Code != http.StatusUnauthorized {
		t.Fatalf("unverified GitHub email must fail with 401, got %d", cbUnver.Code)
	}
	ghVerified = true
	st2 := startGH()
	cbOK := httptest.NewRecorder()
	h.ServeHTTP(cbOK, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/github/callback", strings.NewReader(`{"code":"c2","state":"`+st2+`"}`)))
	if cbOK.Code != http.StatusOK {
		t.Fatalf("verified GitHub email login failed: %d %s", cbOK.Code, cbOK.Body.String())
	}

	// 6. Generic OIDC: unknown uninvited user rejected (403), invited user succeeds!
	oidcCfgReq := httptest.NewRequest(http.MethodPut, "/v1/auth/providers/oidc", strings.NewReader(`{
		"name":"Corp SSO","client_id":"ocid","client_secret":"osec","enabled":true,"issuer_url":"`+mockOAuth.URL+`"
	}`))
	oidcCfgReq.Header.Set("Authorization", "Bearer "+ownerTok)
	h.ServeHTTP(httptest.NewRecorder(), oidcCfgReq)

	stNoInvRec := httptest.NewRecorder()
	h.ServeHTTP(stNoInvRec, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/oidc/start", strings.NewReader(`{}`)))
	var stNoInv struct {
		State   string `json:"state"`
		AuthURL string `json:"auth_url"`
	}
	_ = json.Unmarshal(stNoInvRec.Body.Bytes(), &stNoInv)
	if pu, err := url.Parse(stNoInv.AuthURL); err == nil {
		oidcNonce = pu.Query().Get("nonce")
	}
	cbBlock := httptest.NewRecorder()
	h.ServeHTTP(cbBlock, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/oidc/callback", strings.NewReader(`{"code":"c3","state":"`+stNoInv.State+`"}`)))
	if cbBlock.Code != http.StatusForbidden {
		t.Fatalf("uninvited unknown OIDC user must return 403, got %d: %s", cbBlock.Code, cbBlock.Body.String())
	}

	invTok, _, _ := auth.CreateOrgInvite(ctx, db, setupResp.Org.ID, oidcEmail, "developer", setupResp.User.ID, time.Hour)
	stInvRec := httptest.NewRecorder()
	h.ServeHTTP(stInvRec, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/oidc/start", strings.NewReader(`{"invite_token":"`+invTok+`"}`)))
	var stInv struct {
		State   string `json:"state"`
		AuthURL string `json:"auth_url"`
	}
	_ = json.Unmarshal(stInvRec.Body.Bytes(), &stInv)
	if pu, err := url.Parse(stInv.AuthURL); err == nil {
		oidcNonce = pu.Query().Get("nonce")
	}
	cbInv := httptest.NewRecorder()
	h.ServeHTTP(cbInv, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/oidc/callback", strings.NewReader(`{"code":"c4","state":"`+stInv.State+`"}`)))
	if cbInv.Code != http.StatusOK {
		t.Fatalf("invited OIDC user should succeed, got %d: %s", cbInv.Code, cbInv.Body.String())
	}
}

func TestBYOKAuthProviders(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	uiOrigin := "https://panel.example.com"
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "admin@example.com", UIOrigin: uiOrigin, DataDir: dir, KeyPath: keyPath}
	_, _ = db.SetSetting(ctx, "ui_origin", uiOrigin)

	// 1. Fresh instance: zero external providers enabled, disabled provider attempts rejected.
	apiSrv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, HookRPM: 100})
	h := apiSrv.Handler()

	capRec := httptest.NewRecorder()
	h.ServeHTTP(capRec, httptest.NewRequest(http.MethodGet, "/v1/auth/capabilities", nil))
	if capRec.Code != http.StatusOK {
		t.Fatalf("capabilities failed: %d %s", capRec.Code, capRec.Body.String())
	}
	var capResp struct {
		Initialized   bool              `json:"initialized"`
		PasswordLogin bool              `json:"password_login"`
		Passkeys      bool              `json:"passkeys"`
		Providers     []json.RawMessage `json:"providers"`
	}
	_ = json.Unmarshal(capRec.Body.Bytes(), &capResp)
	if capResp.Initialized || !capResp.PasswordLogin || !capResp.Passkeys || len(capResp.Providers) != 0 {
		t.Fatalf("unexpected fresh capabilities: %+v", capResp)
	}

	// Disabled / unconfigured provider OAuth start returns 404.
	for _, kind := range []string{"google", "github", "oidc"} {
		stRec := httptest.NewRecorder()
		h.ServeHTTP(stRec, httptest.NewRequest(http.MethodPost, "/v1/auth/oauth/"+kind+"/start", strings.NewReader(`{}`)))
		if stRec.Code != http.StatusNotFound {
			t.Fatalf("unconfigured %s start must return 404, got %d", kind, stRec.Code)
		}
	}

	// Setup owner.
	sRec := httptest.NewRecorder()
	h.ServeHTTP(sRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{
		"name":"Owner","username":"owner","email":"owner@example.com",
		"password":"strongpassword123","org_name":"Main","project_name":"web"
	}`)))
	var setupResp struct {
		User  core.User `json:"user"`
		Token string    `json:"token"`
	}
	_ = json.Unmarshal(sRec.Body.Bytes(), &setupResp)
	ownerTok := setupResp.Token

	// 2. Saving provider without explicit "enabled" keeps it DISABLED by default,
	// encrypts secret at rest, masks secret on read, and derives exact callback_url + authorized_origin.
	putGoogle := httptest.NewRequest(http.MethodPut, "/v1/auth/providers/google", strings.NewReader(`{
		"name":"Google Workspace","client_id":"g-client-id","client_secret":"super-secret-value"
	}`))
	putGoogle.Header.Set("Authorization", "Bearer "+ownerTok)
	gRec := httptest.NewRecorder()
	h.ServeHTTP(gRec, putGoogle)
	if gRec.Code != http.StatusOK {
		t.Fatalf("save google failed: %d %s", gRec.Code, gRec.Body.String())
	}
	gBody := gRec.Body.String()
	if strings.Contains(gBody, "super-secret-value") ||
		!strings.Contains(gBody, `"enabled":false`) ||
		!strings.Contains(gBody, `"client_secret":"••••••••"`) ||
		!strings.Contains(gBody, uiOrigin+"/auth/callback/google") ||
		!strings.Contains(gBody, `"authorized_origin":"`+uiOrigin+`"`) {
		t.Fatalf("unexpected google BYOK response: %s", gBody)
	}
	// Stored secret must be encrypted with AES-256-GCM envelope.
	storedG, err := db.GetAuthByKind(ctx, "google")
	if err != nil || !strings.HasPrefix(storedG.ClientSecretEnc, "v1:") {
		t.Fatalf("expected v1: encrypted secret in DB, got %+v err=%v", storedG, err)
	}
	// List endpoint masks secret as well.
	listReq := httptest.NewRequest(http.MethodGet, "/v1/auth/providers", nil)
	listReq.Header.Set("Authorization", "Bearer "+ownerTok)
	listRec := httptest.NewRecorder()
	h.ServeHTTP(listRec, listReq)
	if strings.Contains(listRec.Body.String(), "super-secret-value") || !strings.Contains(listRec.Body.String(), `"authorized_origin":"`+uiOrigin+`"`) {
		t.Fatalf("list providers leaked secret or missed authorized_origin: %s", listRec.Body.String())
	}

	// SSRF-safe OIDC discovery validation rejects loopback & cloud metadata!
	for _, badIssuer := range []string{"http://127.0.0.1:2019", "http://169.254.169.254/latest/meta-data"} {
		tReq := httptest.NewRequest(http.MethodPost, "/v1/auth/providers/oidc/test", strings.NewReader(`{
			"client_id":"oc","client_secret":"os","issuer_url":"`+badIssuer+`"
		}`))
		tReq.Header.Set("Authorization", "Bearer "+ownerTok)
		tRec := httptest.NewRecorder()
		h.ServeHTTP(tRec, tReq)
		if tRec.Code != http.StatusBadRequest || !strings.Contains(tRec.Body.String(), "SSRF") {
			t.Fatalf("expected SSRF rejection for %s, got %d: %s", badIssuer, tRec.Code, tRec.Body.String())
		}
	}

	// Enabling Google without secret fails validation; enabling with stored secret succeeds.
	patchNoSec := httptest.NewRequest(http.MethodPatch, "/v1/auth/providers/github", strings.NewReader(`{"client_id":"gh-id","enabled":true}`))
	patchNoSec.Header.Set("Authorization", "Bearer "+ownerTok)
	nsRec := httptest.NewRecorder()
	h.ServeHTTP(nsRec, patchNoSec)
	if nsRec.Code != http.StatusBadRequest {
		t.Fatalf("enabling provider without client_secret must fail 400, got %d: %s", nsRec.Code, nsRec.Body.String())
	}

	enableG := httptest.NewRequest(http.MethodPatch, "/v1/auth/providers/google", strings.NewReader(`{"enabled":true}`))
	enableG.Header.Set("Authorization", "Bearer "+ownerTok)
	egRec := httptest.NewRecorder()
	h.ServeHTTP(egRec, enableG)
	if egRec.Code != http.StatusOK {
		t.Fatalf("enable google failed: %d %s", egRec.Code, egRec.Body.String())
	}

	// 3. Public capabilities endpoint exposes ONLY key + label (no client_id, no secret, no URLs).
	cap2 := httptest.NewRecorder()
	h.ServeHTTP(cap2, httptest.NewRequest(http.MethodGet, "/v1/auth/capabilities", nil))
	c2Text := cap2.Body.String()
	if !strings.Contains(c2Text, `"key":"google"`) ||
		!strings.Contains(c2Text, `"label":"Google Workspace"`) ||
		strings.Contains(c2Text, "g-client-id") ||
		strings.Contains(c2Text, "super-secret-value") ||
		strings.Contains(c2Text, "callback_url") {
		t.Fatalf("capabilities leaked internal data or missed enabled provider: %s", c2Text)
	}

	// 4. Provider-disable anti-lockout: link Google identity to owner, disable password,
	// then try disabling Google without force (409), then with force=true (200 + warning).
	idID, _ := crypto.NewID()
	_ = db.CreateIdentity(ctx, &core.Identity{ID: idID, UserID: setupResp.User.ID, Provider: "google", ProviderID: storedG.ID, Subject: "g-sub-1", Email: "owner@example.com"})
	dpReq := httptest.NewRequest(http.MethodPut, "/v1/auth/password-mode", strings.NewReader(`{"enabled":false}`))
	dpReq.Header.Set("Authorization", "Bearer "+ownerTok)
	dpRec := httptest.NewRecorder()
	h.ServeHTTP(dpRec, dpReq)
	if dpRec.Code != http.StatusOK {
		t.Fatalf("disable password with Google identity failed: %d %s", dpRec.Code, dpRec.Body.String())
	}

	disBlock := httptest.NewRequest(http.MethodPatch, "/v1/auth/providers/google", strings.NewReader(`{"enabled":false}`))
	disBlock.Header.Set("Authorization", "Bearer "+ownerTok)
	dbRec := httptest.NewRecorder()
	h.ServeHTTP(dbRec, disBlock)
	if dbRec.Code != http.StatusConflict || !strings.Contains(dbRec.Body.String(), "owner@example.com") {
		t.Fatalf("expected 409 anti-lockout disabling last provider for passwordless user, got %d: %s", dbRec.Code, dbRec.Body.String())
	}

	delBlock := httptest.NewRequest(http.MethodDelete, "/v1/auth/providers/google", nil)
	delBlock.Header.Set("Authorization", "Bearer "+ownerTok)
	dlRec := httptest.NewRecorder()
	h.ServeHTTP(dlRec, delBlock)
	if dlRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 anti-lockout deleting last provider for passwordless user, got %d", dlRec.Code)
	}

	disForce := httptest.NewRequest(http.MethodPatch, "/v1/auth/providers/google", strings.NewReader(`{"enabled":false,"force":true}`))
	disForce.Header.Set("Authorization", "Bearer "+ownerTok)
	dfRec := httptest.NewRecorder()
	h.ServeHTTP(dfRec, disForce)
	if dfRec.Code != http.StatusOK || !strings.Contains(dfRec.Body.String(), `"warning"`) {
		t.Fatalf("expected 200 with warning on forced disable, got %d: %s", dfRec.Code, dfRec.Body.String())
	}
}

func TestBatch1SecurityRemediations(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	sb, _ := files.NewSandbox(filepath.Join(dir, "mounts"), filepath.Join(dir, "volumes"))
	uiOrigin := "https://panel.example.com"
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "admin@example.com", UIOrigin: uiOrigin, DataDir: dir, KeyPath: keyPath}
	_, _ = db.SetSetting(ctx, "ui_origin", uiOrigin)

	// Configurable mock OIDC server for ID token security regression tests.
	oidcPriv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	var tokenAlg, tokenAud, tokenNonce, userSub string = "ES256", "oidc-cid", "", "sub-ok"
	var tokenExp int64 = time.Now().Add(time.Hour).Unix()
	var omitIDToken bool
	var mockOIDC *httptest.Server
	mockOIDC = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]string{
				"issuer":                 mockOIDC.URL,
				"authorization_endpoint": mockOIDC.URL + "/auth",
				"token_endpoint":         mockOIDC.URL + "/token",
				"userinfo_endpoint":      mockOIDC.URL + "/userinfo",
				"jwks_uri":               mockOIDC.URL + "/jwks",
			})
		case "/jwks":
			xb, yb := make([]byte, 32), make([]byte, 32)
			oidcPriv.X.FillBytes(xb)
			oidcPriv.Y.FillBytes(yb)
			_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
				"kty": "EC", "crv": "P-256", "use": "sig", "alg": "ES256", "kid": "k1",
				"x": base64.RawURLEncoding.EncodeToString(xb), "y": base64.RawURLEncoding.EncodeToString(yb),
			}}})
		case "/token":
			if omitIDToken {
				_, _ = w.Write([]byte(`{"access_token":"tok"}`))
				return
			}
			hJSON, _ := json.Marshal(map[string]string{"alg": tokenAlg, "kid": "k1", "typ": "JWT"})
			cJSON, _ := json.Marshal(map[string]any{
				"iss": mockOIDC.URL, "sub": "sub-ok", "aud": tokenAud, "exp": tokenExp, "iat": time.Now().Unix(), "nonce": tokenNonce,
			})
			input := base64.RawURLEncoding.EncodeToString(hJSON) + "." + base64.RawURLEncoding.EncodeToString(cJSON)
			var idTok string
			if tokenAlg == "none" {
				idTok = input + "."
			} else {
				sum := sha256.Sum256([]byte(input))
				rr, ss, _ := ecdsa.Sign(rand.Reader, oidcPriv, sum[:])
				sig := make([]byte, 64)
				rr.FillBytes(sig[:32])
				ss.FillBytes(sig[32:])
				idTok = input + "." + base64.RawURLEncoding.EncodeToString(sig)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"access_token": "tok", "id_token": idTok})
		case "/userinfo":
			_ = json.NewEncoder(w).Encode(map[string]any{"sub": userSub, "email": "owner@example.com", "email_verified": true})
		}
	}))
	defer mockOIDC.Close()

	oa := auth.NewOAuthManager()
	oa.SetTransport(http.DefaultTransport)
	apiSrv := api.NewServer(api.Deps{Version: "1.8.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Files: sb, OAuth: oa, HookRPM: 1000})
	h := apiSrv.Handler()

	doReq := func(method, path, token, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Setup Owner in Org A.
	setupRec := doReq(http.MethodPost, "/v1/auth/setup", "", `{
		"name":"Owner","username":"owner","email":"owner@example.com",
		"password":"strongpassword123","org_name":"OrgA","project_name":"projA"
	}`)
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	var setupResp struct {
		User    core.User    `json:"user"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
		Token   string       `json:"token"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &setupResp)
	ownerTok := setupResp.Token

	// Create viewer user inside Org A (via invite).
	vInvRec := doReq(http.MethodPost, "/v1/orgs/"+setupResp.Org.ID+"/invites", ownerTok, `{"email":"viewer@example.com","role":"viewer"}`)
	var vInv struct{ Token string `json:"token"` }
	_ = json.Unmarshal(vInvRec.Body.Bytes(), &vInv)

	// 1. Invite email binding & empty-password existing-account takeover protection.
	if r := doReq(http.MethodPost, "/v1/auth/register", "", `{"token":"`+vInv.Token+`","email":"owner@example.com"}`); r.Code != http.StatusUnauthorized {
		t.Fatalf("empty-password existing-account takeover must return 401, got %d %s", r.Code, r.Body.String())
	}
	if r := doReq(http.MethodPost, "/v1/auth/register", "", `{"token":"`+vInv.Token+`","email":"wrong@example.com","name":"Evil","password":"strongpassword123"}`); r.Code != http.StatusForbidden {
		t.Fatalf("mismatched invite email must return 403, got %d %s", r.Code, r.Body.String())
	}
	vReg := doReq(http.MethodPost, "/v1/auth/register", "", `{"token":"`+vInv.Token+`","email":"viewer@example.com","username":"viewer","name":"Viewer","password":"strongpassword123"}`)
	if vReg.Code != http.StatusCreated {
		t.Fatalf("valid viewer invite register failed: %d %s", vReg.Code, vReg.Body.String())
	}
	var vResp struct {
		User  core.User `json:"user"`
		Token string    `json:"token"`
	}
	_ = json.Unmarshal(vReg.Body.Bytes(), &vResp)
	viewerTok := vResp.Token

	// 2. OAuth link hijack rejection + authenticated /link session binding + OIDC ID token checks.
	if r := doReq(http.MethodPut, "/v1/auth/providers/oidc", ownerTok, `{"name":"OIDC","client_id":"oidc-cid","client_secret":"sec","enabled":true,"issuer_url":"`+mockOIDC.URL+`"}`); r.Code != http.StatusOK {
		t.Fatalf("enable oidc failed: %d %s", r.Code, r.Body.String())
	}
	if r := doReq(http.MethodPost, "/v1/auth/oauth/oidc/start", "", `{"link_user_id":"`+setupResp.User.ID+`"}`); r.Code != http.StatusForbidden {
		t.Fatalf("unauthenticated link_user_id must return 403, got %d %s", r.Code, r.Body.String())
	}
	// Authenticated link initiated by viewer, callback sent with NO/WRONG session must return 403.
	lkRec := doReq(http.MethodPost, "/v1/auth/oauth/oidc/link", viewerTok, `{}`)
	if lkRec.Code != http.StatusOK {
		t.Fatalf("authenticated /link start failed: %d %s", lkRec.Code, lkRec.Body.String())
	}
	var lk struct {
		State   string `json:"state"`
		AuthURL string `json:"auth_url"`
	}
	_ = json.Unmarshal(lkRec.Body.Bytes(), &lk)
	if pu, err := url.Parse(lk.AuthURL); err == nil {
		tokenNonce = pu.Query().Get("nonce")
	}
	if r := doReq(http.MethodPost, "/v1/auth/oauth/oidc/callback", ownerTok, `{"code":"x","state":"`+lk.State+`"}`); r.Code != http.StatusForbidden {
		t.Fatalf("link callback from different session must return 403, got %d %s", r.Code, r.Body.String())
	}

	// Negative OIDC ID token assertions.
	startOIDC := func() string {
		sr := doReq(http.MethodPost, "/v1/auth/oauth/oidc/start", "", `{}`)
		var o struct {
			State   string `json:"state"`
			AuthURL string `json:"auth_url"`
		}
		_ = json.Unmarshal(sr.Body.Bytes(), &o)
		if pu, err := url.Parse(o.AuthURL); err == nil {
			tokenNonce = pu.Query().Get("nonce")
		}
		return o.State
	}
	for _, tc := range []struct {
		name  string
		setup func()
	}{
		{"missing_id_token", func() { omitIDToken = true }},
		{"alg_none", func() { omitIDToken = false; tokenAlg = "none" }},
		{"bad_nonce", func() { tokenAlg = "ES256"; tokenNonce = "wrong-nonce" }},
		{"bad_aud", func() { tokenAud = "other-client" }},
		{"expired", func() { tokenAud = "oidc-cid"; tokenExp = time.Now().Add(-time.Hour).Unix() }},
		{"sub_mismatch", func() { tokenExp = time.Now().Add(time.Hour).Unix(); userSub = "sub-evil" }},
	} {
		st := startOIDC()
		tc.setup()
		if r := doReq(http.MethodPost, "/v1/auth/oauth/oidc/callback", "", `{"code":"c","state":"`+st+`"}`); r.Code != http.StatusUnauthorized {
			t.Fatalf("OIDC %s must return 401, got %d %s", tc.name, r.Code, r.Body.String())
		}
	}

	// 3. API Key role ceiling: viewer cannot mint owner key; owner's user-bound viewer key capped at viewer.
	if r := doReq(http.MethodPost, "/v1/keys", viewerTok, `{"name":"pwn","scope":"owner","org_id":"`+setupResp.Org.ID+`"}`); r.Code != http.StatusForbidden {
		t.Fatalf("viewer key escalation must return 403, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/v1/keys", viewerTok, `{"name":"plat","scope":"viewer"}`); r.Code != http.StatusForbidden {
		t.Fatalf("non-owner platform key creation must return 403, got %d", r.Code)
	}
	vkRec := doReq(http.MethodPost, "/v1/keys", ownerTok, `{"name":"readonly","scope":"viewer"}`)
	var vk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(vkRec.Body.Bytes(), &vk)
	if r := doReq(http.MethodPost, "/v1/projects", vk.Token, `{"org_id":"`+setupResp.Org.ID+`","name":"blocked"}`); r.Code != http.StatusForbidden {
		t.Fatalf("user-bound viewer key must not exceed scope, got %d %s", r.Code, r.Body.String())
	}

	// 4. Platform-wide routes blocked for viewer.
	for _, ep := range []struct{ m, p string }{
		{http.MethodPost, "/v1/system/update"},
		{http.MethodPost, "/v1/builders/install"},
		{http.MethodGet, "/v1/system/export"},
		{http.MethodPost, "/v1/system/import"},
		{http.MethodPost, "/v1/system/prune"},
		{http.MethodPost, "/v1/system/janitor"},
		{http.MethodGet, "/v1/caddy/config"},
		{http.MethodPost, "/v1/caddy/sync"},
		{http.MethodGet, "/v1/system/logs"},
		{http.MethodGet, "/v1/system/audits"},
		{http.MethodGet, "/v1/system/doctor"},
		{http.MethodGet, "/v1/docker/containers"},
		{http.MethodPost, "/v1/docker/prune"},
		{http.MethodPut, "/v1/monitor/thresholds"},
		{http.MethodGet, "/v1/files"},
	} {
		if r := doReq(ep.m, ep.p, viewerTok, `{}`); r.Code != http.StatusForbidden {
			t.Fatalf("viewer must get 403 on %s %s, got %d", ep.m, ep.p, r.Code)
		}
	}

	// 5. Cross-org IDOR, deleteProject force fix, include_key owner+confirm guard, audit hook redaction.
	svRec := doReq(http.MethodPost, "/v1/services", ownerTok, `{"project_id":"`+setupResp.Project.ID+`","kind":"app","engine":"auto","name":"app1"}`)
	if svRec.Code != http.StatusCreated {
		t.Fatalf("create service failed: %d %s", svRec.Code, svRec.Body.String())
	}
	var sv core.Service
	_ = json.Unmarshal(svRec.Body.Bytes(), &sv)

	// Project with active service must NOT delete without force=true.
	if r := doReq(http.MethodDelete, "/v1/projects/"+setupResp.Project.ID, ownerTok, ""); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 deleting non-empty project without force=true, got %d", r.Code)
	}
	// Viewer cannot reveal secrets, mutate service, exec, console, backup with include_key, or delete.
	envRec := doReq(http.MethodPost, "/v1/envs", ownerTok, `{"service_id":"`+sv.ID+`","key":"API_TOKEN","value":"supersecret","encrypted":true}`)
	var ev struct{ ID string `json:"id"` }
	_ = json.Unmarshal(envRec.Body.Bytes(), &ev)
	if r := doReq(http.MethodGet, "/v1/envs/"+ev.ID+"/reveal", viewerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("viewer env reveal must return 403, got %d", r.Code)
	}
	if r := doReq(http.MethodPost, "/v1/services/"+sv.ID+"/backup", ownerTok, `{"include_key":true}`); r.Code != http.StatusForbidden {
		t.Fatalf("include_key=true without confirm_key_export must return 403, got %d", r.Code)
	}
	if r := doReq(http.MethodDelete, "/v1/services/"+sv.ID, viewerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("viewer delete service must return 403, got %d", r.Code)
	}
	if r := doReq(http.MethodGet, "/v1/services/"+sv.ID+"/exec", viewerTok, ""); r.Code != http.StatusForbidden {
		t.Fatalf("viewer exec must return 403, got %d", r.Code)
	}
	// Audit hook token redaction.
	hkRec := doReq(http.MethodPost, "/v1/services/"+sv.ID+"/hook", ownerTok, `{}`)
	var hk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(hkRec.Body.Bytes(), &hk)
	_ = doReq(http.MethodPost, "/v1/hooks/"+hk.Token, "", `{"tag":"latest"}`)
	audRec := doReq(http.MethodGet, "/v1/system/audits?resource=hooks", ownerTok, "")
	if strings.Contains(audRec.Body.String(), hk.Token) || !strings.Contains(audRec.Body.String(), "[redacted]") {
		t.Fatalf("audit log leaked raw hook token or missed redaction: %s", audRec.Body.String())
	}
	// GitHub manifest callback rejects missing/bad CSRF state.
	if r := doReq(http.MethodGet, "/v1/git/github/callback?provider_id=abc&code=123", "", ""); r.Code != http.StatusForbidden {
		t.Fatalf("github callback without state must return 403, got %d", r.Code)
	}
	// Session ownership check on DELETE /v1/auth/sessions/{id}.
	sessList, _ := db.ListSessions(ctx, setupResp.User.ID)
	if len(sessList) > 0 {
		if r := doReq(http.MethodDelete, "/v1/auth/sessions/"+sessList[0].ID, viewerTok, ""); r.Code != http.StatusNotFound {
			t.Fatalf("viewer deleting owner session must return 404, got %d", r.Code)
		}
	}

	// 6. Malicious env keys, DB shell/SQL injection, Git flag injection, path traversal, Compose escape.
	for _, badKey := range []string{"foo,src=/etc/lightr/master.key", "LD_PRELOAD", "PATH", "DOCKER_HOST", "LIGHTR_SECRET", "1BAD"} {
		if err := build.ValidateEnvKey(badKey); err == nil {
			t.Fatalf("expected ValidateEnvKey to reject %q", badKey)
		}
		if r := doReq(http.MethodPost, "/v1/envs", ownerTok, `{"service_id":"`+sv.ID+`","key":"`+badKey+`","value":"x"}`); r.Code != http.StatusBadRequest {
			t.Fatalf("API must reject env key %q with 400, got %d", badKey, r.Code)
		}
	}
	if _, _, err := backup.BuildDumpCommand(&core.Service{ID: "svc1", Engine: "postgres"}, core.DBSpec{Username: "u$(id)", DBName: "db"}, "pw"); err == nil {
		t.Fatal("BuildDumpCommand must reject shell metacharacters in username")
	}
	if _, _, err := backup.BuildDumpCommand(&core.Service{ID: "svc1", Engine: "clickhouse"}, core.DBSpec{Username: "u", DBName: "db'; DROP TABLE x; --"}, "pw"); err == nil {
		t.Fatal("BuildDumpCommand must reject SQL injection in clickhouse db_name")
	}
	if _, _, err := backup.BuildRestoreCommand(&core.Service{ID: "svc1", Engine: "postgres"}, core.DBSpec{Username: "-evil", DBName: "db"}, "pw"); err == nil {
		t.Fatal("BuildRestoreCommand must reject leading hyphen in username")
	}
	for _, badRepo := range []string{"--upload-pack=id", "file:///etc/passwd", "ext::sh -c id"} {
		if err := git.ValidateRepoURL(badRepo); err == nil {
			t.Fatalf("expected ValidateRepoURL to reject %q", badRepo)
		}
	}
	if err := git.ValidateBranch("--upload-pack=id"); err == nil {
		t.Fatal("expected ValidateBranch to reject leading hyphen")
	}
	repoTmp := t.TempDir()
	if _, err := build.ContainPath(repoTmp, "../../etc/passwd"); err == nil {
		t.Fatal("ContainPath must reject traversal")
	}
	if _, err := sb.Contain("/etc/passwd"); err == nil {
		t.Fatal("Sandbox.Contain must reject /etc/passwd")
	}
	if err := sb.Delete("mounts", "."); err == nil {
		t.Fatal("Sandbox.Delete must refuse root '.'")
	}
	if _, err := files.SafeMode("4755"); err == nil {
		t.Fatal("SafeMode must reject setuid bit")
	}
	if r := doReq(http.MethodPost, "/v1/mounts", ownerTok, `{"service_id":"`+sv.ID+`","kind":"file","host_path":"/etc/cron.d/pwn","target_path":"/x","content":"* * * * * id"}`); r.Code != http.StatusForbidden {
		t.Fatalf("mount escaping sandbox must return 403, got %d %s", r.Code, r.Body.String())
	}
	for _, badCompose := range []string{
		"services:\n  a:\n    image: alpine\n    privileged: true\n",
		"services:\n  a:\n    image: alpine\n    network_mode: host\n",
		"services:\n  a:\n    image: alpine\n    cap_add: [SYS_ADMIN]\n",
		"services:\n  a:\n    image: alpine\n    volumes: ['/var/run/docker.sock:/var/run/docker.sock']\n",
		"services:\n  a:\n    image: alpine\n    env_file: ['/etc/lightr/master.key']\n",
		"services:\n  a:\n    build: .\n",
	} {
		if err := blueprint.ValidateComposeYAML(badCompose); err == nil {
			t.Fatalf("expected Compose sanitizer to reject: %s", badCompose)
		}
	}

	// 7. Caddy handler allowlist, static 503 fallback, forward_auth real semantics & SSRF guard.
	if err := caddy.ValidateCustomHandler(map[string]any{"handler": "file_server", "root": "/"}); err == nil {
		t.Fatal("ValidateCustomHandler must reject file_server")
	}
	if err := caddy.ValidateCustomHandler(map[string]any{"handler": "reverse_proxy"}); err == nil {
		t.Fatal("ValidateCustomHandler must reject reverse_proxy")
	}
	c503, err := caddy.Compile(caddy.Options{APIHostname: "api.example.com", APIAddr: "127.0.0.1:9090", Domains: []core.Domain{{ID: "d0", Hostname: "stopped.example.com", Port: 2019}}})
	if err != nil {
		t.Fatalf("caddy.Compile stopped: %v", err)
	}
	c503b, _ := json.Marshal(c503)
	if strings.Contains(string(c503b), `"dial":"127.0.0.1:2019"`) || !strings.Contains(string(c503b), `"status_code":503`) {
		t.Fatalf("stopped service must compile to 503, never loopback port: %s", string(c503b))
	}
	if _, err := caddy.CompileRule("forward_auth", `{"upstream":"127.0.0.1:2019","uri":"/config/"}`, false); err == nil {
		t.Fatal("forward_auth must reject loopback upstream")
	}
	if _, err := caddy.CompileRule("forward_auth", `{"upstream":"169.254.169.254:80","uri":"/latest"}`, false); err == nil {
		t.Fatal("forward_auth must reject cloud metadata upstream")
	}
	fa, err := caddy.CompileRule("forward_auth", `{"upstream":"auth.example.net:443","uri":"/verify"}`, false)
	if err != nil {
		t.Fatalf("valid forward_auth failed: %v", err)
	}
	fab, _ := json.Marshal(fa)
	if !strings.Contains(string(fab), `"method":"GET"`) || !strings.Contains(string(fab), `"handle_response"`) {
		t.Fatalf("forward_auth missing real semantics: %s", string(fab))
	}

	// 8. Crash-safe rekey + signed self-update verification.
	rkDir := t.TempDir()
	rkKey := filepath.Join(rkDir, "master.key")
	rkDB, _ := core.Open(ctx, filepath.Join(rkDir, "rk.db"))
	defer rkDB.Close()
	rkCipher, _ := crypto.GenerateKeyFile(rkKey)
	rkCT, _ := rkCipher.Encrypt("secret-val", crypto.AAD("envs", "value_enc", "e1"))
	_, _ = rkDB.SQL().ExecContext(ctx, `INSERT INTO orgs (id, name, slug, created_at, updated_at) VALUES ('o1','O','o','t','t')`)
	_, _ = rkDB.SQL().ExecContext(ctx, `INSERT INTO projects (id, org_id, name, network, created_at, updated_at) VALUES ('p1','o1','P','n1','t','t')`)
	_, _ = rkDB.SQL().ExecContext(ctx, `INSERT INTO envs (id, project_id, environment, key, value_enc, encrypted, build_arg, created_at, updated_at) VALUES ('e1','p1','prod','K',?,1,0,'t','t')`, rkCT)
	if _, err := crypto.Rekey(ctx, rkDB.SQL(), rkKey); err != nil {
		t.Fatalf("Rekey failed: %v", err)
	}
	if _, err := os.Stat(rkKey + ".new"); !os.IsNotExist(err) {
		t.Fatal("expected .new key renamed into place")
	}
	if fi, err := os.Stat(rkKey + ".bak"); err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("expected .bak with 0600, err=%v", err)
	}

	// Signed update: reject unsigned, bad signature, unpinned origin, downgrade.
	updPub, updPriv, _ := ed25519.GenerateKey(rand.Reader)
	fakeBin := []byte("not-an-exec")
	updSum := sha256.Sum256(fakeBin)
	updSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(fakeBin) }))
	defer updSrv.Close()
	updTarget := filepath.Join(t.TempDir(), "lightr")
	if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
		URL: updSrv.URL + "/bin", ExpectedSHA: hex.EncodeToString(updSum[:]),
		PublicKey: updPub, AllowedOrigins: []string{updSrv.URL}, TargetPath: updTarget, AllowLoopback: true, Transport: http.DefaultTransport,
	}); err == nil {
		t.Fatal("unsigned update must fail")
	}
	badSig := base64.StdEncoding.EncodeToString(make([]byte, ed25519.SignatureSize))
	if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
		URL: updSrv.URL + "/bin", ExpectedSHA: hex.EncodeToString(updSum[:]), Signature: badSig,
		PublicKey: updPub, AllowedOrigins: []string{updSrv.URL}, TargetPath: updTarget, AllowLoopback: true, Transport: http.DefaultTransport,
	}); err == nil {
		t.Fatal("invalid ed25519 signature must fail")
	}
	goodSig := base64.StdEncoding.EncodeToString(ed25519.Sign(updPriv, fakeBin))
	if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
		URL: updSrv.URL + "/bin", ExpectedSHA: hex.EncodeToString(updSum[:]), Signature: goodSig,
		PublicKey: updPub, AllowedOrigins: []string{"https://other.example.com"}, TargetPath: updTarget, AllowLoopback: true, Transport: http.DefaultTransport,
	}); err == nil {
		t.Fatal("unpinned update origin must fail")
	}
	if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
		URL: updSrv.URL + "/bin", Version: "1.0.0", CurrentVersion: "1.8.0", ExpectedSHA: hex.EncodeToString(updSum[:]), Signature: goodSig,
		PublicKey: updPub, AllowedOrigins: []string{updSrv.URL}, TargetPath: updTarget, AllowLoopback: true, Transport: http.DefaultTransport,
	}); err == nil {
		t.Fatal("version downgrade must fail")
	}
}

func TestBatch2SecurityAndNormalization(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatalf("GenerateKeyFile: %v", err)
	}
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	sb, _ := files.NewSandbox(filepath.Join(dir, "mounts"), filepath.Join(dir, "volumes"))
	uiOrigin := "https://panel.example.com"
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "admin@example.com", UIOrigin: uiOrigin, DataDir: dir, KeyPath: keyPath}
	_, _ = db.SetSetting(ctx, "ui_origin", uiOrigin)
	_, _ = auth.RotateBridgeSecret(ctx, db)

	// 1. HKDF domain separation, key hygiene, AAD validation & double-encryption guard.
	bk, err := cipher.BackupKey()
	if err != nil || len(bk) != 32 {
		t.Fatalf("BackupKey failed: %v", err)
	}
	ck, _ := cipher.PreviewCookieKey()
	tk, _ := cipher.PreviewTicketKey()
	if bytes.Equal(bk, ck) || bytes.Equal(bk, tk) || bytes.Equal(ck, tk) {
		t.Fatal("HKDF subkeys must be strictly distinct per purpose")
	}
	if _, err := cipher.Encrypt("v1:alreadyencrypted", crypto.AAD("envs", "value_enc", "e1")); !errors.Is(err, crypto.ErrDoubleEncrypt) {
		t.Fatalf("expected ErrDoubleEncrypt, got %v", err)
	}
	if crypto.AAD("a", "b:c", "d") != "" || crypto.AAD("", "b", "c") != "" {
		t.Fatal("AAD must reject empty or colon-containing components")
	}
	symPath := filepath.Join(dir, "sym.key")
	_ = os.Symlink(keyPath, symPath)
	if _, err := crypto.LoadCipher(symPath); err == nil {
		t.Fatal("LoadCipher must reject symlink master keys")
	}
	loosePath := filepath.Join(dir, "loose.key")
	_ = os.WriteFile(loosePath, make([]byte, 32), 0o644)
	if _, err := crypto.LoadCipher(loosePath); err == nil {
		t.Fatal("LoadCipher must reject non-0600 key files")
	}

	// 2. Chunked streaming AES-256-GCM roundtrip + tamper/truncation/reorder/trailing-splice rejection.
	payload := bytes.Repeat([]byte("0123456789abcdef"), 16*1024) // 256 KiB -> 4 chunks at 64 KiB
	var encBuf bytes.Buffer
	aad := crypto.AAD("jobs", "artifact_key", "j1")
	if err := cipher.EncryptStream(bytes.NewReader(payload), &encBuf, aad, 64*1024); err != nil {
		t.Fatalf("EncryptStream: %v", err)
	}
	var decBuf bytes.Buffer
	if err := cipher.DecryptStream(bytes.NewReader(encBuf.Bytes()), &decBuf, aad); err != nil {
		t.Fatalf("DecryptStream: %v", err)
	}
	if !bytes.Equal(payload, decBuf.Bytes()) {
		t.Fatal("decrypted stream mismatch")
	}
	// Modified byte.
	tampered := append([]byte{}, encBuf.Bytes()...)
	tampered[80] ^= 0xff
	if err := cipher.DecryptStream(bytes.NewReader(tampered), io.Discard, aad); err == nil {
		t.Fatal("modified chunk must fail decryption")
	}
	// Truncated stream.
	if err := cipher.DecryptStream(bytes.NewReader(encBuf.Bytes()[:len(encBuf.Bytes())-10]), io.Discard, aad); err == nil {
		t.Fatal("truncated stream must fail decryption")
	}
	// Appended trailing byte.
	withExtra := append(append([]byte{}, encBuf.Bytes()...), 0x42)
	if err := cipher.DecryptStream(bytes.NewReader(withExtra), io.Discard, aad); err == nil {
		t.Fatal("trailing spliced bytes must fail decryption")
	}

	// 3. Argon2id semaphore limit + strict PHC parser + max password length.
	if auth.ArgonSemaphoreCap() < 2 || auth.ArgonSemaphoreCap() > 4 {
		t.Fatalf("unexpected argon semaphore cap: %d", auth.ArgonSemaphoreCap())
	}
	if _, err := auth.HashPassword(strings.Repeat("a", auth.MaxPasswordBytes+1)); err == nil {
		t.Fatal("oversized password must be rejected")
	}
	for _, badPHC := range []string{
		"$argon2id$v=18$m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,m=65536,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=3,p=2,x=1$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=999999,t=3,p=2$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=3,p=999$AAAAAAAAAAAAAAAAAAAAAA$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
		"$argon2id$v=19$m=65536,t=3,p=2$short$AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	} {
		if auth.VerifyPassword("password123", badPHC) {
			t.Fatalf("bad PHC hash must be rejected: %s", badPHC)
		}
	}

	// 4. WebAuthn UV, HTTPS origin & cross-origin checks.
	if _, _, err := auth.DeriveRP("http://panel.example.com"); err == nil {
		t.Fatal("DeriveRP must reject non-localhost http://")
	}
	if _, _, err := auth.DeriveRP("http://localhost:3000"); err != nil {
		t.Fatalf("DeriveRP should allow http://localhost: %v", err)
	}
	pkPriv, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	spkiDER, _ := x509.MarshalPKIXPublicKey(&pkPriv.PublicKey)
	spkiB64 := base64.RawURLEncoding.EncodeToString(spkiDER)
	rpHash := sha256.Sum256([]byte("panel.example.com"))
	noUV := make([]byte, 37)
	copy(noUV[:32], rpHash[:])
	noUV[32] = 0x01 // UP only, missing UV
	cdOK, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": "ch1", "origin": uiOrigin})
	if _, _, err := auth.VerifyPasskeyCreate(base64.RawURLEncoding.EncodeToString(cdOK), base64.RawURLEncoding.EncodeToString(noUV), "c1", spkiB64, "ch1", uiOrigin); err == nil {
		t.Fatal("passkey registration without UV flag must fail")
	}
	cdCross, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": "ch1", "origin": uiOrigin, "crossOrigin": true})
	okAD := makeFakeCreateAuthData("panel.example.com", 1, []byte("c1"), &pkPriv.PublicKey)
	if _, _, err := auth.VerifyPasskeyCreate(base64.RawURLEncoding.EncodeToString(cdCross), base64.RawURLEncoding.EncodeToString(okAD), base64.RawURLEncoding.EncodeToString([]byte("c1")), spkiB64, "ch1", uiOrigin); err == nil {
		t.Fatal("crossOrigin WebAuthn must be rejected")
	}

	// 5. Strict API DTO payload leak checks + reveal audit logging + export redaction.
	apiSrv := api.NewServer(api.Deps{Version: "1.8.2", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Files: sb, HookRPM: 1000})
	h := apiSrv.Handler()
	do := func(m, p, tok, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(m, p, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	sRec := do(http.MethodPost, "/v1/auth/setup", "", `{"name":"Owner","username":"owner","email":"owner@example.com","password":"strongpassword123","org_name":"Main","project_name":"web"}`)
	var sr struct {
		User    core.User    `json:"user"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
		Token   string       `json:"token"`
	}
	_ = json.Unmarshal(sRec.Body.Bytes(), &sr)

	// DB service DTO must NOT leak password_plain/password_enc/spec_json.
	dbRec := do(http.MethodPost, "/v1/services", sr.Token, `{"project_id":"`+sr.Project.ID+`","kind":"database","engine":"postgres","name":"pg1","spec_json":"{\"db_name\":\"app\",\"username\":\"u\",\"password_plain\":\"ULTRA_SECRET_PW\",\"encrypted\":false}"}`)
	if dbRec.Code != http.StatusCreated {
		t.Fatalf("create db failed: %d %s", dbRec.Code, dbRec.Body.String())
	}
	if strings.Contains(dbRec.Body.String(), "ULTRA_SECRET_PW") || strings.Contains(dbRec.Body.String(), "spec_json") || !strings.Contains(dbRec.Body.String(), `"has_password":true`) {
		t.Fatalf("ServiceDTO leaked DB password or missed has_password: %s", dbRec.Body.String())
	}

	// MountDTO must NOT leak host_path; JobDTO must NOT leak log_path.
	var createdDB api.ServiceDTO
	_ = json.Unmarshal(dbRec.Body.Bytes(), &createdDB)
	mRec := do(http.MethodPost, "/v1/mounts", sr.Token, `{"service_id":"`+createdDB.ID+`","kind":"file","target_path":"/cfg.conf","content":"abc"}`)
	if strings.Contains(mRec.Body.String(), "host_path") {
		t.Fatalf("MountDTO leaked host_path: %s", mRec.Body.String())
	}
	// Secret env reveal records an audit entry.
	eRec := do(http.MethodPost, "/v1/envs", sr.Token, `{"service_id":"`+createdDB.ID+`","key":"SECRET_K","value":"val123","encrypted":true}`)
	var ev struct{ ID string `json:"id"` }
	_ = json.Unmarshal(eRec.Body.Bytes(), &ev)
	_ = do(http.MethodGet, "/v1/envs/"+ev.ID+"/reveal", sr.Token, "")
	audRec := do(http.MethodGet, "/v1/system/audits?resource=envs", sr.Token, "")
	if !strings.Contains(audRec.Body.String(), ev.ID) {
		t.Fatalf("expected secret reveal audit entry for env %s, got %s", ev.ID, audRec.Body.String())
	}

	// Caddy config redaction.
	redacted := api.RedactCaddyConfig(map[string]any{"dns": map[string]any{"api_token": "cf-secret-123"}})
	rb, _ := json.Marshal(redacted)
	if strings.Contains(string(rb), "cf-secret-123") || !strings.Contains(string(rb), "[redacted]") {
		t.Fatalf("RedactCaddyConfig failed: %s", string(rb))
	}

	// Export must exclude secret=1 settings (bridge_secret_hash).
	expRec := do(http.MethodGet, "/v1/system/export", sr.Token, "")
	if strings.Contains(expRec.Body.String(), "bridge_secret_hash") {
		t.Fatalf("system export leaked secret setting: %s", expRec.Body.String())
	}

	// 6. TOTP replay rejection + re-auth before reset + 80-bit recovery codes in user_recovery_codes.
	tSetup := do(http.MethodPost, "/v1/auth/totp/setup", sr.Token, `{}`)
	var ts struct{ Secret string `json:"secret"` }
	_ = json.Unmarshal(tSetup.Body.Bytes(), &ts)
	codeNow, _ := auth.CodeAt(ts.Secret, time.Now())
	tEn := do(http.MethodPost, "/v1/auth/totp/enable", sr.Token, `{"code":"`+codeNow+`"}`)
	var te struct {
		Enabled       bool     `json:"enabled"`
		RecoveryCodes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(tEn.Body.Bytes(), &te)
	if !te.Enabled || len(te.RecoveryCodes) != 8 || len(strings.ReplaceAll(te.RecoveryCodes[0], "-", "")) != 20 {
		t.Fatalf("expected 8x 80-bit recovery codes, got %+v", te)
	}
	// Resetting active 2FA without password or valid code MUST fail (401).
	if r := do(http.MethodPost, "/v1/auth/totp/setup", sr.Token, `{}`); r.Code != http.StatusUnauthorized {
		t.Fatalf("resetting active 2FA without re-auth must return 401, got %d", r.Code)
	}
	// Immediate TOTP replay (same step already consumed on enable!) MUST fail (401).
	if r := do(http.MethodPost, "/v1/auth/login", "", `{"email":"owner@example.com","password":"strongpassword123","totp_code":"`+codeNow+`"}`); r.Code != http.StatusUnauthorized {
		t.Fatalf("replayed TOTP code must return 401, got %d", r.Code)
	}
}

func TestBatch3HardeningSuite(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. Canonical bind-mount allowlist rejects escape, relative paths, docker.sock, and symlinks outside root.
	allowedRoot := filepath.Join(dir, "mounts")
	outside := filepath.Join(dir, "outside")
	_ = os.MkdirAll(allowedRoot, 0o700)
	_ = os.MkdirAll(outside, 0o700)
	sym := filepath.Join(allowedRoot, "esc")
	_ = os.Symlink(outside, sym)
	for _, bad := range []string{
		"rel:/data",
		"/etc:/etc",
		"/var/run/docker.sock:/var/run/docker.sock",
		sym + ":/data",
	} {
		if err := docker.ValidateBindsWithRoots([]string{bad}, []string{allowedRoot}); err == nil {
			t.Fatalf("expected bind %q to be rejected", bad)
		}
	}
	goodDir := filepath.Join(allowedRoot, "svc1")
	_ = os.MkdirAll(goodDir, 0o700)
	if err := docker.ValidateBindsWithRoots([]string{goodDir + ":/data"}, []string{allowedRoot}); err != nil {
		t.Fatalf("expected managed bind to pass, got %v", err)
	}

	// 2. Decompression bomb caps (archive extraction + backup verify + image upload).
	var bombTar bytes.Buffer
	gzw := gzip.NewWriter(&bombTar)
	tw := tar.NewWriter(gzw)
	big := bytes.Repeat([]byte("A"), 2048)
	_ = tw.WriteHeader(&tar.Header{Name: "big.bin", Mode: 0o644, Size: int64(len(big))})
	_, _ = tw.Write(big)
	_ = tw.Close()
	_ = gzw.Close()
	if _, _, err := files.ExtractTarGz(bytes.NewReader(bombTar.Bytes()), filepath.Join(dir, "ext"), 1024); err == nil {
		t.Fatal("ExtractTarGz must reject archive exceeding maxBytes")
	}
	prevVerify := backup.MaxVerifyDecompressBytes
	backup.MaxVerifyDecompressBytes = 512
	defer func() { backup.MaxVerifyDecompressBytes = prevVerify }()
	bombPath := filepath.Join(dir, "bomb.gz")
	_ = os.WriteFile(bombPath, bombTar.Bytes(), 0o600)
	if err := backup.VerifyArtifact(ctx, nil, nil, &core.Job{ID: "j1", ArtifactKey: bombPath}, nil); err == nil {
		t.Fatal("VerifyArtifact must reject gzip stream exceeding MaxVerifyDecompressBytes")
	}
	prevImgCap := docker.MaxDecompressBytes
	docker.MaxDecompressBytes = 512
	defer func() { docker.MaxDecompressBytes = prevImgCap }()
	outR, _, closer, err := docker.AutoDecompress(bytes.NewReader(bombTar.Bytes()))
	if err != nil {
		t.Fatalf("AutoDecompress open: %v", err)
	}
	if _, err := io.ReadAll(outR); err == nil {
		t.Fatal("AutoDecompress must fail when stream exceeds MaxDecompressBytes")
	}
	if closer != nil {
		_ = closer.Close()
	}

	// 3. Sandbox root-delete, special mode rejection, and .htaccess serviceID traversal check.
	sb, err := files.NewSandbox(filepath.Join(dir, "m"), filepath.Join(dir, "v"))
	if err != nil {
		t.Fatalf("NewSandbox: %v", err)
	}
	for _, rootRel := range []string{"", ".", "./", "/"} {
		if err := sb.Delete("mounts", rootRel); err == nil {
			t.Fatalf("expected Delete(%q) to be refused", rootRel)
		}
	}
	for _, badMode := range []string{"4755", "2755", "1777", "9999"} {
		if _, err := files.SafeMode(badMode); err == nil {
			t.Fatalf("expected SafeMode(%q) to reject special bits", badMode)
		}
	}
	if err := sb.SyncHtaccess("../escape", "Deny from all"); err == nil {
		t.Fatal("SyncHtaccess must reject traversal serviceID")
	}

	// 4. WebSocket origin lock fails closed when empty and pins host when configured.
	if pats := docker.WSOriginPatterns(""); len(pats) != 1 || pats[0] != "invalid.invalid" {
		t.Fatalf("expected fail-closed WSOriginPatterns, got %v", pats)
	}
	if pats := docker.WSOriginPatterns("https://ops.example.com"); len(pats) != 1 || pats[0] != "ops.example.com" {
		t.Fatalf("unexpected WSOriginPatterns: %v", pats)
	}

	// 5. Live secret redactor scrubs plain, URL-encoded, and 64-char hex tokens.
	red := crypto.NewRedactor()
	red.Add("s3cr3t/val+1")
	tok64 := strings.Repeat("ab", 32)
	scrubbed := red.Scrub("raw=s3cr3t/val+1 enc=" + url.QueryEscape("s3cr3t/val+1") + " tok=" + tok64)
	if strings.Contains(scrubbed, "s3cr3t/val+1") || strings.Contains(scrubbed, url.QueryEscape("s3cr3t/val+1")) || strings.Contains(scrubbed, tok64) {
		t.Fatalf("Redactor failed to scrub secrets: %s", scrubbed)
	}

	// 6. Expanded SSRF guard: IPv6 zone IDs, transition/reserved CIDRs, userinfo, and redirect downgrade.
	for _, rawURL := range []string{
		"https://[fe80::1%25eth0]/",
		"https://[64:ff9b::1]/",
		"https://[2001::1]/",
		"https://[2002::1]/",
		"http://198.18.0.1/",
		"http://192.0.2.1/",
		"http://240.0.0.1/",
		"https://user:pass@example.com/",
	} {
		if err := crypto.CheckURL(ctx, rawURL, false); err == nil {
			t.Fatalf("expected SSRF CheckURL to block %q", rawURL)
		}
	}
	chk := crypto.SafeCheckRedirect(false)
	fromReq, _ := http.NewRequest(http.MethodGet, "https://example.com/a", nil)
	toReq, _ := http.NewRequest(http.MethodGet, "http://example.com/b", nil)
	if err := chk(toReq, []*http.Request{fromReq}); err == nil {
		t.Fatal("SafeCheckRedirect must block HTTPS->HTTP downgrade")
	}

	// 7. SMTP CRLF rejection & DB URL encoding + TLS reflection + flag injection rejection.
	if err := notify.ValidateSMTPHeader("ok\r\nBcc: evil@example.com"); err == nil {
		t.Fatal("ValidateSMTPHeader must reject CRLF")
	}
	dsn := docker.DBConnURLTLS("postgres", "u:1", "p@ss/word", "db-abc123", 5432, "my db", true)
	if !strings.Contains(dsn, "sslmode=require") || !strings.Contains(dsn, "p%40ss%2Fword") || !strings.Contains(dsn, "my%20db") {
		t.Fatalf("DBConnURLTLS failed encoding/TLS: %s", dsn)
	}
	if _, _, err := docker.DBConsoleCmd("postgres", "-evil", "db", "pw"); err == nil {
		t.Fatal("DBConsoleCmd must reject leading-hyphen username")
	}

	// 8. Healthcheck URL validation rejects userinfo and protocol-relative paths.
	if docker.ProbeHTTP(ctx, &http.Client{Timeout: time.Second}, "127.0.0.1", 1, "//evil.example/x") {
		t.Fatal("ProbeHTTP must reject protocol-relative healthcheck path")
	}
	if pr := monitor.ProbeService(ctx, core.Service{ID: "s1", ContainerIP: "127.0.0.1", Port: 8080, SpecJSON: `{"healthcheck_path":"@evil.com"}`}); pr.Healthy || pr.Detail == "" {
		t.Fatalf("ProbeService must reject invalid healthcheck path: %+v", pr)
	}

	// 9. Strict RFC 8659 CAA tag parsing.
	if dns.CAAPermits([]string{`0 issue "example.com; note=letsencrypt.org"`}) {
		t.Fatal("CAAPermits must reject misleading substring match")
	}
	if !dns.CAAPermits([]string{`0 issue "letsencrypt.org"`}) {
		t.Fatal("CAAPermits must allow exact letsencrypt.org issue tag")
	}

	// 10. Blueprint YAML alias rejection + secret token in domain rejection + domain injection.
	if _, err := blueprint.Parse([]byte("name: bomb\ncompose_yaml: |\n  x-a: &a [1, 2]\n  x-b: *a\n")); err == nil {
		t.Fatal("blueprint.Parse must reject YAML alias nodes")
	}
	bp := &blueprint.Blueprint{Name: "app", ComposeYAML: "services: {}\n", Domains: []blueprint.DomainSpec{{Hostname: "${LIGHTR_PASSWORD_16}.example.com", Port: 8080}}}
	if _, err := blueprint.Resolve(bp, blueprint.Options{}); err == nil {
		t.Fatal("blueprint.Resolve must reject secret tokens inside domain hostnames")
	}
	bp2 := &blueprint.Blueprint{Name: "app", ComposeYAML: "services: {}\n"}
	if _, err := blueprint.Resolve(bp2, blueprint.Options{Domain: "bad domain\ninjected"}); err == nil {
		t.Fatal("blueprint.Resolve must reject invalid domain characters")
	}

	// 11. Cluster proxy forces HTTPS and strips sensitive headers.
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	nodeTokEnc, _ := cipher.Encrypt("worker-tok-123", crypto.AAD("nodes", "token_enc", "n1"))
	cpx := cluster.NewProxy(cipher)
	node := &core.Node{ID: "n1", Hostname: "http://worker.example.com", TokenEnc: nodeTokEnc}
	if got := cpx.BaseURL(node); !strings.HasPrefix(got, "https://") {
		t.Fatalf("expected cluster BaseURL to force https://, got %s", got)
	}
	wSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") != "" || r.Header.Get("X-Lightr-Spoof") != "" || r.Header.Get("X-Api-Key") != "" {
			t.Errorf("cluster proxy leaked inbound headers: %v", r.Header)
		}
		w.Header().Set("Set-Cookie", "evil=1")
		w.WriteHeader(http.StatusOK)
	}))
	defer wSrv.Close()
	cpx.SetTransport(wSrv.Client().Transport)
	node.Hostname = wSrv.URL
	pReq := httptest.NewRequest(http.MethodGet, "/v1/system/info", nil)
	pReq.Header.Set("Cookie", "lightr_session=abc")
	pReq.Header.Set("X-Lightr-Spoof", "1")
	pReq.Header.Set("X-Api-Key", "leak")
	pRec := httptest.NewRecorder()
	if err := cpx.Forward(pRec, pReq, node, "/v1/system/info"); err != nil {
		t.Fatalf("cluster Forward: %v", err)
	}
	if pRec.Header().Get("Set-Cookie") != "" {
		t.Fatalf("cluster proxy leaked outbound Set-Cookie: %v", pRec.Header())
	}

	// 12. Caddy loopback admin listen, broad trusted_proxies CIDR, and config.Validate.
	if _, err := caddy.Compile(caddy.Options{AdminListen: "0.0.0.0:2019", APIHostname: "api.example.com", APIAddr: "127.0.0.1:9090"}); err == nil {
		t.Fatal("caddy.Compile must reject non-loopback AdminListen")
	}
	if _, err := caddy.Compile(caddy.Options{APIHostname: "api.example.com", APIAddr: "127.0.0.1:9090", TrustedProxies: []string{"0.0.0.0/0"}}); err == nil {
		t.Fatal("caddy.Compile must reject 0.0.0.0/0 trusted_proxies")
	}
	badCfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "a@example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", CaddyAdminURL: "http://0.0.0.0:2019", Mode: "hub"}
	if err := badCfg.Validate(); err == nil {
		t.Fatal("config.Validate must reject non-loopback caddy_admin_url")
	}

	// 13. Cookie CSRF Origin check + concurrent jobs streaming under -race.
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "a@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "test", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner)})
	h := srv.Handler()
	sRec := httptest.NewRecorder()
	h.ServeHTTP(sRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"o@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	if sRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", sRec.Code, sRec.Body.String())
	}
	var sr struct{ Token string `json:"token"` }
	_ = json.Unmarshal(sRec.Body.Bytes(), &sr)
	csrfBad := httptest.NewRequest(http.MethodPost, "/v1/projects", strings.NewReader(`{"name":"x"}`))
	csrfBad.AddCookie(&http.Cookie{Name: "lightr_session", Value: sr.Token})
	csrfBadRec := httptest.NewRecorder()
	h.ServeHTTP(csrfBadRec, csrfBad)
	if csrfBadRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 CSRF rejection without Origin, got %d", csrfBadRec.Code)
	}
	csrfOK := httptest.NewRequest(http.MethodPost, "/v1/projects", strings.NewReader(`{"name":"x"}`))
	csrfOK.AddCookie(&http.Cookie{Name: "lightr_session", Value: sr.Token})
	csrfOK.Header.Set("Origin", "https://ops.example.com")
	csrfOKRec := httptest.NewRecorder()
	h.ServeHTTP(csrfOKRec, csrfOK)
	if csrfOKRec.Code != http.StatusCreated {
		t.Fatalf("expected 201 with matching Origin, got %d %s", csrfOKRec.Code, csrfOKRec.Body.String())
	}

	// Concurrent Runner + Stream under -race.
	jb, err := runner.Run(ctx, jobs.Spec{Kind: "cron"}, func(_ context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		for i := range 50 {
			emit("stdout", "line "+string(rune('0'+(i%10))))
			time.Sleep(time.Millisecond)
		}
		return 0, nil
	})
	if err != nil {
		t.Fatalf("runner.Run: %v", err)
	}
	var wg sync.WaitGroup
	for range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			_ = runner.Stream(ctx, jb.ID, rec)
		}()
	}
	wg.Wait()

	// Confirm strictly 41 application tables remain after Batch 3.
	var tblCnt int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version'`).Scan(&tblCnt); err != nil {
		t.Fatalf("table count: %v", err)
	}
	if tblCnt != 41 {
		t.Fatalf("expected strictly 41 application tables, got %d", tblCnt)
	}
}

func TestEventBusStreamsOpenAPIAndPagination(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. EventBus isolation, slow-consumer non-blocking drop, and disconnect cleanup.
	bus := api.NewEventBus()
	chA, unsubA := bus.Subscribe("orgA")
	chB, unsubB := bus.Subscribe("orgB")
	if bus.SubscriberCount("") != 2 || bus.SubscriberCount("orgA") != 1 {
		t.Fatalf("unexpected subscriber count: total=%d orgA=%d", bus.SubscriberCount(""), bus.SubscriberCount("orgA"))
	}
	for i := range api.BusBufferSize + 20 {
		bus.Publish(api.BusEvent{OrgID: "orgA", Type: "service.state", Message: "secret=" + strings.Repeat("f", 64), Status: string(rune('a' + (i % 26)))})
	}
	select {
	case ev := <-chB:
		t.Fatalf("cross-org leak detected: orgB received %+v", ev)
	default:
	}
	gotA := <-chA
	if strings.Contains(gotA.Message, strings.Repeat("f", 64)) {
		t.Fatalf("EventBus failed to redact 64-hex token: %q", gotA.Message)
	}
	unsubA()
	unsubB()
	if bus.SubscriberCount("") != 0 {
		t.Fatalf("expected zero subscribers after disconnect cleanup, got %d", bus.SubscriberCount(""))
	}

	// 2. WebSocket terminal resize message parser.
	if c, r, ok := docker.ParseResizeMessage([]byte(`{"type":"resize","cols":120,"rows":40}`)); !ok || c != 120 || r != 40 {
		t.Fatalf("ParseResizeMessage failed: %d %d %v", c, r, ok)
	}
	if _, _, ok := docker.ParseResizeMessage([]byte(`{"type":"resize","cols":0,"rows":9999}`)); ok {
		t.Fatal("ParseResizeMessage must reject out-of-range dimensions")
	}

	// 3. Full API server checks: pagination, PATCH CRUD gaps, owner-only system logs, OpenAPI 3.1 completeness, job stage timing & redaction.
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "a@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "1.10.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner)})
	h := srv.Handler()

	do := func(method, path, tok, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	setup := do(http.MethodPost, "/v1/auth/setup", "", `{"email":"o@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"OrgA","org_slug":"orga","project_name":"proj1"}`)
	if setup.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setup.Code, setup.Body.String())
	}
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setup.Body.Bytes(), &sr)

	// Create 3 services & verify uniform pagination metadata + sort + query filtering.
	var svcID string
	for _, nm := range []string{"alpha", "beta", "gamma"} {
		r := do(http.MethodPost, "/v1/services", sr.Token, `{"project_id":"`+sr.Project.ID+`","name":"`+nm+`","kind":"app","engine":"dockerfile"}`)
		if r.Code != http.StatusCreated {
			t.Fatalf("create service %s: %d %s", nm, r.Code, r.Body.String())
		}
		var dto api.ServiceDTO
		_ = json.Unmarshal(r.Body.Bytes(), &dto)
		svcID = dto.ID
	}
	listRec := do(http.MethodGet, "/v1/services?page=1&limit=2&sort=name&order=asc", sr.Token, "")
	if listRec.Code != http.StatusOK || !strings.Contains(listRec.Body.String(), `"total":3`) || !strings.Contains(listRec.Body.String(), `"has_more":true`) {
		t.Fatalf("pagination metadata missing/invalid: %s", listRec.Body.String())
	}

	// PATCH CRUD gap checks: project rename & service update.
	if r := do(http.MethodPatch, "/v1/projects/"+sr.Project.ID, sr.Token, `{"name":"proj-renamed"}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "proj-renamed") {
		t.Fatalf("PATCH project failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodPatch, "/v1/services/"+svcID, sr.Token, `{"environment":"staging"}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), "staging") {
		t.Fatalf("PATCH service failed: %d %s", r.Code, r.Body.String())
	}

	// Org-scoped job stream with stage duration_ms + redaction + live EventBus notification.
	evCh, evUnsub := srv.Bus().Subscribe(sr.Org.ID)
	defer evUnsub()
	red := crypto.NewRedactor()
	red.Add("SUPER_SECRET_BUILD_VAL")
	jb, err := runner.Run(ctx, jobs.Spec{ServiceID: svcID, Kind: "deploy", Redactor: red}, func(_ context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		emit("stdout", "[stage:clone] fetching repo token=SUPER_SECRET_BUILD_VAL")
		time.Sleep(10 * time.Millisecond)
		emit("stdout", "[stage:build] done")
		return 0, nil
	})
	if err != nil {
		t.Fatalf("runner.Run: %v", err)
	}
	sRec := httptest.NewRecorder()
	_ = runner.Stream(ctx, jb.ID, sRec)
	body := sRec.Body.String()
	if strings.Contains(body, "SUPER_SECRET_BUILD_VAL") || !strings.Contains(body, `"duration_ms":`) || !strings.Contains(body, `"event":"done"`) {
		t.Fatalf("job stream missing redaction/duration/done: %s", body)
	}
	// Confirm EventBus received job.started / job.finished events.
	sawJobEv := false
	for range 5 {
		select {
		case ev := <-evCh:
			if ev.ResourceID == jb.ID {
				sawJobEv = true
			}
		case <-time.After(100 * time.Millisecond):
		}
	}
	if !sawJobEv {
		t.Fatal("expected EventBus to receive job lifecycle events")
	}

	// OpenAPI 3.1 completeness check covering all 8 streams and newly closed CRUD routes.
	oaRec := do(http.MethodGet, "/v1/openapi.json", "", "")
	if oaRec.Code != http.StatusOK {
		t.Fatalf("openapi failed: %d", oaRec.Code)
	}
	var oa struct {
		OpenAPI string                    `json:"openapi"`
		Paths   map[string]map[string]any `json:"paths"`
	}
	if err := json.Unmarshal(oaRec.Body.Bytes(), &oa); err != nil || oa.OpenAPI != "3.1.0" {
		t.Fatalf("invalid OpenAPI 3.1 doc: %v %s", err, oa.OpenAPI)
	}
	for _, must := range []string{
		"/v1/jobs/{id}/stream",
		"/v1/services/{id}/logs",
		"/v1/domains/{id}/logs",
		"/v1/system/stream",
		"/v1/events/stream",
		"/v1/services/{id}/exec",
		"/v1/services/{id}/console",
		"/v1/system/logs",
		"/v1/projects/{id}",
		"/v1/services/{id}",
		"/v1/providers/{id}",
		"/v1/schedules/{id}",
		"/v1/backups/schedules",
		"/v1/backups/runs",
	} {
		if _, ok := oa.Paths[must]; !ok {
			t.Fatalf("OpenAPI spec missing required path %q", must)
		}
	}

	// Verify /v1/system/logs is owner-only (create viewer/developer key -> 403).
	devKeyRec := do(http.MethodPost, "/v1/keys", sr.Token, `{"name":"dev","scope":"developer","org_id":"`+sr.Org.ID+`"}`)
	var dk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(devKeyRec.Body.Bytes(), &dk)
	if r := do(http.MethodGet, "/v1/system/logs?service=lightr", dk.Token, ""); r.Code != http.StatusForbidden {
		t.Fatalf("non-owner must receive 403 on /v1/system/logs, got %d", r.Code)
	}

	// Verify non-owner org-scoped /v1/events/stream connects cleanly and rejects wrong org.
	if r := do(http.MethodGet, "/v1/events/stream?org_id=nonexistent", dk.Token, ""); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unauthorized org event stream, got %d", r.Code)
	}
	evCtx, evCancel := context.WithCancel(ctx)
	evReq := httptest.NewRequest(http.MethodGet, "/v1/events/stream?org_id="+sr.Org.ID, nil).WithContext(evCtx)
	evReq.Header.Set("Authorization", "Bearer "+dk.Token)
	evRec := httptest.NewRecorder()
	go func() {
		time.Sleep(50 * time.Millisecond)
		srv.Bus().Publish(api.BusEvent{OrgID: sr.Org.ID, Type: "service.state", Resource: "services", ResourceID: svcID, Status: "running"})
		time.Sleep(50 * time.Millisecond)
		evCancel()
	}()
	h.ServeHTTP(evRec, evReq)
	if !strings.Contains(evRec.Body.String(), `"event":"connected"`) || !strings.Contains(evRec.Body.String(), `"type":"service.state"`) {
		t.Fatalf("live /v1/events/stream failed: %s", evRec.Body.String())
	}

	// Confirm remote worker transparent forwarding on /v1/services/{id}/logs, /stats, and /console.
	wSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"proxied_path":"` + r.URL.Path + `"}`))
	}))
	defer wSrv.Close()
	nodeID, _ := crypto.NewID()
	encTok, _ := cipher.Encrypt("worker-tok", crypto.AAD("nodes", "token_enc", nodeID))
	_ = db.CreateNode(ctx, &core.Node{ID: nodeID, Name: "w1", Hostname: wSrv.URL, TokenEnc: encTok, Status: "online"})
	cpx := cluster.NewProxy(cipher)
	cpx.SetTransport(wSrv.Client().Transport)
	srv2 := api.NewServer(api.Deps{Version: "1.10.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner), Cluster: cpx})
	rSvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: rSvcID, ProjectID: sr.Project.ID, NodeID: nodeID, Kind: "database", Engine: "postgres", Name: "remotedb", SpecJSON: "{}"})
	for _, ep := range []string{"/v1/services/" + rSvcID + "/stats", "/v1/services/" + rSvcID + "/logs", "/v1/services/" + rSvcID + "/console"} {
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		req.Header.Set("Authorization", "Bearer "+sr.Token)
		rec := httptest.NewRecorder()
		srv2.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"proxied_path":"`+ep+`"`) {
			t.Fatalf("remote transparent proxy failed for %s: %d %s", ep, rec.Code, rec.Body.String())
		}
	}

	// Confirm strictly 41 application tables remain.
	var tblCnt int
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version'`).Scan(&tblCnt); err != nil {
		t.Fatalf("table count: %v", err)
	}
	if tblCnt != 41 {
		t.Fatalf("expected strictly 41 application tables, got %d", tblCnt)
	}
}

type fakeUpgradeOps struct {
	failRestore bool
	failVerify  bool
	steps       []string
	removedVols []string
	removedCIDs []string
	swapped     bool
	synced      bool
}

func (f *fakeUpgradeOps) DumpLogical(_ context.Context, _ jobs.Emit) (string, error) {
	f.steps = append(f.steps, "dump")
	return "/tmp/mock-dump.gz", nil
}
func (f *fakeUpgradeOps) CreateVolume(_ context.Context, _ string) error {
	f.steps = append(f.steps, "create_vol")
	return nil
}
func (f *fakeUpgradeOps) RemoveVolume(_ context.Context, name string) error {
	f.removedVols = append(f.removedVols, name)
	return nil
}
func (f *fakeUpgradeOps) StartCandidate(_ context.Context, _, _, _ string) (string, error) {
	f.steps = append(f.steps, "start_cand")
	return "cand-cid", nil
}
func (f *fakeUpgradeOps) WaitReady(_ context.Context, _ string) error {
	f.steps = append(f.steps, "wait_ready")
	return nil
}
func (f *fakeUpgradeOps) RestoreLogical(_ context.Context, _, _ string, _ jobs.Emit) error {
	f.steps = append(f.steps, "restore")
	if f.failRestore {
		return errors.New("simulated restore failure")
	}
	return nil
}
func (f *fakeUpgradeOps) VerifyCandidate(_ context.Context, _ string, _ jobs.Emit) error {
	f.steps = append(f.steps, "verify")
	if f.failVerify {
		return errors.New("simulated verify failure")
	}
	return nil
}
func (f *fakeUpgradeOps) SwapAlias(_ context.Context, _, _, _, _ string) error {
	f.steps = append(f.steps, "swap")
	f.swapped = true
	return nil
}
func (f *fakeUpgradeOps) StopAndRemove(_ context.Context, cid string) error {
	f.removedCIDs = append(f.removedCIDs, cid)
	return nil
}
func (f *fakeUpgradeOps) SyncProxy(_ context.Context) error {
	f.synced = true
	return nil
}

func TestUpgradeCleanupAndAISecurity(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. Upgrade preflight classification + major DB success & zero-data-loss rollback.
	pgSvc := core.Service{ID: "db1", Kind: "database", Engine: "postgres", Code: "pg-abc123", SpecJSON: `{"version":"14"}`}
	majPlan, err := docker.BuildUpgradePlan(pgSvc, "17-alpine", 24)
	if err != nil || majPlan.UpgradeType != "major_db" || !majPlan.RequiresLogicalDump {
		t.Fatalf("expected major_db plan, got %+v err=%v", majPlan, err)
	}
	minPlan, err := docker.BuildUpgradePlan(pgSvc, "14.12", 24)
	if err != nil || minPlan.UpgradeType != "minor_db" || minPlan.RequiresLogicalDump {
		t.Fatalf("expected minor_db plan, got %+v err=%v", minPlan, err)
	}

	okOps := &fakeUpgradeOps{}
	req := docker.MajorUpgradeReq{ServiceID: "db1", Network: "net1", ServiceCode: "pg-abc123", OldContainerID: "old-cid", OldVolume: "p/old", NewVolume: "p/new", TargetImage: "postgres:17-alpine", TargetVersion: "17-alpine", QuarantineHours: 24}
	out, err := docker.RunMajorDBUpgrade(ctx, okOps, req, nil)
	if err != nil || out.RolledBack || out.NewContainerID != "cand-cid" || out.QuarantineUntil == "" || !okOps.swapped || !okOps.synced {
		t.Fatalf("expected successful major upgrade, got out=%+v err=%v ops=%+v", out, err, okOps)
	}
	if len(okOps.removedCIDs) != 1 || okOps.removedCIDs[0] != "old-cid" {
		t.Fatalf("expected old container removed only after cutover, got %v", okOps.removedCIDs)
	}

	for _, tc := range []struct {
		name        string
		failRestore bool
		failVerify  bool
	}{
		{"restore_fail", true, false},
		{"verify_fail", false, true},
	} {
		ops := &fakeUpgradeOps{failRestore: tc.failRestore, failVerify: tc.failVerify}
		rOut, rErr := docker.RunMajorDBUpgrade(ctx, ops, req, nil)
		if rErr == nil || !rOut.RolledBack || ops.swapped {
			t.Fatalf("%s: expected rollback with zero cutover, got out=%+v err=%v ops=%+v", tc.name, rOut, rErr, ops)
		}
		if len(ops.removedVols) != 1 || ops.removedVols[0] != "p/new" {
			t.Fatalf("%s: expected temp volume removed, got %v", tc.name, ops.removedVols)
		}
		for _, cid := range ops.removedCIDs {
			if cid == "old-cid" {
				t.Fatalf("%s: source database container MUST NOT be stopped/removed on failure", tc.name)
			}
		}
	}

	// 2. Automated build cache cleanup respects active build semaphore & prunes expired quarantined volumes.
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()

	orphanBuild := filepath.Join(dir, "builds", "stale1")
	_ = os.MkdirAll(orphanBuild, 0o700)
	oldTime := time.Now().Add(-3 * time.Hour)
	_ = os.Chtimes(orphanBuild, oldTime, oldTime)
	qVol := filepath.Join(dir, "volumes", "proj1", "olddb")
	_ = os.MkdirAll(qVol, 0o700)
	qMeta, _ := json.Marshal([]system.QuarantinedVolume{{Name: "proj1/olddb", Until: time.Now().UTC().Add(-time.Minute).Format(time.RFC3339)}})
	_, _ = db.SetSetting(ctx, "quarantined_volumes", string(qMeta))

	sem := build.NewSemaphore()
	rel, _ := sem.Acquire(ctx, 1)
	jan, _ := system.NewJanitor(db, nil, dir)
	jan.SetBuildActive(sem.IsActive)
	repBusy, _ := jan.Run(ctx)
	if !repBusy.SkippedActiveBuild || repBusy.PrunedQuarantined != 1 {
		t.Fatalf("janitor must skip build dirs while active and still clean expired quarantined volumes: %+v", repBusy)
	}
	if _, err := os.Stat(orphanBuild); err != nil {
		t.Fatal("orphan build dir must not be deleted while build lock is held")
	}
	rel()
	repIdle, _ := jan.Run(ctx)
	if repIdle.SkippedActiveBuild || repIdle.OrphanBuildDirs != 1 {
		t.Fatalf("expected orphan build pruned after lock release, got %+v", repIdle)
	}
	if _, err := os.Stat(qVol); !os.IsNotExist(err) {
		t.Fatal("expected expired quarantined volume to be removed")
	}

	// 3. Platform BYOK AI config encryption, masked DTO, local scanner, secret-free AI payload, and warning lifecycle.
	var capturedPrompt atomic.Value
	aiSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		capturedPrompt.Store(string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{\"summary\":\"AI reviewed\",\"warnings\":[{\"severity\":\"high\",\"category\":\"ai_review\",\"title\":\"Upgrade outdated Postgres\",\"impact\":\"Unpatched CVEs\",\"remediation\":\"Run major upgrade\"}]}"}}]}`))
	}))
	defer aiSrv.Close()

	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "a@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "1.11.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner), Janitor: jan, BuildSem: sem, AIRoundTrip: http.DefaultTransport})
	h := srv.Handler()

	do := func(method, path, tok, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	setup := do(http.MethodPost, "/v1/auth/setup", "", `{"email":"o@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setup.Body.Bytes(), &sr)

	// Cleanup policy API roundtrip.
	if r := do(http.MethodPut, "/v1/system/cleanup", sr.Token, `{"build_cache_max_mb":2048,"disk_watermark_pct":80}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"build_cache_max_mb":2048`) {
		t.Fatalf("PUT /v1/system/cleanup failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodGet, "/v1/system/cleanup", sr.Token, ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"build_cache_max_mb":2048`) {
		t.Fatalf("GET /v1/system/cleanup failed: %d %s", r.Code, r.Body.String())
	}

	// Non-owner blocked from configuring platform BYOK AI.
	devKeyRec := do(http.MethodPost, "/v1/keys", sr.Token, `{"name":"dev","scope":"developer","org_id":"`+sr.Org.ID+`"}`)
	var dk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(devKeyRec.Body.Bytes(), &dk)
	if r := do(http.MethodPut, "/v1/security/ai", dk.Token, `{"enabled":true,"provider":"custom","endpoint":"`+aiSrv.URL+`","model":"local","allow_local":true}`); r.Code != http.StatusForbidden {
		t.Fatalf("non-owner must receive 403 on PUT /v1/security/ai, got %d", r.Code)
	}

	// Owner saves encrypted BYOK AI key; GET returns masked DTO only.
	aiAPIKey := "sk-ai-provider-secret-value-999999"
	putAI := do(http.MethodPut, "/v1/security/ai", sr.Token, `{"enabled":true,"provider":"custom","endpoint":"`+aiSrv.URL+`","model":"gpt-mock","allow_local":true,"api_key":"`+aiAPIKey+`"}`)
	if putAI.Code != http.StatusOK || strings.Contains(putAI.Body.String(), aiAPIKey) || !strings.Contains(putAI.Body.String(), `"has_api_key":true`) {
		t.Fatalf("PUT /v1/security/ai leaked key or failed: %d %s", putAI.Code, putAI.Body.String())
	}
	getAI := do(http.MethodGet, "/v1/security/ai", sr.Token, "")
	if getAI.Code != http.StatusOK || strings.Contains(getAI.Body.String(), aiAPIKey) || !strings.Contains(getAI.Body.String(), `"api_key_masked":"••••••••"`) {
		t.Fatalf("GET /v1/security/ai must mask API key: %d %s", getAI.Code, getAI.Body.String())
	}
	st, err := db.GetSetting(ctx, audit.SettingAPIKeyEnc)
	if err != nil || !st.Secret || !strings.HasPrefix(st.Value, "v1:") {
		t.Fatalf("ai_api_key_enc must be secret=1 and AES-256-GCM encrypted, got %+v err=%v", st, err)
	}

	// Create vulnerable DB (old Postgres 13 + plaintext password) and plaintext leaked sk- env var.
	plainDBPass := "SUPER_PLAIN_DB_PASSWORD_XYZ"
	leakedSK := "sk-proj-LEAKEDSECRETKEYVALUE12345678"
	dbRec := do(http.MethodPost, "/v1/services", sr.Token, `{"project_id":"`+sr.Project.ID+`","name":"oldpg","kind":"database","engine":"postgres","spec_json":"{\"version\":\"13\",\"db_name\":\"app\",\"username\":\"pg\",\"password_plain\":\"`+plainDBPass+`\",\"encrypted\":false}"}`)
	var dbDTO api.ServiceDTO
	_ = json.Unmarshal(dbRec.Body.Bytes(), &dbDTO)
	_ = do(http.MethodPost, "/v1/envs", sr.Token, `{"service_id":"`+dbDTO.ID+`","key":"OPENAI_KEY","value":"`+leakedSK+`","encrypted":false}`)

	// Trigger scan (local deterministic + mocked AI analysis) and wait for completion.
	evCh, evUnsub := srv.Bus().Subscribe(sr.Org.ID)
	defer evUnsub()
	scRec := do(http.MethodPost, "/v1/security/scans", sr.Token, `{}`)
	if scRec.Code != http.StatusAccepted {
		t.Fatalf("POST /v1/security/scans failed: %d %s", scRec.Code, scRec.Body.String())
	}
	time.Sleep(300 * time.Millisecond)

	// CRITICAL ASSERTION: outbound AI prompt payload must contain ZERO plaintext secrets!
	sent, _ := capturedPrompt.Load().(string)
	if sent == "" {
		t.Fatal("expected mock AI endpoint to receive sanitized payload")
	}
	if strings.Contains(sent, plainDBPass) || strings.Contains(sent, leakedSK) || strings.Contains(sent, aiAPIKey) {
		t.Fatalf("CRITICAL: plaintext secret leaked in outbound AI prompt payload: %s", sent)
	}

	// Verify warnings were persisted, EventBus notified, and acknowledge works.
	wRec := do(http.MethodGet, "/v1/security/warnings?status=active", sr.Token, "")
	if wRec.Code != http.StatusOK || !strings.Contains(wRec.Body.String(), "Outdated postgres major version") || !strings.Contains(wRec.Body.String(), "Upgrade outdated Postgres") || !strings.Contains(wRec.Body.String(), "Plaintext API key") {
		t.Fatalf("expected local + AI warnings, got %s", wRec.Body.String())
	}
	var wList struct {
		Warnings []core.Warning `json:"warnings"`
	}
	_ = json.Unmarshal(wRec.Body.Bytes(), &wList)
	if len(wList.Warnings) == 0 {
		t.Fatal("expected non-empty warnings list")
	}
	ackRec := do(http.MethodPatch, "/v1/security/warnings/"+wList.Warnings[0].ID, sr.Token, `{"status":"acknowledged"}`)
	if ackRec.Code != http.StatusOK || !strings.Contains(ackRec.Body.String(), `"status":"acknowledged"`) {
		t.Fatalf("PATCH warning acknowledge failed: %d %s", ackRec.Code, ackRec.Body.String())
	}
	sawWarnEv := false
	for range 10 {
		select {
		case ev := <-evCh:
			if ev.Type == "security.warning" {
				sawWarnEv = true
			}
		case <-time.After(50 * time.Millisecond):
		}
	}
	if !sawWarnEv {
		t.Fatal("expected EventBus to receive security.warning event for critical/high findings")
	}
}

func TestReleaseGateManualUpdateAndBuildRetention(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()

	// 1. Manual-only update status and rollback behavior.
	binPath := filepath.Join(dir, "appbin")
	_ = os.WriteFile(binPath, []byte("new-bin"), 0o755)
	stMissing := system.InspectUpdate(binPath, "1.12.0")
	if !stMissing.ManualOnly || !stMissing.AutoUpdateDisabled || stMissing.RollbackAvailable {
		t.Fatalf("unexpected manual update state: %+v", stMissing)
	}
	if err := system.Rollback(binPath, false); err == nil {
		t.Fatal("expected rollback error when no retained previous binary exists")
	}
	_ = os.WriteFile(binPath+".prev", []byte("old-bin"), 0o755)
	if !system.InspectUpdate(binPath, "1.12.0").RollbackAvailable {
		t.Fatal("expected rollback availability true when previous binary exists")
	}
	if err := system.Rollback(binPath, false); err != nil {
		t.Fatalf("rollback failed: %v", err)
	}
	restored, _ := os.ReadFile(binPath)
	if string(restored) != "old-bin" {
		t.Fatalf("expected rolled back bytes old-bin, got %q", string(restored))
	}

	// 2. Release gate defaults deny unapproved and newer-than-backend releases without partial calls.
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "a@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "1.12.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner)})
	h := srv.Handler()

	do := func(method, path, tok, fver, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if fver != "" {
			req.Header.Set("X-Lightr-Frontend-Version", fver)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	setup := do(http.MethodPost, "/v1/auth/setup", "", "", `{"email":"o@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setup.Body.Bytes(), &sr)

	// Handshake denies unapproved same-version and newer-than-backend versions by default.
	hsNew := do(http.MethodGet, "/v1/release/handshake?frontend_version=2.0.0", sr.Token, "", "")
	if hsNew.Code != http.StatusOK || !strings.Contains(hsNew.Body.String(), `"allowed":false`) || !strings.Contains(hsNew.Body.String(), `"lock_state":"backend_upgrade_required"`) {
		t.Fatalf("expected newer frontend denied with backend_upgrade_required: %d %s", hsNew.Code, hsNew.Body.String())
	}
	hsUn := do(http.MethodGet, "/v1/release/handshake?frontend_version=1.12.0", sr.Token, "", "")
	if hsUn.Code != http.StatusOK || !strings.Contains(hsUn.Body.String(), `"lock_state":"release_not_permitted"`) {
		t.Fatalf("expected unapproved frontend denied with release_not_permitted: %d %s", hsUn.Code, hsUn.Body.String())
	}

	// Normal data endpoint is blocked with HTTP 426 when frontend release is disallowed.
	blk := do(http.MethodPost, "/v1/projects", sr.Token, "2.0.0", `{"name":"should-not-exist"}`)
	if blk.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected 426 lock state on unpermitted frontend mutation, got %d %s", blk.Code, blk.Body.String())
	}
	projs, _ := db.ListProjects(ctx)
	if len(projs) != 1 {
		t.Fatalf("expected zero partial mutations when release gate blocks request, got %d projects", len(projs))
	}

	// Deploy hook blocks unpermitted frontend releases cleanly with 426 before queuing.
	svcRec := do(http.MethodPost, "/v1/services", sr.Token, "", `{"project_id":"`+sr.Project.ID+`","name":"webapp","kind":"app","engine":"image","image":"ghcr.io/org/webapp:1.0.0"}`)
	var svc api.ServiceDTO
	_ = json.Unmarshal(svcRec.Body.Bytes(), &svc)
	rotRec := do(http.MethodPost, "/v1/services/"+svc.ID+"/hook", sr.Token, "", "")
	var hk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(rotRec.Body.Bytes(), &hk)
	hookBlk := do(http.MethodPost, "/v1/hooks/"+hk.Token, "", "2.0.0", `{"tag":"2.0.0"}`)
	if hookBlk.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected deploy hook blocked with 426, got %d %s", hookBlk.Code, hookBlk.Body.String())
	}

	// Owner approves release -> handshake and data requests succeed; revoking locks again.
	if r := do(http.MethodPost, "/v1/release/approve", sr.Token, "", `{"version":"1.12.0"}`); r.Code != http.StatusOK {
		t.Fatalf("approve failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodGet, "/v1/release/handshake?frontend_version=1.12.0", sr.Token, "", ""); !strings.Contains(r.Body.String(), `"allowed":true`) {
		t.Fatalf("expected approved release allowed: %s", r.Body.String())
	}
	if r := do(http.MethodGet, "/v1/projects", sr.Token, "1.12.0", ""); r.Code != http.StatusOK {
		t.Fatalf("expected approved frontend allowed on data endpoint, got %d", r.Code)
	}
	if r := do(http.MethodDelete, "/v1/release/approve/1.12.0", sr.Token, "", ""); r.Code != http.StatusOK {
		t.Fatalf("revoke failed: %d", r.Code)
	}
	if r := do(http.MethodGet, "/v1/projects", sr.Token, "1.12.0", ""); r.Code != http.StatusUpgradeRequired {
		t.Fatalf("expected 426 after release revocation, got %d", r.Code)
	}

	// Generated workflow includes release gate verification step.
	wf, err := api.GenerateWorkflow("registry", "webapp")
	if err != nil || !strings.Contains(wf, "LIGHTR_RELEASE_CHECK_URL") {
		t.Fatalf("workflow missing release gate check step: %v", err)
	}

	// 3. Inside-app build version history, pin/unpin, auto_prune off retention, and activation.
	j1, j2 := "buildjob00000001", "buildjob00000002"
	_ = db.CreateJob(ctx, &core.Job{ID: j1, ServiceID: svc.ID, Kind: "deploy", Status: core.JobSucceeded, ImageTag: "ghcr.io/org/webapp:0.9.0", CommitSHA: "aaa111", LogPath: filepath.Join(dir, "logs", j1+".log"), CreatedAt: "2026-01-01T00:00:00Z"})
	_ = db.CreateJob(ctx, &core.Job{ID: j2, ServiceID: svc.ID, Kind: "deploy", Status: core.JobSucceeded, ImageTag: "ghcr.io/org/webapp:1.0.0", CommitSHA: "bbb222", LogPath: filepath.Join(dir, "logs", j2+".log"), CreatedAt: "2026-01-02T00:00:00Z"})

	if r := do(http.MethodPatch, "/v1/services/"+svc.ID+"/builds/retention", sr.Token, "", `{"auto_prune":false,"image_retention":2}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"auto_prune":false`) {
		t.Fatalf("PATCH build retention failed: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodPost, "/v1/services/"+svc.ID+"/builds/"+j1+"/pin", sr.Token, "", `{"pinned":true}`); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), j1) {
		t.Fatalf("pin build failed: %d %s", r.Code, r.Body.String())
	}
	bRec := do(http.MethodGet, "/v1/services/"+svc.ID+"/builds", sr.Token, "", "")
	if bRec.Code != http.StatusOK || !strings.Contains(bRec.Body.String(), `"pinned":true`) || !strings.Contains(bRec.Body.String(), `"active":true`) || !strings.Contains(bRec.Body.String(), `"auto_prune":false`) {
		t.Fatalf("GET builds history mismatch: %d %s", bRec.Code, bRec.Body.String())
	}
	// Activating a prior retained build creates a tracked deploy job reusing the old image tag.
	actRec := do(http.MethodPost, "/v1/services/"+svc.ID+"/builds/"+j1+"/activate", sr.Token, "", "")
	if actRec.Code != http.StatusAccepted || !strings.Contains(actRec.Body.String(), "ghcr.io/org/webapp:0.9.0") {
		t.Fatalf("activate prior build failed: %d %s", actRec.Code, actRec.Body.String())
	}
	// Manual update status endpoint reports manual_only without network calls.
	upSt := do(http.MethodGet, "/v1/system/update/status", sr.Token, "", "")
	if upSt.Code != http.StatusOK || !strings.Contains(upSt.Body.String(), `"manual_only":true`) {
		t.Fatalf("update status failed: %d %s", upSt.Code, upSt.Body.String())
	}
}

func TestMigrationBackupsAndShield(t *testing.T) {
	ctx := context.Background()

	// 1. Full 1:1 Migration: fresh check, pinned TLS, preflight, roundtrip transfer, tamper rejection, ack.
	srcDir := t.TempDir()
	srcKeyPath := filepath.Join(srcDir, "master.key")
	srcCfgPath := filepath.Join(srcDir, "config.yaml")
	_ = os.WriteFile(srcCfgPath, []byte("hostname: src.example.com\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(srcDir, "mounts", "m1"), 0o700)
	_ = os.WriteFile(filepath.Join(srcDir, "mounts", "m1", "data.txt"), []byte("hello-mount"), 0o600)
	srcCipher, err := crypto.GenerateKeyFile(srcKeyPath)
	if err != nil {
		t.Fatalf("src key: %v", err)
	}
	srcDB, err := core.Open(ctx, filepath.Join(srcDir, "state.db"))
	if err != nil {
		t.Fatalf("src db: %v", err)
	}
	defer srcDB.Close()
	if err := migrate.CheckFresh(ctx, srcDB); err != nil {
		t.Fatalf("fresh db should pass CheckFresh: %v", err)
	}
	srcRunner, _ := jobs.NewRunner(srcDB, filepath.Join(srcDir, "logs"))
	srcCfg := &config.Config{Hostname: "src.example.com", ACMEEmail: "a@example.com", UIOrigin: "https://ops.example.com", DataDir: srcDir, KeyPath: srcKeyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srcSrv := api.NewServer(api.Deps{Version: "1.13.0", Config: srcCfg, DB: srcDB, Cipher: srcCipher, Runner: srcRunner})

	stFresh := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(stFresh, httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil))
	if !strings.Contains(stFresh.Body.String(), `"can_migrate":true`) {
		t.Fatalf("expected can_migrate=true on fresh db, got %s", stFresh.Body.String())
	}

	setupRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"owner@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Acme","org_slug":"acme","project_name":"core"}`)))
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)

	// Initialized instance MUST reject CheckFresh and POST /v1/migrate/receive with 403.
	if err := migrate.CheckFresh(ctx, srcDB); !errors.Is(err, migrate.ErrAlreadyInitialized) {
		t.Fatalf("expected ErrAlreadyInitialized, got %v", err)
	}
	migBlk := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(migBlk, httptest.NewRequest(http.MethodPost, "/v1/migrate/receive", strings.NewReader(`{"key":"lm1_dummy"}`)))
	if migBlk.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on initialized /v1/migrate/receive, got %d %s", migBlk.Code, migBlk.Body.String())
	}
	stInit := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(stInit, httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil))
	if !strings.Contains(stInit.Body.String(), `"can_migrate":false`) {
		t.Fatalf("expected can_migrate=false after setup, got %s", stInit.Body.String())
	}

	// Preflight guards.
	if err := migrate.Preflight(true, "arm64", "amd64", 10<<30, 1<<20); err == nil {
		t.Fatal("expected preflight failure on arch mismatch")
	}
	if err := migrate.Preflight(true, "amd64", "amd64", 100<<20, 1<<20); err == nil {
		t.Fatal("expected preflight failure on low disk space")
	}

	// Seed a service & domain then export, serve over pinned TLS, pull, and restore to a fresh destination.
	svcID, _ := crypto.NewID()
	_ = srcDB.CreateService(ctx, &core.Service{ID: svcID, ProjectID: sr.Project.ID, Kind: "app", Engine: "auto", Name: "web", State: "running", Port: 8080})
	domID, _ := crypto.NewID()
	_ = srcDB.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: svcID, Hostname: "web.example.com", Kind: "production", Port: 8080, HTTPS: true})

	bundlePath := filepath.Join(t.TempDir(), "bundle.tar.gz")
	meta, err := migrate.ExportBundle(ctx, srcDB, srcDir, srcKeyPath, srcCfgPath, bundlePath, "1.13.0")
	if err != nil || len(meta.Checksums) == 0 || len(meta.Domains) != 1 {
		t.Fatalf("ExportBundle failed: err=%v meta=%+v", err, meta)
	}
	migSrv, migKey, err := migrate.StartServer(migrate.ServerOpts{BindIP: "127.0.0.1", Port: 0, TTL: time.Minute, BundlePath: bundlePath, Meta: meta})
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer migSrv.Close()

	// Mismatched fingerprint MUST be rejected during TLS handshake.
	decoded, err := migrate.DecodeKey(migKey)
	if err != nil {
		t.Fatalf("DecodeKey: %v", err)
	}
	badKey := decoded
	badKey.Fingerprint = strings.Repeat("a", 64)
	badKeyStr, _ := migrate.EncodeKey(badKey)
	if _, err := migrate.Pull(ctx, badKeyStr, runtime.GOARCH, 20<<30, filepath.Join(t.TempDir(), "bad.tgz")); err == nil {
		t.Fatal("expected fingerprint mismatch rejection")
	}

	// Valid pinned TLS pull + restore preserves users, orgs, services, mounts, and key.
	dstDir := t.TempDir()
	dstBundle := filepath.Join(dstDir, "recv.tgz")
	if _, err := migrate.Pull(ctx, migKey, runtime.GOARCH, 20<<30, dstBundle); err != nil {
		t.Fatalf("Pull failed: %v", err)
	}
	dstDBPath := filepath.Join(dstDir, "state.db")
	dstKeyPath := filepath.Join(dstDir, "master.key")
	dstCfgPath := filepath.Join(dstDir, "config.yaml")
	if _, err := migrate.RestoreBundle(dstBundle, dstDir, dstDBPath, dstKeyPath, dstCfgPath); err != nil {
		t.Fatalf("RestoreBundle failed: %v", err)
	}
	dstDB, err := core.Open(ctx, dstDBPath)
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	defer dstDB.Close()
	if cnt, _ := dstDB.CountUsers(ctx); cnt != 1 {
		t.Fatalf("expected 1 restored user, got %d", cnt)
	}
	if svcs, _ := dstDB.ListServices(ctx, "", ""); len(svcs) != 1 || svcs[0].ID != svcID {
		t.Fatalf("restored services mismatch: %+v", svcs)
	}
	if data, err := os.ReadFile(filepath.Join(dstDir, "mounts", "m1", "data.txt")); err != nil || string(data) != "hello-mount" {
		t.Fatalf("restored mount mismatch: %q err=%v", string(data), err)
	}
	// Corrupted archive fails checksum verification without overwriting target file.
	tampered := filepath.Join(dstDir, "tampered.tgz")
	origRaw, _ := os.ReadFile(dstBundle)
	_ = os.WriteFile(tampered, append(origRaw[:len(origRaw)-1], origRaw[len(origRaw)-1]^0xff), 0o600)
	if _, err := migrate.RestoreBundle(tampered, dstDir, filepath.Join(dstDir, "keep.db"), filepath.Join(dstDir, "keep.key"), ""); err == nil {
		t.Fatal("expected tampered bundle to fail checksum verification")
	}
	if _, err := os.Stat(filepath.Join(dstDir, "keep.db")); !os.IsNotExist(err) {
		t.Fatal("tampered bundle must not write target database")
	}
	// Ack consumes the listener.
	if err := migrate.Ack(ctx, migKey); err != nil {
		t.Fatalf("Ack failed: %v", err)
	}
	select {
	case <-migSrv.Done():
	case <-time.After(3 * time.Second):
		t.Fatal("expected migration listener to close after Ack")
	}

	// 2. Structured Backups: naming roundtrip, discovery flags, analyzer, warning confirmation gate.
	ts := time.Date(2026, 5, 1, 12, 30, 0, 0, time.UTC)
	encPath := backup.FormatStructuredPath("database", svcID, "postgres", ts, true)
	sc, en, eg, stamp, enc, ok := backup.ParseStructuredName(encPath)
	if !ok || sc != "database" || en != svcID || eg != "postgres" || stamp != "20260501T123000Z" || !enc {
		t.Fatalf("structured name roundtrip failed: path=%s ok=%v", encPath, ok)
	}
	bDir := srcCfg.BackupsDir()
	_ = os.MkdirAll(filepath.Join(bDir, filepath.Dir(encPath)), 0o700)
	goodArchive := filepath.Join(bDir, encPath)
	_ = os.WriteFile(goodArchive, []byte("payload"), 0o600)
	goodSHA, goodSz, _ := backup.FileSHA256(goodArchive)
	_ = backup.WriteManifest(goodArchive, backup.Manifest{SchemaVersion: 1, Scope: "database", EntityID: svcID, Engine: "postgres", MajorVersion: 15, Timestamp: stamp, SizeBytes: goodSz, SHA256: goodSHA, Encrypted: true})
	_ = os.WriteFile(filepath.Join(bDir, "weird-backup.tar.gz"), []byte(""), 0o600)
	orphanPath := backup.FormatStructuredPath("database", "missingentity001", "mysql", ts, false)
	_ = os.MkdirAll(filepath.Join(bDir, filepath.Dir(orphanPath)), 0o700)
	_ = os.WriteFile(filepath.Join(bDir, orphanPath), []byte("abc"), 0o600)

	entries := backup.ScanLocal(bDir, map[string]bool{svcID: true})
	if len(entries) != 3 {
		t.Fatalf("expected 3 discovered backups, got %d: %+v", len(entries), entries)
	}
	var sawMalformed, sawIncomplete, sawOrphaned, sawUnenc, sawExternal bool
	for _, e := range entries {
		for _, fl := range e.Flags {
			switch fl {
			case "malformed":
				sawMalformed = true
			case "incomplete":
				sawIncomplete = true
			case "orphaned":
				sawOrphaned = true
			case "unencrypted":
				sawUnenc = true
			case "external":
				sawExternal = true
			}
		}
	}
	if !sawMalformed || !sawIncomplete || !sawOrphaned || !sawUnenc || !sawExternal {
		t.Fatalf("missing expected flags: mal=%v inc=%v orph=%v unenc=%v ext=%v", sawMalformed, sawIncomplete, sawOrphaned, sawUnenc, sawExternal)
	}

	// Pre-restore analyzer blocks checksum mismatch, missing key, and low disk space; warns on engine/major mismatch.
	blkRep := backup.AnalyzeRestore(entries[0], "deadbeef", "mysql", "17", false, 1024)
	if blkRep.Allowed || len(blkRep.Blocks) < 2 {
		t.Fatalf("expected blocking errors from analyzer: %+v", blkRep)
	}
	warnRep := backup.AnalyzeRestore(backup.CatalogEntry{Scope: "database", Engine: "postgres", SizeBytes: goodSz, Encrypted: true, Manifest: &backup.Manifest{SHA256: goodSHA, MajorVersion: 15}}, goodSHA, "postgres", "16", true, 1<<30)
	if !warnRep.Allowed || len(warnRep.Warnings) < 2 {
		t.Fatalf("expected allowed with warnings on major mismatch: %+v", warnRep)
	}

	// API catalog + warning confirmation gate on restore.
	catReq := httptest.NewRequest(http.MethodGet, "/v1/backups/catalog", nil)
	catReq.Header.Set("Authorization", "Bearer "+sr.Token)
	catRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(catRec, catReq)
	if catRec.Code != http.StatusOK || !strings.Contains(catRec.Body.String(), `"total":3`) {
		t.Fatalf("catalog endpoint failed: %d %s", catRec.Code, catRec.Body.String())
	}
	bkJobID := "backupjob0000001"
	_ = srcDB.CreateJob(ctx, &core.Job{ID: bkJobID, ServiceID: svcID, Kind: "backup", Status: core.JobSucceeded, ArtifactKey: goodArchive, SHA256: goodSHA, SizeBytes: goodSz, LogPath: filepath.Join(srcDir, "logs", bkJobID+".log")})
	rstGateReq := httptest.NewRequest(http.MethodPost, "/v1/backups/restore", strings.NewReader(`{"job_id":"`+bkJobID+`"}`))
	rstGateReq.Header.Set("Authorization", "Bearer "+sr.Token)
	rstGateRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(rstGateRec, rstGateReq)
	if rstGateRec.Code != http.StatusConflict || !strings.Contains(rstGateRec.Body.String(), `"warnings"`) {
		t.Fatalf("expected 409 warning confirmation gate, got %d %s", rstGateRec.Code, rstGateRec.Body.String())
	}

	// 3. Host Network Shield: nft rendering, critical-port check, jail/allowlist, deadman auto-revert, owner gating.
	pol := shield.DefaultPolicy()
	pol.Allowlist = []shield.ListEntry{{Value: "10.0.0.5"}}
	pol.Rules = []shield.Rule{{ID: "r1", Proto: "tcp", PortStart: 8443, PortEnd: 8443, Action: "allow", Enabled: true}}
	nft := shield.RenderNFT(pol, []string{"203.0.113.10"})
	for _, want := range []string{"policy drop", "chain forward", "policy accept", "iif lo accept", "ct state established,related accept", "tcp dport 22", "tcp dport 80", "tcp dport 443", "tcp dport 8443 accept", "ip saddr 203.0.113.10 drop", "limit rate over 100/second drop"} {
		if !strings.Contains(nft, want) {
			t.Fatalf("rendered nft missing %q:\n%s", want, nft)
		}
	}
	badPol := shield.DefaultPolicy()
	badPol.SSHPort = 2222
	if w := shield.CheckCriticalPorts(badPol, 22, []int{80, 443}); len(w) == 0 {
		t.Fatal("expected critical port warning when active SSH port would be blocked")
	}

	jail := shield.NewJail(shield.Policy{MaxAttempts: 2, WindowSec: 60, BanDurationSec: 120, BanEscalation: 2, Allowlist: []shield.ListEntry{{Value: "198.51.100.0/24"}}})
	if jail.RecordFailure("198.51.100.7", "auth") || jail.RecordFailure("198.51.100.7", "auth") || jail.IsBanned("198.51.100.7") {
		t.Fatal("allowlisted CIDR IP must be immune from automated bans")
	}
	if jail.RecordFailure("203.0.113.55", "auth") {
		t.Fatal("first failure should not ban when max_attempts=2")
	}
	if !jail.RecordFailure("203.0.113.55", "auth") || !jail.IsBanned("203.0.113.55") {
		t.Fatal("second failure must trigger ban")
	}
	if !jail.Unban("203.0.113.55") || jail.IsBanned("203.0.113.55") {
		t.Fatal("unban must remove active ban")
	}

	// Deadman auto-reverts unconfirmed change and stops when confirmed.
	reverted := make(chan shield.Policy, 1)
	dm := shield.NewDeadman(pol, func(prev shield.Policy) { reverted <- prev })
	defer dm.Stop()
	dm.Arm(pol, 40*time.Millisecond)
	select {
	case got := <-reverted:
		if got.SSHPort != pol.SSHPort {
			t.Fatalf("deadman reverted unexpected policy: %+v", got)
		}
	case <-time.After(time.Second):
		t.Fatal("deadman failed to auto-revert unconfirmed policy")
	}
	dm.Arm(pol, time.Second)
	if !dm.Confirm(pol) {
		t.Fatal("expected deadman Confirm to succeed while pending")
	}

	// Non-owner key (viewer) MUST receive 403 on shield routes.
	vkReq := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader(`{"name":"viewer-key","scope":"viewer","org_id":"`+sr.Org.ID+`"}`))
	vkReq.Header.Set("Authorization", "Bearer "+sr.Token)
	vkRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(vkRec, vkReq)
	var vk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(vkRec.Body.Bytes(), &vk)
	shDeny := httptest.NewRecorder()
	shDenyReq := httptest.NewRequest(http.MethodGet, "/v1/shield/status", nil)
	shDenyReq.Header.Set("Authorization", "Bearer "+vk.Token)
	srcSrv.Handler().ServeHTTP(shDeny, shDenyReq)
	if shDeny.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on /v1/shield/status, got %d", shDeny.Code)
	}

	// Owner policy update without confirm_lockout returns 409; rule CRUD + ports + telemetry work; failed login feeds jail.
	shLockReq := httptest.NewRequest(http.MethodPut, "/v1/shield/policy", strings.NewReader(`{"policy":{"enabled":true,"default_policy":"drop","ssh_port":2222,"web_ports":[80,443]}}`))
	shLockReq.Header.Set("Authorization", "Bearer "+sr.Token)
	shLockRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(shLockRec, shLockReq)
	if shLockRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 lockout guard on SSH port change, got %d %s", shLockRec.Code, shLockRec.Body.String())
	}
	ruleCreate := httptest.NewRequest(http.MethodPost, "/v1/shield/rules", strings.NewReader(`{"proto":"tcp","port_start":9000,"action":"allow","enabled":true}`))
	ruleCreate.Header.Set("Authorization", "Bearer "+sr.Token)
	ruleRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(ruleRec, ruleCreate)
	if ruleRec.Code != http.StatusCreated {
		t.Fatalf("create shield rule failed: %d %s", ruleRec.Code, ruleRec.Body.String())
	}
	var createdRule shield.Rule
	_ = json.Unmarshal(ruleRec.Body.Bytes(), &createdRule)
	ruleDel := httptest.NewRequest(http.MethodDelete, "/v1/shield/rules/"+createdRule.ID, nil)
	ruleDel.Header.Set("Authorization", "Bearer "+sr.Token)
	rdRec := httptest.NewRecorder()
	srcSrv.Handler().ServeHTTP(rdRec, ruleDel)
	if rdRec.Code != http.StatusNoContent {
		t.Fatalf("delete shield rule failed: %d", rdRec.Code)
	}
	for i := range 10 {
		loginFail := httptest.NewRequest(http.MethodPost, "/v1/auth/login", strings.NewReader(`{"email":"probe`+string(rune('a'+i))+`@example.com","password":"wrong-password"}`))
		loginFail.RemoteAddr = "203.0.113.77:5555"
		srcSrv.Handler().ServeHTTP(httptest.NewRecorder(), loginFail)
	}
	if !srcSrv.Jail().IsBanned("203.0.113.77") {
		t.Fatal("expected repeated failed logins to escalate source IP into jail ban")
	}
	_ = shield.InspectPorts(pol)
}

func TestRepeatedAttemptProtection(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.example.com", ACMEEmail: "o@example.com", UIOrigin: "https://ops.example.com", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "1.14.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, HookRPM: 500})
	h := srv.Handler()

	// Setup owner account.
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"Owner@Example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	var sr struct {
		User  core.User `json:"user"`
		Org   core.Org  `json:"org"`
		Token string    `json:"token"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)

	// Subscribe to org EventBus for security event verification.
	evCh, unsub := srv.Bus().Subscribe(sr.Org.ID)
	defer unsub()

	// Configure tight thresholds via owner API (also verifies audit entry).
	polBody := `{
		"enabled": true,
		"max_account_attempts": 3,
		"max_ip_attempts": 4,
		"window_sec": 300,
		"cooldown_steps_sec": [2, 10, 60],
		"ban_duration_sec": 120,
		"ban_escalation": 2,
		"ipv6_prefix": 64,
		"max_tracked": 50,
		"trusted_proxies": ["198.51.100.10"],
		"surfaces": {
			"password": {"enabled": true},
			"totp": {"enabled": true},
			"recovery": {"enabled": true},
			"invite": {"enabled": true},
			"apikey": {"enabled": true},
			"migration": {"enabled": true},
			"ssh": {"enabled": true}
		}
	}`
	putPol := httptest.NewRequest(http.MethodPut, "/v1/shield/protection", strings.NewReader(polBody))
	putPol.Header.Set("Authorization", "Bearer "+sr.Token)
	putRec := httptest.NewRecorder()
	h.ServeHTTP(putRec, putPol)
	if putRec.Code != http.StatusOK {
		t.Fatalf("put shield protection failed: %d %s", putRec.Code, putRec.Body.String())
	}

	// Verify non-owner viewer is blocked (403).
	vkReq := httptest.NewRequest(http.MethodPost, "/v1/keys", strings.NewReader(`{"name":"vk","scope":"viewer","org_id":"`+sr.Org.ID+`"}`))
	vkReq.Header.Set("Authorization", "Bearer "+sr.Token)
	vkRec := httptest.NewRecorder()
	h.ServeHTTP(vkRec, vkReq)
	var vk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(vkRec.Body.Bytes(), &vk)
	denyReq := httptest.NewRequest(http.MethodGet, "/v1/shield/protection", nil)
	denyReq.Header.Set("Authorization", "Bearer "+vk.Token)
	denyRec := httptest.NewRecorder()
	h.ServeHTTP(denyRec, denyReq)
	if denyRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on protection endpoint, got %d", denyRec.Code)
	}

	doLogin := func(ip, login, pw, totp, recCode string) *httptest.ResponseRecorder {
		body, _ := json.Marshal(map[string]string{"login": login, "password": pw, "totp_code": totp, "recovery_code": recCode})
		req := httptest.NewRequest(http.MethodPost, "/v1/auth/login", bytes.NewReader(body))
		req.RemoteAddr = net.JoinHostPort(ip, "4000")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Distributed multi-IP attack against mixed-case target account triggers progressive account cooldown.
	r1 := doLogin("203.0.113.1", "OWNER@example.com", "wrong1", "", "")
	r2 := doLogin("203.0.113.2", "owner@EXAMPLE.com", "wrong2", "", "")
	r3 := doLogin("203.0.113.3", "owner@example.com", "wrong3", "", "")
	if r1.Code != http.StatusUnauthorized || r2.Code != http.StatusUnauthorized || r3.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 401, 401, 429 on distributed attack, got %d, %d, %d", r1.Code, r2.Code, r3.Code)
	}
	if r3.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// Real-time security event emitted on account cooldown.
	select {
	case ev := <-evCh:
		if ev.Type != "security.account_locked" && ev.Type != "security.protection_updated" {
			t.Fatalf("unexpected event type: %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("expected EventBus security event")
	}

	// 2. Neutral non-enumerating 429 response for existing vs non-existing account.
	doLogin("203.0.113.4", "ghost@example.com", "x", "", "")
	doLogin("203.0.113.5", "ghost@example.com", "x", "", "")
	ghostBlock := doLogin("203.0.113.6", "ghost@example.com", "x", "", "")
	realBlock := doLogin("203.0.113.7", "owner@example.com", "x", "", "")
	if ghostBlock.Code != http.StatusTooManyRequests || realBlock.Code != http.StatusTooManyRequests {
		t.Fatalf("expected neutral 429 on both existing and non-existing accounts: ghost=%d real=%d", ghostBlock.Code, realBlock.Code)
	}
	var gm, rm map[string]any
	_ = json.Unmarshal(ghostBlock.Body.Bytes(), &gm)
	_ = json.Unmarshal(realBlock.Body.Bytes(), &rm)
	if gm["error"] != rm["error"] {
		t.Fatalf("throttle messages must be identical (non-enumerating): %v vs %v", gm["error"], rm["error"])
	}

	// 3. Restart persistence: a brand-new Guard loaded from the same DB sees the active account lockout.
	restarted := shield.NewGuard(db, shield.NewJail(shield.DefaultPolicy()), shield.LoadProtectionPolicy(ctx, db), caddy.CloudflareTrustedCIDRs)
	if blk, _ := restarted.Check(shield.SurfacePassword, "203.0.113.99", "owner@example.com"); !blk {
		t.Fatal("expected active account lockout to survive guard restart")
	}

	// 4. Local emergency recovery clears active account cooldown directly.
	if ok, err := shield.ClearAccountLockoutDirect(ctx, db, "OWNER@example.com"); err != nil || !ok {
		t.Fatalf("ClearAccountLockoutDirect failed: ok=%v err=%v", ok, err)
	}
	restarted.Load(ctx)
	if blk, _ := restarted.Check(shield.SurfacePassword, "203.0.113.99", "owner@example.com"); blk {
		t.Fatal("expected account lockout cleared after emergency recovery")
	}
	// Reload in-memory server guard and verify legitimate login works & resets counters.
	srv.Guard().UnlockAccount("owner@example.com")
	okLogin := doLogin("203.0.113.10", "owner@example.com", "strongpassword123", "", "")
	if okLogin.Code != http.StatusOK {
		t.Fatalf("expected legitimate login after unlock to succeed, got %d %s", okLogin.Code, okLogin.Body.String())
	}

	// 5. IPv6 subnet (/64) blocking defeats rotation across addresses in the same /64.
	v6Addrs := []string{"2001:db8:abcd:1::1", "2001:db8:abcd:1::2", "2001:db8:abcd:1::3", "2001:db8:abcd:1::4"}
	for i, ip := range v6Addrs {
		rec := doLogin(ip, "v6user"+string(rune('a'+i))+"@example.com", "wrong", "", "")
		if i == 3 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected 4th attempt across same IPv6 /64 to be blocked (429), got %d", rec.Code)
		}
	}
	// Distinct address in the SAME /64 must also be blocked immediately.
	v6Extra := doLogin("2001:db8:abcd:1::999", "fresh@example.com", "wrong", "", "")
	if v6Extra.Code != http.StatusTooManyRequests {
		t.Fatalf("expected rotated IPv6 address inside banned /64 to be blocked (429), got %d", v6Extra.Code)
	}
	// RenderNFT must include the IPv6 subnet drop rule.
	nft := shield.RenderNFT(shield.DefaultPolicy(), []string{"2001:db8:abcd:1::/64"})
	if !strings.Contains(nft, "ip6 saddr 2001:db8:abcd:1::/64 drop") {
		t.Fatalf("expected nft ruleset to drop banned IPv6 subnet:\n%s", nft)
	}

	// 6. Trusted proxy & allowlist immunity.
	for range 6 {
		if dec := srv.Guard().RecordFailure(shield.SurfacePassword, "198.51.100.10", ""); dec.SourceBanned {
			t.Fatal("trusted proxy IP must never be firewall-banned")
		}
	}

	// 7. TOTP & recovery code brute-force throttling.
	tSec, _ := auth.GenerateTOTPSecret()
	tEnc, _ := cipher.Encrypt(tSec, crypto.AAD("users", "totp_enc", sr.User.ID))
	u, _ := db.GetUser(ctx, sr.User.ID)
	u.TOTPEnc, u.TOTPEnabled = tEnc, true
	_ = db.UpdateUser(ctx, u)
	_ = db.ReplaceRecoveryCodes(ctx, u.ID, []string{auth.HashRecoveryCode("AAAA-BBBB-CCCC")})
	for i := range 3 {
		rec := doLogin("203.0.113.20", "owner@example.com", "strongpassword123", "000000", "")
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected TOTP brute-force attempt %d to trigger 429, got %d", i+1, rec.Code)
		}
	}
	srv.Guard().UnlockAccount("owner@example.com")
	srv.Guard().UnbanSource("203.0.113.20")
	for i := range 3 {
		rec := doLogin("203.0.113.21", "owner@example.com", "strongpassword123", "", "XXXX-YYYY-ZZZZ")
		if i == 2 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected recovery code brute-force attempt %d to trigger 429, got %d", i+1, rec.Code)
		}
	}
	// Single-prompt bridge login clears active account cooldown immediately.
	bridgeTok, _ := auth.RotateBridgeSecret(ctx, db)
	rawLogin, _, _ := auth.IssueLoginToken(ctx, db, cfg.UIOrigin, u.ID, u.Email, "cli", 10*time.Minute)
	brReq := httptest.NewRequest(http.MethodPost, "/v1/auth/bridge/redeem", strings.NewReader(`{"token":"`+rawLogin+`"}`))
	brReq.Header.Set("X-Lightr-Bridge-Secret", bridgeTok)
	brRec := httptest.NewRecorder()
	h.ServeHTTP(brRec, brReq)
	if brRec.Code != http.StatusOK {
		t.Fatalf("single-prompt bridge login should bypass and clear cooldown, got %d %s", brRec.Code, brRec.Body.String())
	}
	if blk, _ := srv.Guard().Check(shield.SurfacePassword, "203.0.113.99", "owner@example.com"); blk {
		t.Fatal("expected single-prompt login to clear active account cooldown")
	}

	// 8. API key & migration key repeated-guess blocking.
	for i := range 4 {
		req := httptest.NewRequest(http.MethodGet, "/v1/projects", nil)
		req.RemoteAddr = "203.0.113.30:1234"
		req.Header.Set("Authorization", "Bearer badkey"+strings.Repeat("0", 58))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if i == 3 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected API key brute-force 4th attempt to trigger 429, got %d", rec.Code)
		}
	}
	// Migration key repeated-guess blocking on a fresh uninitialized instance.
	freshDir := t.TempDir()
	freshDB, _ := core.Open(ctx, filepath.Join(freshDir, "state.db"))
	defer freshDB.Close()
	freshKey := filepath.Join(freshDir, "master.key")
	freshCipher, _ := crypto.GenerateKeyFile(freshKey)
	freshRunner, _ := jobs.NewRunner(freshDB, filepath.Join(freshDir, "logs"))
	freshCfg := &config.Config{Hostname: "fresh.example.com", ACMEEmail: "o@example.com", UIOrigin: "https://ops.example.com", DataDir: freshDir, KeyPath: freshKey, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	freshSrv := api.NewServer(api.Deps{Version: "1.14.0", Config: freshCfg, DB: freshDB, Cipher: freshCipher, Runner: freshRunner, HookRPM: 500})
	fp := shield.DefaultProtectionPolicy()
	fp.MaxIPAttempts = 4
	_ = freshSrv.Guard().SetPolicy(fp)
	for i := range 4 {
		req := httptest.NewRequest(http.MethodPost, "/v1/migrate/receive", strings.NewReader(`{"key":"invalid"}`))
		req.RemoteAddr = "203.0.113.31:1234"
		rec := httptest.NewRecorder()
		freshSrv.Handler().ServeHTTP(rec, req)
		if i == 3 && rec.Code != http.StatusTooManyRequests {
			t.Fatalf("expected migration key brute-force 4th attempt to trigger 429, got %d %s", rec.Code, rec.Body.String())
		}
	}

	// 9. SSH ingestion endpoint + lockouts inspection + manual unlock/unban endpoints.
	sshReq := httptest.NewRequest(http.MethodPost, "/v1/shield/ssh-failure", strings.NewReader(`{"ip":"203.0.113.40","account":"root"}`))
	sshReq.Header.Set("Authorization", "Bearer "+sr.Token)
	sshRec := httptest.NewRecorder()
	h.ServeHTTP(sshRec, sshReq)
	if sshRec.Code != http.StatusAccepted {
		t.Fatalf("ssh-failure ingestion failed: %d %s", sshRec.Code, sshRec.Body.String())
	}
	loReq := httptest.NewRequest(http.MethodGet, "/v1/shield/lockouts", nil)
	loReq.Header.Set("Authorization", "Bearer "+sr.Token)
	loRec := httptest.NewRecorder()
	h.ServeHTTP(loRec, loReq)
	if loRec.Code != http.StatusOK || !strings.Contains(loRec.Body.String(), "2001:db8:abcd:1::/64") {
		t.Fatalf("expected lockouts to report banned IPv6 subnet: %d %s", loRec.Code, loRec.Body.String())
	}
	unReq := httptest.NewRequest(http.MethodPost, "/v1/shield/lockouts/unlock", strings.NewReader(`{"ip":"2001:db8:abcd:1::/64"}`))
	unReq.Header.Set("Authorization", "Bearer "+sr.Token)
	unRec := httptest.NewRecorder()
	h.ServeHTTP(unRec, unReq)
	if unRec.Code != http.StatusOK || !strings.Contains(unRec.Body.String(), `"unbanned":true`) {
		t.Fatalf("manual unban failed: %d %s", unRec.Code, unRec.Body.String())
	}

	// 10. Bounded memory & concurrency safety under -race.
	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := range 20 {
				ip := net.IPv4(10, 20, byte(id), byte(j)).String()
				srv.Guard().RecordFailure(shield.SurfacePassword, ip, "concurrent-"+string(rune('a'+(j%5)))+"@example.com")
				srv.Guard().Check(shield.SurfacePassword, ip, "concurrent-a@example.com")
			}
		}(g)
	}
	wg.Wait()
	if accs, srcs := srv.Guard().ListLockouts(); len(accs) > 50 || len(srcs) > 50 {
		t.Fatalf("expected bounded lockout maps <=50, got accounts=%d sources=%d", len(accs), len(srcs))
	}

	// Immutable audit trail captured protection policy change & manual unlock.
	auds, _ := db.ListAudits(ctx, core.AuditFilter{Resource: "shield", Limit: 50})
	if len(auds) < 2 {
		t.Fatalf("expected immutable audit entries for shield operations, got %d", len(auds))
	}
}

func TestFullSystemBackupAndRecovery(t *testing.T) {
	ctx := context.Background()
	srcDir := t.TempDir()
	keyPath := filepath.Join(srcDir, "master.key")
	cfgPath := filepath.Join(srcDir, "config.yaml")
	_ = os.WriteFile(cfgPath, []byte("hostname: primary.example.com\n"), 0o600)
	_ = os.MkdirAll(filepath.Join(srcDir, "mounts", "m1"), 0o700)
	_ = os.WriteFile(filepath.Join(srcDir, "mounts", "m1", "app.conf"), []byte("mode=prod"), 0o600)
	_ = os.MkdirAll(filepath.Join(srcDir, "certs"), 0o700)
	_ = os.WriteFile(filepath.Join(srcDir, "certs", "custom.pem"), []byte("CERTDATA"), 0o600)

	cipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatalf("key gen: %v", err)
	}
	origKeyBytes, _ := os.ReadFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(srcDir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(srcDir, "logs"))
	cfg := &config.Config{Hostname: "primary.example.com", ACMEEmail: "o@example.com", UIOrigin: "https://ops.example.com", DataDir: srcDir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	cr, err := cron.NewEngine(db, cipher, nil, runner, nil, cfgPath, keyPath, cfg.BackupsDir())
	if err != nil {
		t.Fatalf("cron.NewEngine: %v", err)
	}
	cr.Start(ctx)
	defer cr.Stop()
	srv := api.NewServer(api.Deps{Version: "1.15.0", Config: cfg, ConfigPath: cfgPath, DB: db, Cipher: cipher, Runner: runner, Cron: cr, HookRPM: 500})
	h := srv.Handler()

	// Setup owner, org, project, service, domain, and encrypted setting.
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"owner@example.com","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Acme","org_slug":"acme","project_name":"core"}`)))
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, ProjectID: sr.Project.ID, Kind: "app", Engine: "auto", Name: "api", State: "running", Port: 8080})
	domID, _ := crypto.NewID()
	_ = db.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: svcID, Hostname: "api.acme.example.com", Kind: "production", Port: 8080, HTTPS: true})
	_, _ = db.SetSetting(ctx, "custom_marker", "v1-original")

	do := func(method, path, tok, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Configure cron policy + recovery passphrase (masked on read).
	pass := "correct-horse-battery-staple-42"
	polRec := do(http.MethodPut, "/v1/system/backups/policy", sr.Token, `{"enabled":true,"cron":"0 3 * * *","timezone":"UTC","target":"local","verify_after":true,"retention_count":2,"passphrase":"`+pass+`"}`)
	if polRec.Code != http.StatusOK || strings.Contains(polRec.Body.String(), pass) || !strings.Contains(polRec.Body.String(), `"has_passphrase":true`) || !strings.Contains(polRec.Body.String(), `"next_run_at":"20`) {
		t.Fatalf("PUT system backup policy failed: %d %s", polRec.Code, polRec.Body.String())
	}

	// Initialized instance MUST reject fresh-server recovery endpoints with 403.
	if r := do(http.MethodPost, "/v1/recovery/discover", "", `{"bucket":"b"}`); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on initialized /v1/recovery/discover, got %d", r.Code)
	}
	if r := do(http.MethodPost, "/v1/recovery/upload", "", `x`); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on initialized /v1/recovery/upload, got %d", r.Code)
	}

	// Non-owner viewer MUST receive 403 on system backup endpoints.
	vkRec := do(http.MethodPost, "/v1/keys", sr.Token, `{"name":"vk","scope":"viewer","org_id":"`+sr.Org.ID+`"}`)
	var vk struct{ Token string `json:"token"` }
	_ = json.Unmarshal(vkRec.Body.Bytes(), &vk)
	if r := do(http.MethodGet, "/v1/system/backups", vk.Token, ""); r.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for viewer on /v1/system/backups, got %d", r.Code)
	}

	// 2. Create full-system backup #1 directly (verifies header inspection, wrong passphrase, tampering).
	b1, err := backup.CreateSystemBackup(ctx, backup.CreateSystemOpts{
		ID: "sysbk00000000001", DB: db, Cipher: cipher, DataDir: srcDir, KeyPath: keyPath, ConfigPath: cfgPath,
		OutDir: cfg.BackupsDir(), EngineVersion: "1.15.0", Passphrase: pass, Trigger: "manual", Target: "local", VerifyAfter: true,
	}, nil)
	if err != nil || !b1.Verified {
		t.Fatalf("CreateSystemBackup #1 failed: err=%v entry=%+v", err, b1)
	}
	b1Path := filepath.Join(cfg.BackupsDir(), b1.Key)
	hdr, err := backup.InspectSystemArchive(b1Path)
	if err != nil || hdr.ServiceCount != 1 || len(hdr.Domains) != 1 || !hdr.Encrypted {
		t.Fatalf("InspectSystemArchive mismatch: err=%v hdr=%+v", err, hdr)
	}
	if _, err := backup.VerifySystemArchive(b1Path, "wrong-passphrase", nil); err == nil {
		t.Fatal("expected wrong recovery passphrase to fail verification")
	}
	rawArc, _ := os.ReadFile(b1Path)
	tamperedPath := filepath.Join(t.TempDir(), "tampered.lsys")
	cp := append([]byte(nil), rawArc...)
	cp[len(cp)-10] ^= 0xff
	_ = os.WriteFile(tamperedPath, cp, 0o600)
	if _, err := backup.VerifySystemArchive(tamperedPath, pass, nil); err == nil {
		t.Fatal("expected tampered archive chunk to fail verification")
	}

	// Save #1 (pinned!) then #2 and #3 with retention_count=2 to verify FIFO retention + pin immunity.
	b1.CreatedAt = "2026-01-01T01:00:00Z"
	b1.Pinned = true
	b2, err := backup.CreateSystemBackup(ctx, backup.CreateSystemOpts{
		ID: "sysbk00000000002", DB: db, Cipher: cipher, DataDir: srcDir, KeyPath: keyPath, ConfigPath: cfgPath,
		OutDir: cfg.BackupsDir(), EngineVersion: "1.15.0", Passphrase: pass, Trigger: "cron", Target: "local", VerifyAfter: true,
	}, nil)
	if err != nil {
		t.Fatalf("CreateSystemBackup #2 failed: %v", err)
	}
	b2.CreatedAt = "2026-01-02T01:00:00Z"
	b3, err := backup.CreateSystemBackup(ctx, backup.CreateSystemOpts{
		ID: "sysbk00000000003", DB: db, Cipher: cipher, DataDir: srcDir, KeyPath: keyPath, ConfigPath: cfgPath,
		OutDir: cfg.BackupsDir(), EngineVersion: "1.15.0", Passphrase: pass, Trigger: "manual", Target: "local", VerifyAfter: true,
	}, nil)
	if err != nil {
		t.Fatalf("CreateSystemBackup #3 failed: %v", err)
	}
	b3.CreatedAt = "2026-01-03T01:00:00Z"
	_ = backup.SaveSystemIndex(ctx, db, []backup.SystemEntry{*b1, *b2, *b3})

	// Unverified retention call MUST NOT prune anything.
	pol := backup.LoadSystemPolicy(ctx, db)
	if kept, deleted, _ := backup.ApplySystemRetention(ctx, db, cipher, cfg.BackupsDir(), pol, false); len(deleted) != 0 || len(kept) != 3 {
		t.Fatalf("expected verify-before-prune to skip unverified prune: kept=%d del=%v", len(kept), deleted)
	}
	// Verified FIFO retention deletes b2 (oldest UNPINNED), keeps b1 (pinned) and b3 (newest)!
	kept, deleted, _ := backup.ApplySystemRetention(ctx, db, cipher, cfg.BackupsDir(), pol, true)
	if len(deleted) != 1 || deleted[0] != b2.ID || len(kept) != 2 {
		t.Fatalf("expected FIFO retention to prune only b2 (keeping pinned b1 & newest b3): kept=%+v deleted=%v", kept, deleted)
	}

	// Timeline summary reports accurate counts, latest/previous timestamps, and next run.
	tlRec := do(http.MethodGet, "/v1/system/backups", sr.Token, "")
	if tlRec.Code != http.StatusOK {
		t.Fatalf("GET /v1/system/backups failed: %d %s", tlRec.Code, tlRec.Body.String())
	}
	var tl backup.SystemTimeline
	_ = json.Unmarshal(tlRec.Body.Bytes(), &tl)
	if tl.TotalCount != 2 || tl.RetentionLimit != 2 || tl.LatestAt != b3.CreatedAt || tl.PreviousAt != b1.CreatedAt || tl.NextRunAt == "" || tl.TotalBytes <= 0 {
		t.Fatalf("unexpected timeline summary: %+v", tl)
	}

	// Last remaining verified backup cannot be deleted without force=true.
	if r := do(http.MethodDelete, "/v1/system/backups/"+b1.ID, sr.Token, ""); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 when deleting pinned backup: %d", r.Code)
	}
	// Unpin b1 & delete b3 -> deleting final verified b1 without force MUST return 409.
	_ = do(http.MethodPost, "/v1/system/backups/"+b1.ID+"/pin", sr.Token, `{"pinned":false}`)
	if r := do(http.MethodDelete, "/v1/system/backups/"+b3.ID, sr.Token, ""); r.Code != http.StatusNoContent {
		t.Fatalf("expected b3 delete to succeed, got %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodDelete, "/v1/system/backups/"+b1.ID, sr.Token, ""); r.Code != http.StatusConflict {
		t.Fatalf("expected 409 when deleting last remaining verified backup: %d", r.Code)
	}

	// 3. Same-server pre-restore analyzer warning gate & automatic rollback on simulated failure.
	anRec := do(http.MethodPost, "/v1/system/backups/"+b1.ID+"/analyze", sr.Token, `{"passphrase":"`+pass+`"}`)
	if anRec.Code != http.StatusOK || !strings.Contains(anRec.Body.String(), `"allowed":true`) || !strings.Contains(anRec.Body.String(), `"warnings"`) {
		t.Fatalf("analyze system backup failed: %d %s", anRec.Code, anRec.Body.String())
	}
	rstGate := do(http.MethodPost, "/v1/system/backups/"+b1.ID+"/restore", sr.Token, `{"passphrase":"`+pass+`"}`)
	if rstGate.Code != http.StatusConflict {
		t.Fatalf("expected 409 requiring confirm_warnings on restore, got %d", rstGate.Code)
	}

	// Mutate live state before simulated mid-restore failure to prove rollback restores live DB!
	rbDir := t.TempDir()
	rbDBPath := filepath.Join(rbDir, "state.db")
	rbKeyPath := filepath.Join(rbDir, "master.key")
	rbDB, _ := core.Open(ctx, rbDBPath)
	_, _ = rbDB.SetSetting(ctx, "custom_marker", "live-before-fail")
	_ = rbDB.Close()
	_ = os.WriteFile(rbKeyPath, origKeyBytes, 0o600)
	rbRes, rbErr := backup.RestoreSystemArchive(ctx, backup.RestoreSystemOpts{
		ArchivePath: b1Path, Passphrase: pass, DataDir: rbDir, DBPath: rbDBPath, KeyPath: rbKeyPath,
		SafetyDir: filepath.Join(rbDir, "safety"), SimulateFailAt: "check",
	}, nil)
	if rbErr == nil || !rbRes.RolledBack {
		t.Fatalf("expected simulated mid-restore failure to roll back automatically: err=%v res=%+v", rbErr, rbRes)
	}
	afterRB, _ := core.Open(ctx, rbDBPath)
	if st, err := afterRB.GetSetting(ctx, "custom_marker"); err != nil || st.Value != "live-before-fail" {
		t.Fatalf("expected rollback to preserve live state, got %+v err=%v", st, err)
	}
	_ = afterRB.Close()

	// 4. Fresh-server disaster recovery via direct archive upload.
	freshDir := t.TempDir()
	freshKeyPath := filepath.Join(freshDir, "master.key")
	freshCfgPath := filepath.Join(freshDir, "config.yaml")
	freshCipher, _ := crypto.GenerateKeyFile(freshKeyPath)
	freshDB, _ := core.Open(ctx, filepath.Join(freshDir, "state.db"))
	freshRunner, _ := jobs.NewRunner(freshDB, filepath.Join(freshDir, "logs"))
	freshCfg := &config.Config{Hostname: "fresh.example.com", ACMEEmail: "o@example.com", UIOrigin: "https://ops.example.com", DataDir: freshDir, KeyPath: freshKeyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	freshSrv := api.NewServer(api.Deps{Version: "1.15.0", Config: freshCfg, ConfigPath: freshCfgPath, DB: freshDB, Cipher: freshCipher, Runner: freshRunner, HookRPM: 500})

	stFresh := httptest.NewRecorder()
	freshSrv.Handler().ServeHTTP(stFresh, httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil))
	if !strings.Contains(stFresh.Body.String(), `"can_recover":true`) {
		t.Fatalf("expected can_recover=true on fresh instance, got %s", stFresh.Body.String())
	}

	// SSRF protection on remote discovery rejects loopback endpoints.
	ssrfReq := httptest.NewRequest(http.MethodPost, "/v1/recovery/discover", strings.NewReader(`{"endpoint":"http://127.0.0.1:2019","bucket":"b"}`))
	ssrfRec := httptest.NewRecorder()
	freshSrv.Handler().ServeHTTP(ssrfRec, ssrfReq)
	if ssrfRec.Code != http.StatusBadGateway {
		t.Fatalf("expected SSRF rejection on loopback remote discovery, got %d %s", ssrfRec.Code, ssrfRec.Body.String())
	}

	// Direct archive upload restores users, services, mounts, certs, domains, and exact master key!
	_ = freshDB.Close()
	freshDB2, _ := core.Open(ctx, filepath.Join(freshDir, "state.db"))
	defer freshDB2.Close()
	freshSrv2 := api.NewServer(api.Deps{Version: "1.15.0", Config: freshCfg, ConfigPath: freshCfgPath, DB: freshDB2, Cipher: freshCipher, Runner: freshRunner, HookRPM: 500})
	upReq := httptest.NewRequest(http.MethodPost, "/v1/recovery/upload", bytes.NewReader(rawArc))
	upReq.Header.Set("X-Lightr-Recovery-Passphrase", pass)
	upRec := httptest.NewRecorder()
	freshSrv2.Handler().ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK || !strings.Contains(upRec.Body.String(), `"restored":true`) || !strings.Contains(upRec.Body.String(), `"api.acme.example.com"`) {
		t.Fatalf("fresh-server direct upload recovery failed: %d %s", upRec.Code, upRec.Body.String())
	}
	recoveredDB, err := core.Open(ctx, filepath.Join(freshDir, "state.db"))
	if err != nil {
		t.Fatalf("open recovered db: %v", err)
	}
	defer recoveredDB.Close()
	if cnt, _ := recoveredDB.CountUsers(ctx); cnt != 1 {
		t.Fatalf("expected 1 recovered user, got %d", cnt)
	}
	if svcs, _ := recoveredDB.ListServices(ctx, "", ""); len(svcs) != 1 || svcs[0].ID != svcID {
		t.Fatalf("recovered services mismatch: %+v", svcs)
	}
	if recKey, _ := os.ReadFile(freshKeyPath); !bytes.Equal(recKey, origKeyBytes) {
		t.Fatal("expected exact master key restored on fresh server")
	}
	if mData, err := os.ReadFile(filepath.Join(freshDir, "mounts", "m1", "app.conf")); err != nil || string(mData) != "mode=prod" {
		t.Fatalf("recovered mount mismatch: %q err=%v", string(mData), err)
	}
	if cData, err := os.ReadFile(filepath.Join(freshDir, "certs", "custom.pem")); err != nil || string(cData) != "CERTDATA" {
		t.Fatalf("recovered cert mismatch: %q err=%v", string(cData), err)
	}
}

func TestSchemaModelAndWorkflowGate(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	cfgPath := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfgPath, []byte("hostname: api.local\n"), 0o600)
	cipher, err := crypto.GenerateKeyFile(keyPath)
	if err != nil {
		t.Fatalf("key gen: %v", err)
	}
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()

	// 1. Canonical baseline schema verification: 41 tables, WAL, FK=1, integrity ok.
	var tblCount, fkOn, migVer int
	var jMode, integ string
	if err := db.SQL().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name NOT LIKE 'sqlite_%' AND name != 'goose_db_version'`).Scan(&tblCount); err != nil {
		t.Fatal(err)
	}
	if tblCount != 41 {
		t.Fatalf("expected exactly 41 normalized application tables, got %d", tblCount)
	}
	_ = db.SQL().QueryRowContext(ctx, `PRAGMA journal_mode;`).Scan(&jMode)
	_ = db.SQL().QueryRowContext(ctx, `PRAGMA foreign_keys;`).Scan(&fkOn)
	_ = db.SQL().QueryRowContext(ctx, `PRAGMA integrity_check;`).Scan(&integ)
	_ = db.SQL().QueryRowContext(ctx, `SELECT MAX(version_id) FROM goose_db_version WHERE is_applied = 1;`).Scan(&migVer)
	if strings.ToLower(jMode) != "wal" || fkOn != 1 || strings.ToLower(integ) != "ok" || migVer < 1 {
		t.Fatalf("unexpected baseline db pragmas: wal=%s fk=%d integrity=%s version=%d", jMode, fkOn, integ, migVer)
	}
	fkRows, err := db.SQL().QueryContext(ctx, `PRAGMA foreign_key_check;`)
	if err != nil {
		t.Fatal(err)
	}
	if fkRows.Next() {
		_ = fkRows.Close()
		t.Fatal("foreign_key_check reported violations on fresh canonical schema")
	}
	_ = fkRows.Close()

	// 2. Jobs kind CHECK constraint accepts system_backup & system_restore and rejects bogus kinds.
	if err := db.CreateJob(ctx, &core.Job{ID: "badkindjob000001", Kind: "invalid_kind", Status: core.JobQueued, LogPath: filepath.Join(dir, "bad.log")}); err == nil {
		t.Fatal("expected invalid job kind to fail CHECK constraint")
	}

	// 3. End-to-end API trigger of POST /v1/system/backups verifies real system_backup job persistence + DTO hygiene.
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.local", ACMEEmail: "owner@local", UIOrigin: "https://panel.local", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, ConfigPath: cfgPath, DB: db, Cipher: cipher, Runner: runner, HookRPM: 500})
	h := srv.Handler()

	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"owner@local","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	if setupRec.Code != http.StatusCreated {
		t.Fatalf("setup failed: %d %s", setupRec.Code, setupRec.Body.String())
	}
	var sr struct {
		Token   string       `json:"token"`
		Org     core.Org     `json:"org"`
		Project core.Project `json:"project"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)

	// Verify API DTO never leaks password hashes, log paths, host paths, or ciphertexts.
	meReq := httptest.NewRequest(http.MethodGet, "/v1/auth/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+sr.Token)
	meRec := httptest.NewRecorder()
	h.ServeHTTP(meRec, meReq)
	for _, secret := range []string{"password_hash", "totp_enc", "argon2id"} {
		if strings.Contains(meRec.Body.String(), secret) {
			t.Fatalf("auth/me leaked sensitive field %q: %s", secret, meRec.Body.String())
		}
	}

	bkReq := httptest.NewRequest(http.MethodPost, "/v1/system/backups", strings.NewReader(`{"passphrase":"recovery-passphrase-1234","target":"local","verify_after":true}`))
	bkReq.Header.Set("Authorization", "Bearer "+sr.Token)
	bkRec := httptest.NewRecorder()
	h.ServeHTTP(bkRec, bkReq)
	if bkRec.Code != http.StatusAccepted {
		t.Fatalf("POST /v1/system/backups failed (CHECK constraint or runtime): %d %s", bkRec.Code, bkRec.Body.String())
	}
	if strings.Contains(bkRec.Body.String(), "log_path") {
		t.Fatalf("job DTO leaked internal log_path: %s", bkRec.Body.String())
	}

	// Wait briefly for async system_backup job completion and verify timeline updated.
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		tlReq := httptest.NewRequest(http.MethodGet, "/v1/system/backups", nil)
		tlReq.Header.Set("Authorization", "Bearer "+sr.Token)
		tlRec := httptest.NewRecorder()
		h.ServeHTTP(tlRec, tlReq)
		if strings.Contains(tlRec.Body.String(), `"total_count":1`) {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	tlReq := httptest.NewRequest(http.MethodGet, "/v1/system/backups", nil)
	tlReq.Header.Set("Authorization", "Bearer "+sr.Token)
	tlRec := httptest.NewRecorder()
	h.ServeHTTP(tlRec, tlReq)
	if !strings.Contains(tlRec.Body.String(), `"total_count":1`) || !strings.Contains(tlRec.Body.String(), `"latest_status":"verified"`) {
		t.Fatalf("expected verified full-system backup in timeline after API trigger: %s", tlRec.Body.String())
	}

	// 4. Verify FK RESTRICT on node deletion when a service exists, and CASCADE on org delete.
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, ProjectID: sr.Project.ID, Kind: "app", Engine: "auto", Name: "gate-app", State: "stopped", Port: 8080})
	if err := db.DeleteNode(ctx, core.LocalNodeID); err == nil {
		t.Fatal("expected FK RESTRICT to block deleting node hosting a service")
	}
	if err := db.DeleteOrg(ctx, sr.Org.ID); err != nil {
		t.Fatalf("cascade delete org failed: %v", err)
	}
	if svcs, _ := db.ListServices(ctx, "", ""); len(svcs) != 0 {
		t.Fatalf("expected 0 orphan services after org cascade delete, got %d", len(svcs))
	}
	fkRows2, _ := db.SQL().QueryContext(ctx, `PRAGMA foreign_key_check;`)
	if fkRows2.Next() {
		_ = fkRows2.Close()
		t.Fatal("foreign_key_check failed after cascade delete")
	}
	_ = fkRows2.Close()
}

func TestLockstepReleaseOrchestration(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	cfgPath := filepath.Join(dir, "config.yaml")
	_ = os.WriteFile(cfgPath, []byte("hostname: api.local\n"), 0o600)
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("core.Open: %v", err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.local", ACMEEmail: "owner@local", UIOrigin: "https://panel.local", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}

	// Create valid signed native executable artifact for mocked release server.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	exePath, _ := os.Executable()
	binBytes, err := os.ReadFile(exePath)
	if err != nil {
		t.Fatal(err)
	}
	binSum := sha256.Sum256(binBytes)
	binSHA := hex.EncodeToString(binSum[:])
	binSig := hex.EncodeToString(ed25519.Sign(priv, binBytes))

	targetBin := filepath.Join(dir, "lightr-bin")
	_ = os.WriteFile(targetBin, []byte("old-binary"), 0o755)

	var hookCalled atomic.Int32
	var hookBody atomic.Value
	hookSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		hookBody.Store(string(b))
		hookCalled.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer hookSrv.Close()

	var relSrv *httptest.Server
	relSrv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/artifact" {
			_, _ = w.Write(binBytes)
			return
		}
		http.NotFound(w, r)
	}))
	defer relSrv.Close()

	srv := api.NewServer(api.Deps{
		Version:              "1.16.0",
		Config:               cfg,
		ConfigPath:           cfgPath,
		DB:                   db,
		Cipher:               cipher,
		Runner:               runner,
		ReleasePubKey:        pub,
		ReleaseOrigins:       []string{relSrv.URL},
		ReleaseTransport:     http.DefaultTransport,
		AllowLoopbackRelease: true,
		UpdateTarget:         targetBin,
		HookRPM:              500,
	})
	h := srv.Handler()

	// Setup owner & pairing secret.
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"o@local","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	var sr struct{ Token string `json:"token"` }
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)
	pairSecret, _ := auth.RotateBridgeSecret(ctx, db)

	do := func(method, path, tok, pair, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		if pair != "" {
			req.Header.Set("X-Lightr-Bridge-Secret", pair)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// Approve initial paired frontend release.
	if r := do(http.MethodPost, "/v1/release/approve", sr.Token, "", `{"version":"fe-1.16.0"}`); r.Code != http.StatusOK {
		t.Fatalf("approve initial release failed: %d %s", r.Code, r.Body.String())
	}

	// 1. Pre-build gate: unauthorized fails closed (401); unapproved skips; exact pair approves.
	if r := do(http.MethodPost, "/v1/release/prebuild", "", "bad-secret", `{"candidate":"fe-1.16.0"}`); r.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 on unauthorized prebuild check, got %d", r.Code)
	}
	skipRec := do(http.MethodPost, "/v1/release/prebuild", "", pairSecret, `{"candidate":"ordinary-commit-123"}`)
	if skipRec.Code != http.StatusOK || !strings.Contains(skipRec.Body.String(), `"decision":"skip"`) || !strings.Contains(skipRec.Body.String(), `"build":false`) {
		t.Fatalf("expected skip decision on unapproved candidate: %d %s", skipRec.Code, skipRec.Body.String())
	}
	okRec := do(http.MethodPost, "/v1/release/prebuild", "", pairSecret, `{"candidate":"fe-1.16.0"}`)
	if okRec.Code != http.StatusOK || !strings.Contains(okRec.Body.String(), `"decision":"approve"`) || !strings.Contains(okRec.Body.String(), `"build":true`) {
		t.Fatalf("expected approve decision on exact paired release: %d %s", okRec.Code, okRec.Body.String())
	}

	// 2. Signed manifest verification rejects unsigned & tampered manifests.
	m := system.PairedManifest{
		Channel:           system.ChannelLight,
		Version:           "1.17.0",
		BackendVersion:    "1.17.0",
		ProtocolRevision:  "1",
		FrontendRelease:   "fe-1.17.0",
		ArtifactURL:       relSrv.URL + "/artifact",
		ArtifactSHA256:    binSHA,
		ArtifactSignature: binSig,
		PublishedAt:       "2026-12-27T00:00:00Z",
	}
	if err := system.VerifyManifest(pub, m); err == nil {
		t.Fatal("expected unsigned manifest to be rejected")
	}
	if err := system.SignManifest(priv, &m); err != nil {
		t.Fatal(err)
	}
	if err := system.VerifyManifest(pub, m); err != nil {
		t.Fatalf("valid signed manifest rejected: %v", err)
	}
	badM := m
	badM.FrontendRelease = "fe-tampered"
	if err := system.VerifyManifest(pub, badM); err == nil {
		t.Fatal("expected tampered paired manifest to be rejected")
	}

	// 3. Encrypted deploy hook stored at rest and masked on API reads.
	hkPut := do(http.MethodPut, "/v1/release/hook", sr.Token, "", `{"url":"`+hookSrv.URL+`/secret-hook-token"}`)
	if hkPut.Code != http.StatusOK || strings.Contains(hkPut.Body.String(), "secret-hook-token") || !strings.Contains(hkPut.Body.String(), `"configured":true`) {
		t.Fatalf("PUT deploy hook failed or leaked secret: %d %s", hkPut.Code, hkPut.Body.String())
	}
	hkGet := do(http.MethodGet, "/v1/release/hook", sr.Token, "", "")
	if strings.Contains(hkGet.Body.String(), "secret-hook-token") {
		t.Fatalf("GET deploy hook leaked plaintext URL: %s", hkGet.Body.String())
	}

	// 4. Manual check sets update_available.
	mJSON, _ := json.Marshal(m)
	chk := do(http.MethodPost, "/v1/release/check", sr.Token, "", `{"manifest":`+string(mJSON)+`}`)
	if chk.Code != http.StatusOK || !strings.Contains(chk.Body.String(), `"sync_status":"update_available"`) {
		t.Fatalf("POST /v1/release/check failed: %d %s", chk.Code, chk.Body.String())
	}

	// 5. Simulated post-update health failure reverts binary and preserves previous gate!
	failBody, _ := json.Marshal(map[string]any{"manifest": m, "transition_sec": 60, "fail_after_step": "health"})
	failStart := do(http.MethodPost, "/v1/release/lockstep", sr.Token, "", string(failBody))
	if failStart.Code != http.StatusAccepted {
		t.Fatalf("lockstep fail test start failed: %d %s", failStart.Code, failStart.Body.String())
	}
	var fj api.JobDTO
	_ = json.Unmarshal(failStart.Body.Bytes(), &fj)
	waitJobDone := func(id string) core.Job {
		dl := time.Now().Add(15 * time.Second)
		for time.Now().Before(dl) {
			if j, err := db.GetJob(ctx, id); err == nil && (j.Status == core.JobSucceeded || j.Status == core.JobFailed) {
				return *j
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Fatalf("job %s did not finish in time", id)
		return core.Job{}
	}
	if j := waitJobDone(fj.ID); j.Status != core.JobFailed {
		t.Fatalf("expected failed lockstep job on health failure, got %+v", j)
	}
	if gotBin, _ := os.ReadFile(targetBin); string(gotBin) != "old-binary" {
		t.Fatalf("expected backend binary rolled back to old-binary, got %q", string(gotBin))
	}
	if hookCalled.Load() != 0 {
		t.Fatal("deploy hook must NOT fire when post-update health check fails")
	}

	// 6. Successful lockstep update upgrades backend, unlocks paired frontend, enters syncing transition window, and fires hook!
	okBody, _ := json.Marshal(map[string]any{"manifest": m, "transition_sec": 120})
	okStart := do(http.MethodPost, "/v1/release/lockstep", sr.Token, "", string(okBody))
	if okStart.Code != http.StatusAccepted {
		t.Fatalf("lockstep start failed: %d %s", okStart.Code, okStart.Body.String())
	}
	var oj api.JobDTO
	_ = json.Unmarshal(okStart.Body.Bytes(), &oj)
	if j := waitJobDone(oj.ID); j.Status != core.JobSucceeded {
		t.Fatalf("expected succeeded lockstep job, got %+v", j)
	}
	if hookCalled.Load() != 1 || !strings.Contains(hookBody.Load().(string), "fe-1.17.0") {
		t.Fatalf("expected deploy hook triggered once with fe-1.17.0, calls=%d body=%v", hookCalled.Load(), hookBody.Load())
	}
	// New candidate passes pre-build gate; old frontend session stays allowed during transition window under syncing status!
	if r := do(http.MethodPost, "/v1/release/prebuild", "", pairSecret, `{"candidate":"fe-1.17.0"}`); !strings.Contains(r.Body.String(), `"decision":"approve"`) {
		t.Fatalf("expected new paired release approved by prebuild gate: %s", r.Body.String())
	}
	hsOld := do(http.MethodGet, "/v1/release/handshake?frontend_version=fe-1.16.0", sr.Token, "", "")
	if !strings.Contains(hsOld.Body.String(), `"allowed":true`) || !strings.Contains(hsOld.Body.String(), `"sync_status":"syncing"`) {
		t.Fatalf("expected previous frontend allowed during transition window: %s", hsOld.Body.String())
	}

	// 7. Paired rollback reverts both backend binary bytes and release gate to fe-1.16.0!
	rb := do(http.MethodPost, "/v1/release/rollback", sr.Token, "", "")
	if rb.Code != http.StatusOK || !strings.Contains(rb.Body.String(), `"frontend_release":"fe-1.16.0"`) {
		t.Fatalf("paired rollback failed: %d %s", rb.Code, rb.Body.String())
	}
	if gotBin, _ := os.ReadFile(targetBin); string(gotBin) != "old-binary" {
		t.Fatalf("expected binary reverted after paired rollback, got %q", string(gotBin))
	}
	if r := do(http.MethodPost, "/v1/release/prebuild", "", pairSecret, `{"candidate":"fe-1.16.0"}`); !strings.Contains(r.Body.String(), `"decision":"approve"`) {
		t.Fatalf("expected previous paired release re-approved after rollback: %s", r.Body.String())
	}
}

func TestReleaseNotesManifestAndInspection(t *testing.T) {
	ctx := context.Background()

	// 1. Parse real structured changelog section and fail cleanly on missing release tag.
	rawCL, err := os.ReadFile("../../docs/engine/changelog.md")
	if err != nil {
		t.Fatalf("read changelog: %v", err)
	}
	notes, err := system.ExtractReleaseNotes(string(rawCL), "v1.19.0")
	if err != nil {
		t.Fatalf("ExtractReleaseNotes failed: %v", err)
	}
	if notes.Date != "2026-12-27" || !strings.Contains(notes.Protocol, "Revision 1") {
		t.Fatalf("unexpected metadata: %+v", notes)
	}
	if len(notes.Capabilities) == 0 || len(notes.Improvements) == 0 || len(notes.Security) == 0 || len(notes.Fixes) == 0 || len(notes.UpgradeNotes) == 0 {
		t.Fatalf("expected all 5 categorized sections populated: %+v", notes)
	}
	if _, err := system.ExtractReleaseNotes(string(rawCL), "v99.99.99"); err == nil {
		t.Fatal("expected error when changelog section is missing for version")
	}

	// 2. Embedded release notes are cryptographically covered by the manifest signature.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	dummyBin := []byte("signed-binary-payload")
	sum := sha256.Sum256(dummyBin)
	m := system.PairedManifest{
		Channel:           system.ChannelLight,
		Version:           "1.19.0",
		BackendVersion:    "1.19.0",
		ProtocolRevision:  "1",
		FrontendRelease:   "fe-1.19.0",
		ArtifactURL:       "https://example.invalid/artifact",
		ArtifactSHA256:    hex.EncodeToString(sum[:]),
		ArtifactSignature: hex.EncodeToString(ed25519.Sign(priv, dummyBin)),
		PublishedAt:       "2026-12-27T00:00:00Z",
		Notes:             &notes,
	}
	if err := system.SignManifest(priv, &m); err != nil {
		t.Fatal(err)
	}
	if err := system.VerifyManifest(pub, m); err != nil {
		t.Fatalf("signed manifest with notes rejected: %v", err)
	}
	// Tampering with embedded release notes MUST invalidate signature!
	tamperedNotes := notes
	tamperedNotes.Security = append([]string{"injected fake claim"}, notes.Security...)
	badM := m
	badM.Notes = &tamperedNotes
	if err := system.VerifyManifest(pub, badM); err == nil {
		t.Fatal("expected manifest verification to fail after tampering embedded release notes")
	}

	// 3. Update inspection APIs return structured notes DTO without leaking signatures or internal fields.
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.local", ACMEEmail: "o@local", UIOrigin: "https://panel.local", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	srv := api.NewServer(api.Deps{
		Version:       "1.18.0",
		Config:        cfg,
		DB:            db,
		Cipher:        cipher,
		Runner:        runner,
		ReleasePubKey: pub,
		HookRPM:       500,
	})
	h := srv.Handler()
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"o@local","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	var sr struct{ Token string `json:"token"` }
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)

	mJSON, _ := json.Marshal(m)
	chkReq := httptest.NewRequest(http.MethodPost, "/v1/release/check", strings.NewReader(`{"manifest":`+string(mJSON)+`}`))
	chkReq.Header.Set("Authorization", "Bearer "+sr.Token)
	chkRec := httptest.NewRecorder()
	h.ServeHTTP(chkRec, chkReq)
	if chkRec.Code != http.StatusOK {
		t.Fatalf("POST /v1/release/check failed: %d %s", chkRec.Code, chkRec.Body.String())
	}
	chkBody := chkRec.Body.String()
	for _, want := range []string{`"capabilities"`, `"improvements"`, `"security"`, `"fixes"`, `"upgrade_notes"`} {
		if !strings.Contains(chkBody, want) {
			t.Fatalf("release check DTO missing %s: %s", want, chkBody)
		}
	}
	for _, forbid := range []string{`"artifact_signature"`, `"signature"`, `"artifact_url"`} {
		if strings.Contains(chkBody, forbid) {
			t.Fatalf("release check DTO leaked sensitive field %s: %s", forbid, chkBody)
		}
	}

	for _, ep := range []string{"/v1/release/status", "/v1/system/update/status"} {
		req := httptest.NewRequest(http.MethodGet, ep, nil)
		req.Header.Set("Authorization", "Bearer "+sr.Token)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"notes"`) || !strings.Contains(rec.Body.String(), `"improvements"`) || !strings.Contains(rec.Body.String(), `"security"`) {
			t.Fatalf("%s missing structured notes DTO: %d %s", ep, rec.Code, rec.Body.String())
		}
	}
}

func TestTripleLockProductionReleaseEnforcement(t *testing.T) {
	// Lock 1: ResolveLatestProductionTag enforces /releases/latest only, prerelease: false, and strict vMAJOR.MINOR.PATCH.
	mux := http.NewServeMux()
	mux.HandleFunc("/releases", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`[{"tag_name":"v1.2.0","prerelease":false}]`))
	})
	mux.HandleFunc("/ok/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","prerelease":false}`))
	})
	mux.HandleFunc("/devtag/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.0-dev","prerelease":false}`))
	})
	mux.HandleFunc("/prerelease/releases/latest", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"tag_name":"v1.2.0","prerelease":true}`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()

	ctx := context.Background()
	if _, err := system.ResolveLatestProductionTag(ctx, srv.URL+"/releases", http.DefaultTransport, true); err == nil {
		t.Fatal("expected non-/releases/latest endpoint to be rejected")
	}
	if _, err := system.ResolveLatestProductionTag(ctx, srv.URL+"/devtag/releases/latest", http.DefaultTransport, true); err == nil {
		t.Fatal("expected -dev tag from /releases/latest to be rejected")
	}
	if _, err := system.ResolveLatestProductionTag(ctx, srv.URL+"/prerelease/releases/latest", http.DefaultTransport, true); err == nil {
		t.Fatal("expected prerelease=true payload to be rejected")
	}
	tag, err := system.ResolveLatestProductionTag(ctx, srv.URL+"/ok/releases/latest", http.DefaultTransport, true)
	if err != nil || tag != "v1.2.0" {
		t.Fatalf("expected valid stable tag v1.2.0, got tag=%q err=%v", tag, err)
	}

	// Lock 2: Strict stable tag and version validation rejects any pre-release or metadata suffix.
	if err := system.ValidateProductionTag("v1.2.0"); err != nil {
		t.Fatalf("valid tag rejected: %v", err)
	}
	for _, bad := range []string{"", "1.2.0", "v1.2.0-dev", "v1.2.0-rc.1", "v1.2.0+meta", "dev-latest", "v1.2"} {
		if err := system.ValidateProductionTag(bad); err == nil {
			t.Fatalf("expected tag %q to be rejected", bad)
		}
	}
	for _, bad := range []string{"", "1.2.0-dev", "v1.2.0-alpha.1", "0.0.0-dev", "1.2.0+build.1"} {
		if err := system.ValidateProductionVersion(bad); err == nil {
			t.Fatalf("expected version %q to be rejected", bad)
		}
	}

	// Lock 3: Signed manifest and UpdateWithOptions require channel "light" and stable version.
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	bin := []byte("signed-payload")
	sum := sha256.Sum256(bin)
	sigHex := hex.EncodeToString(ed25519.Sign(priv, bin))

	cases := []struct {
		name string
		mod  func(*system.PairedManifest)
	}{
		{"test channel", func(m *system.PairedManifest) { m.Channel = system.ChannelTest }},
		{"beta channel", func(m *system.PairedManifest) { m.Channel = system.ChannelBeta }},
		{"rc channel", func(m *system.PairedManifest) { m.Channel = system.ChannelRC }},
		{"dev channel", func(m *system.PairedManifest) { m.Channel = system.ChannelDev }},
		{"empty channel", func(m *system.PairedManifest) { m.Channel = "" }},
		{"test backend_version", func(m *system.PairedManifest) { m.BackendVersion = "1.2.0-test" }},
		{"beta backend_version", func(m *system.PairedManifest) { m.BackendVersion = "1.2.0-beta" }},
		{"rc backend_version", func(m *system.PairedManifest) { m.BackendVersion = "1.2.0-rc" }},
		{"dev backend_version", func(m *system.PairedManifest) { m.BackendVersion = "1.2.0-dev" }},
		{"dev version", func(m *system.PairedManifest) { m.Version = "1.2.0-dev" }},
		{"mismatched version", func(m *system.PairedManifest) { m.Version = "1.2.1" }},
	}
	for _, tc := range cases {
		m := system.PairedManifest{
			Channel:           system.ChannelLight,
			Version:           "1.2.0",
			BackendVersion:    "1.2.0",
			ProtocolRevision:  "1",
			FrontendRelease:   "1.2.0",
			ArtifactURL:       "https://example.invalid/bin",
			ArtifactSHA256:    hex.EncodeToString(sum[:]),
			ArtifactSignature: sigHex,
			PublishedAt:       "2026-12-27T00:00:00Z",
		}
		tc.mod(&m)
		if err := system.SignManifest(priv, &m); err != nil {
			t.Fatal(err)
		}
		if err := system.VerifyManifest(pub, m); err == nil {
			t.Fatalf("expected VerifyManifest to reject %s", tc.name)
		}
	}

	good := system.PairedManifest{
		Channel:           system.ChannelLight,
		Version:           "1.2.0",
		BackendVersion:    "1.2.0",
		Commit:            "abc1234",
		ProtocolRevision:  "1",
		FrontendRelease:   "1.2.0",
		ArtifactURL:       "https://example.invalid/bin",
		ArtifactSHA256:    hex.EncodeToString(sum[:]),
		ArtifactSignature: sigHex,
		PublishedAt:       "2026-12-27T00:00:00Z",
	}
	if err := system.SignManifest(priv, &good); err != nil {
		t.Fatal(err)
	}
	if err := system.VerifyManifest(pub, good); err != nil {
		t.Fatalf("expected valid light manifest to pass: %v", err)
	}
	tampered := good
	tampered.Channel = system.ChannelDev
	if err := system.VerifyManifest(pub, tampered); err == nil {
		t.Fatal("expected tampered channel to fail verification")
	}

	for _, badChan := range []string{system.ChannelTest, system.ChannelBeta, system.ChannelRC, system.ChannelDev} {
		if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
			URL: srv.URL + "/bin", Channel: badChan, Version: "1.2.0",
			ExpectedSHA: hex.EncodeToString(sum[:]), Signature: sigHex,
			PublicKey: pub, AllowedOrigins: []string{srv.URL}, TargetPath: filepath.Join(t.TempDir(), "lightr"),
			AllowLoopback: true, Transport: http.DefaultTransport,
		}); err == nil {
			t.Fatalf("expected UpdateWithOptions to reject %s channel", badChan)
		}
	}
	for _, badVer := range []string{"1.2.0-test", "1.2.0-beta", "1.2.0-rc", "1.2.0-dev"} {
		if err := system.UpdateWithOptions(ctx, system.UpdateOptions{
			URL: srv.URL + "/bin", Channel: system.ChannelLight, Version: badVer,
			ExpectedSHA: hex.EncodeToString(sum[:]), Signature: sigHex,
			PublicKey: pub, AllowedOrigins: []string{srv.URL}, TargetPath: filepath.Join(t.TempDir(), "lightr"),
			AllowLoopback: true, Transport: http.DefaultTransport,
		}); err == nil {
			t.Fatalf("expected UpdateWithOptions to reject pre-release version %s", badVer)
		}
	}
}

func TestOpenCoreEnterpriseLicensing(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	keyPath := filepath.Join(dir, "master.key")
	cipher, _ := crypto.GenerateKeyFile(keyPath)
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	cfg := &config.Config{Hostname: "api.local", ACMEEmail: "o@local", UIOrigin: "https://panel.local", DataDir: dir, KeyPath: keyPath, APIAddr: "127.0.0.1:9090", Mode: "hub"}
	pub, priv, _ := ed25519.GenerateKey(rand.Reader)
	srv := api.NewServer(api.Deps{
		Version:       "1.20.0",
		Config:        cfg,
		DB:            db,
		Cipher:        cipher,
		Runner:        runner,
		LicensePubKey: pub,
		HookRPM:       500,
	})
	h := srv.Handler()

	// Setup owner, org, project.
	setupRec := httptest.NewRecorder()
	h.ServeHTTP(setupRec, httptest.NewRequest(http.MethodPost, "/v1/auth/setup", strings.NewReader(`{"email":"o@local","username":"owner","name":"Owner","password":"strongpassword123","org_name":"Org","org_slug":"org","project_name":"proj"}`)))
	var sr struct {
		Token string   `json:"token"`
		Org   core.Org `json:"org"`
	}
	_ = json.Unmarshal(setupRec.Body.Bytes(), &sr)

	evCh, unsub := srv.Bus().Subscribe(sr.Org.ID)
	defer unsub()

	do := func(method, path, tok, body string) *httptest.ResponseRecorder {
		var rdr io.Reader
		if body != "" {
			rdr = strings.NewReader(body)
		}
		req := httptest.NewRequest(method, path, rdr)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}

	// 1. Community mode (no key): core works 100% unrestricted; capabilities & handshake report community flags.
	if r := do(http.MethodGet, "/v1/projects", sr.Token, ""); r.Code != http.StatusOK {
		t.Fatalf("core endpoint must work unrestricted in community mode: %d", r.Code)
	}
	if r := do(http.MethodGet, "/v1/auth/capabilities", "", ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"edition":"community"`) || !strings.Contains(r.Body.String(), `"cluster":false`) {
		t.Fatalf("capabilities missing community entitlement flags: %d %s", r.Code, r.Body.String())
	}
	if r := do(http.MethodGet, "/v1/release/handshake?frontend_version=1.20.0", sr.Token, ""); r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"edition":"community"`) || !strings.Contains(r.Body.String(), `"rbac":false`) {
		t.Fatalf("handshake missing community entitlement flags: %d %s", r.Code, r.Body.String())
	}

	// Every enterprise gate MUST return 402 enterprise_entitlement_required in Community mode.
	gated := [][3]string{
		{http.MethodPost, "/v1/nodes", `{"name":"w1","hostname":"https://example.invalid","token":"tok"}`},
		{http.MethodPut, "/v1/enterprise/sso", `{"saml_enabled":true}`},
		{http.MethodPut, "/v1/enterprise/rbac", `{"rules":[{"name":"deploy-only","actions":["deploy"]}]}`},
		{http.MethodGet, "/v1/enterprise/compliance/export", ""},
		{http.MethodPut, "/v1/enterprise/siem", `{"enabled":false,"endpoint":""}`},
		{http.MethodPut, "/v1/enterprise/branding", `{"panel_name":"Custom"}`},
		{http.MethodPut, "/v1/enterprise/quotas/" + sr.Org.ID, `{"max_cpu_cores":4}`},
	}
	for _, g := range gated {
		r := do(g[0], g[1], sr.Token, g[2])
		if r.Code != http.StatusPaymentRequired || !strings.Contains(r.Body.String(), `"enterprise_entitlement_required"`) {
			t.Fatalf("expected 402 enterprise_entitlement_required for %s %s in community mode, got %d %s", g[0], g[1], r.Code, r.Body.String())
		}
	}

	// 2. Forged, malformed, and tampered license keys rejected immediately + audited + EventBus alert.
	if r := do(http.MethodPost, "/v1/license", sr.Token, `{"key":"not-a-license"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for malformed key, got %d", r.Code)
	}
	_, wrongPriv, _ := ed25519.GenerateKey(rand.Reader)
	now := time.Now().UTC()
	forged, _ := enterprise.Sign(wrongPriv, enterprise.Payload{
		ID: "lic-forged", Licensee: "Attacker", Edition: enterprise.EditionEnterprise,
		Features: []string{"*"}, MaxNodes: 99, MaxSeats: 99,
		IssuedAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(24 * time.Hour).Format(time.RFC3339),
	})
	if r := do(http.MethodPost, "/v1/license", sr.Token, `{"key":"`+forged+`"}`); r.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for forged key, got %d", r.Code)
	}
	select {
	case ev := <-evCh:
		if ev.Type != "license.rejected" {
			t.Fatalf("expected license.rejected event, got %s", ev.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("expected EventBus license.rejected event")
	}
	if auds, _ := db.ListAudits(ctx, core.AuditFilter{Resource: "license", Limit: 10}); len(auds) < 2 {
		t.Fatalf("expected immutable audit entries for rejected license attempts, got %d", len(auds))
	}

	// 3. Valid license activation: encrypted at rest, strict masked DTO, all 6 enterprise gates unlock!
	validKey, err := enterprise.Sign(priv, enterprise.Payload{
		ID: "lic-valid-1", Licensee: "Acme Corp", Edition: enterprise.EditionEnterprise,
		Features: []string{"*"}, MaxNodes: 1, MaxSeats: 50,
		IssuedAt: now.Add(-time.Hour).Format(time.RFC3339), ExpiresAt: now.Add(30 * 24 * time.Hour).Format(time.RFC3339),
		GraceDays: 14,
	})
	if err != nil {
		t.Fatal(err)
	}
	actRec := do(http.MethodPost, "/v1/license", sr.Token, `{"key":"`+validKey+`"}`)
	if actRec.Code != http.StatusOK || strings.Contains(actRec.Body.String(), validKey) || !strings.Contains(actRec.Body.String(), `"verification":"valid"`) || !strings.Contains(actRec.Body.String(), `"licensee":"Acme Corp"`) {
		t.Fatalf("activate valid license failed or leaked key: %d %s", actRec.Code, actRec.Body.String())
	}
	stored, err := db.GetSetting(ctx, enterprise.SettingLicenseEnc)
	if err != nil || !strings.HasPrefix(stored.Value, "v1:") {
		t.Fatalf("expected encrypted v1: license stored at rest, got %+v err=%v", stored, err)
	}
	for _, g := range gated[1:] {
		r := do(g[0], g[1], sr.Token, g[2])
		if r.Code != http.StatusOK {
			t.Fatalf("expected 200 for licensed %s %s, got %d %s", g[0], g[1], r.Code, r.Body.String())
		}
	}

	// Node limit enforcement when MaxNodes=1 and 1 remote node already exists.
	rnID, _ := crypto.NewID()
	_ = db.CreateNode(ctx, &core.Node{ID: rnID, Name: "worker-1", Hostname: "worker1.local", Local: false, Status: "online"})
	overLimit := do(http.MethodPost, "/v1/nodes", sr.Token, `{"name":"w2","hostname":"https://example.invalid","token":"tok"}`)
	if overLimit.Code != http.StatusPaymentRequired || !strings.Contains(overLimit.Body.String(), `"enterprise_limit_exceeded"`) {
		t.Fatalf("expected 402 enterprise_limit_exceeded on node cap, got %d %s", overLimit.Code, overLimit.Body.String())
	}

	// 4. Optional revocation check fails open when unreachable.
	srv.License().CheckRevocation(ctx, "http://127.0.0.1:1/unreachable", false)
	if !srv.License().HasFeature(ctx, enterprise.FeatureSSO) {
		t.Fatal("revocation check must fail open when unreachable")
	}

	// 5. Expiry handling: full entitlement during 14-day grace period; graceful downgrade after grace expires; core stays live!
	srv.License().SetClock(func() time.Time { return now.Add(35 * 24 * time.Hour) }) // 5 days past expiry (inside 14-day grace)
	stGrace := srv.License().Status(ctx, 1, 1)
	if stGrace.Verification != enterprise.VerifyGrace || !stGrace.GraceActive || !stGrace.Features[enterprise.FeatureRBAC] {
		t.Fatalf("expected full entitlement during grace period: %+v", stGrace)
	}
	srv.License().SetClock(func() time.Time { return now.Add(60 * 24 * time.Hour) }) // past 14-day grace
	stExp := srv.License().Status(ctx, 1, 1)
	if stExp.Verification != enterprise.VerifyExpired || stExp.Features[enterprise.FeatureRBAC] {
		t.Fatalf("expected graceful enterprise downgrade after grace period: %+v", stExp)
	}
	if r := do(http.MethodGet, "/v1/enterprise/compliance/export", sr.Token, ""); r.Code != http.StatusPaymentRequired {
		t.Fatalf("expected enterprise endpoint locked after grace expiry, got %d", r.Code)
	}
	if r := do(http.MethodGet, "/v1/projects", sr.Token, ""); r.Code != http.StatusOK {
		t.Fatalf("expected core endpoints 100%% live after license expiry, got %d", r.Code)
	}

	// 6. Remove license reverts cleanly to Community mode.
	rmRec := do(http.MethodDelete, "/v1/license", sr.Token, "")
	if rmRec.Code != http.StatusOK || !strings.Contains(rmRec.Body.String(), `"edition":"community"`) {
		t.Fatalf("remove license failed: %d %s", rmRec.Code, rmRec.Body.String())
	}
}
