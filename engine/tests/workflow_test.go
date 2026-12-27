package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"engine/api"
	"engine/build"
	"engine/caddy"
	"engine/config"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
)

func TestAll8DatabaseConnectionStringsAndMounts(t *testing.T) {
	cases := []struct {
		engine       string
		internalPort int
		wantInternal string
		wantExtDom   string
		wantExtIP    string
	}{
		{"postgres", 5432, "postgresql://u:p@db-1:5432/mydb", "postgresql://u:p@db.example.com:20001/mydb", "postgresql://u:p@203.0.113.10:20001/mydb"},
		{"pgvector", 5432, "postgresql://u:p@db-1:5432/mydb", "postgresql://u:p@db.example.com:20001/mydb", "postgresql://u:p@203.0.113.10:20001/mydb"},
		{"mysql", 3306, "mysql://u:p@db-1:3306/mydb", "mysql://u:p@db.example.com:20001/mydb", "mysql://u:p@203.0.113.10:20001/mydb"},
		{"mariadb", 3306, "mysql://u:p@db-1:3306/mydb", "mysql://u:p@db.example.com:20001/mydb", "mysql://u:p@203.0.113.10:20001/mydb"},
		{"redis", 6379, "redis://:p@db-1:6379/0", "redis://:p@db.example.com:20001/0", "redis://:p@203.0.113.10:20001/0"},
		{"valkey", 6379, "redis://:p@db-1:6379/0", "redis://:p@db.example.com:20001/0", "redis://:p@203.0.113.10:20001/0"},
		{"mongo", 27017, "mongodb://u:p@db-1:27017/mydb?authSource=admin", "mongodb://u:p@db.example.com:20001/mydb?authSource=admin", "mongodb://u:p@203.0.113.10:20001/mydb?authSource=admin"},
		{"clickhouse", 8123, "clickhouse://u:p@db-1:9000/mydb", "clickhouse://u:p@db.example.com:20001/mydb", "clickhouse://u:p@203.0.113.10:20001/mydb"},
	}

	for _, tc := range cases {
		t.Run(tc.engine, func(t *testing.T) {
			cs := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 20001, "db.example.com", "203.0.113.10")
			if cs.InternalURL != tc.wantInternal {
				t.Fatalf("internal: want %q, got %q", tc.wantInternal, cs.InternalURL)
			}
			if cs.ExternalDomainURL != tc.wantExtDom {
				t.Fatalf("external domain: want %q, got %q", tc.wantExtDom, cs.ExternalDomainURL)
			}
			if cs.ExternalURL != tc.wantExtDom {
				t.Fatalf("external uri (with domain): want %q, got %q", tc.wantExtDom, cs.ExternalURL)
			}
			if cs.ExternalIPURL != "" {
				t.Fatalf("external_ip_uri must never expose raw IP URI, got %q", cs.ExternalIPURL)
			}
			// Without custom domain, never emit a raw IP external URI.
			csNoDom := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 20001, "", "203.0.113.10")
			if csNoDom.ExternalHost != "" || csNoDom.ExternalURL != "" {
				t.Fatalf("without domain, expected empty external host/uri (no raw IP), got host=%q uri=%q", csNoDom.ExternalHost, csNoDom.ExternalURL)
			}
			// Raw IP passed as customDomain is also rejected.
			csRawIP := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 20001, "203.0.113.10", "203.0.113.10")
			if csRawIP.ExternalHost != "" || csRawIP.ExternalURL != "" {
				t.Fatalf("raw IP must not be accepted as external domain: host=%q uri=%q", csRawIP.ExternalHost, csRawIP.ExternalURL)
			}
			// External TLS ONLY affects external URI, NEVER internal private Docker network URI.
			csTLS := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", true, true, 20001, "db.example.com", "203.0.113.10")
			if csTLS.InternalURL != tc.wantInternal {
				t.Fatalf("internal URI must never force TLS: want %q, got %q", tc.wantInternal, csTLS.InternalURL)
			}
			switch tc.engine {
			case "postgres", "pgvector":
				if !strings.HasSuffix(csTLS.ExternalURL, "?sslmode=require") {
					t.Fatalf("expected ?sslmode=require on external TLS URI, got %q", csTLS.ExternalURL)
				}
			case "redis", "valkey":
				if !strings.HasPrefix(csTLS.ExternalURL, "rediss://") {
					t.Fatalf("expected rediss:// on external TLS URI, got %q", csTLS.ExternalURL)
				}
			case "mongo":
				if !strings.Contains(csTLS.ExternalURL, "authSource=admin&tls=true") {
					t.Fatalf("expected tls=true on external mongo TLS URI, got %q", csTLS.ExternalURL)
				}
			case "clickhouse":
				if cs.InternalHTTPURL != "http://u:p@db-1:8123/mydb" {
					t.Fatalf("unexpected clickhouse internal HTTP URL: %q", cs.InternalHTTPURL)
				}
				if cs.ExternalHTTPURL != "http://u:p@db.example.com:20001/mydb" {
					t.Fatalf("unexpected clickhouse external HTTP URL: %q", cs.ExternalHTTPURL)
				}
				if csTLS.ExternalHTTPURL != "https://u:p@db.example.com:20001/mydb" {
					t.Fatalf("unexpected clickhouse external HTTPS URL: %q", csTLS.ExternalHTTPURL)
				}
			}
			if vp := docker.DBVolumePath(tc.engine, ""); vp == "" {
				t.Fatalf("empty volume path for %s", tc.engine)
			}
			if !slices.Contains(docker.DBMinimalCaps, "CHOWN") || !slices.Contains(docker.DBMinimalCaps, "SETUID") {
				t.Fatalf("missing required POSIX caps in DBMinimalCaps: %v", docker.DBMinimalCaps)
			}
		})
	}

	// Special character URL-encoding check across password & username.
	enc := docker.BuildDBConnections("postgres", "app user", "p@ss:w/rd?#%", "pg-abc", 5432, "my db", false, false, 0, "", "")
	wantEnc := "postgresql://app%20user:p%40ss%3Aw%2Frd%3F%23%25@pg-abc:5432/my%20db"
	if enc.InternalURL != wantEnc {
		t.Fatalf("url encoding mismatch:\nwant: %q\ngot:  %q", wantEnc, enc.InternalURL)
	}

	// Passwordless Redis URI omits empty colon-at.
	redisNoAuth := docker.DBConnURLTLS("redis", "", "", "rd-1", 6379, "", false)
	if redisNoAuth != "redis://rd-1:6379/0" {
		t.Fatalf("passwordless redis mismatch: got %q", redisNoAuth)
	}

	// Container env fallback extraction + query command generation for all 8 engines.
	envCases := []struct {
		engine     string
		env        []string
		wantUser   string
		wantPass   string
		wantDB     string
		query      string
		wantBin    string
		wantFormat string
	}{
		{"postgres", []string{"POSTGRES_USER=pguser", "POSTGRES_PASSWORD=pgpass", "POSTGRES_DB=pgdb"}, "pguser", "pgpass", "pgdb", "SELECT 1;", "psql", "tsv"},
		{"pgvector", []string{"POSTGRES_USER=vec", "POSTGRES_PASSWORD=vp", "POSTGRES_DB=vdb"}, "vec", "vp", "vdb", "SELECT 1;", "psql", "tsv"},
		{"mysql", []string{"MYSQL_ROOT_PASSWORD=mpass", "MYSQL_DATABASE=mdb"}, "root", "mpass", "mdb", "SHOW TABLES;", "mysql", "tsv"},
		{"mariadb", []string{"MARIADB_USER=ma", "MARIADB_PASSWORD=map", "MARIADB_DATABASE=madb"}, "ma", "map", "madb", "SHOW TABLES;", "mariadb", "tsv"},
		{"clickhouse", []string{"CLICKHOUSE_USER=ch", "CLICKHOUSE_PASSWORD=chp", "CLICKHOUSE_DB=chdb"}, "ch", "chp", "chdb", "SHOW TABLES;", "sh", "tsv"},
		{"redis", []string{"REDIS_PASSWORD=rpass"}, "", "rpass", "", "PING", "redis-cli", "raw"},
		{"valkey", []string{"REDISCLI_AUTH=vpass"}, "", "vpass", "", "PING", "valkey-cli", "raw"},
		{"mongo", []string{"MONGO_INITDB_ROOT_USERNAME=muser", "MONGO_INITDB_ROOT_PASSWORD=mp", "MONGO_INITDB_DATABASE=mg"}, "muser", "mp", "mg", "db.version()", "sh", "raw"},
	}
	for _, ec := range envCases {
		u, p, d := docker.ExtractDBCredsFromEnv(ec.engine, ec.env)
		if u != ec.wantUser || p != ec.wantPass || d != ec.wantDB {
			t.Fatalf("env fallback %s: want (%q,%q,%q), got (%q,%q,%q)", ec.engine, ec.wantUser, ec.wantPass, ec.wantDB, u, p, d)
		}
		cmd, _, fmtName, err := docker.DBQueryCmd(ec.engine, u, d, p, ec.query)
		if err != nil || len(cmd) == 0 || cmd[0] != ec.wantBin || fmtName != ec.wantFormat {
			t.Fatalf("query cmd %s: want bin=%q fmt=%q, got cmd=%v fmt=%q err=%v", ec.engine, ec.wantBin, ec.wantFormat, cmd, fmtName, err)
		}
	}

	// Tabular TSV parsing works across all SQL engines (PostgreSQL, pgvector, MySQL, MariaDB, ClickHouse).
	for _, sqlEng := range []string{"postgres", "pgvector", "mysql", "mariadb", "clickhouse"} {
		raw := "id\tname\n1\talpha\n2\tbeta\n"
		if sqlEng == "postgres" || sqlEng == "pgvector" {
			raw += "(2 rows)\n"
		}
		cols, rows, trunc := api.ParseTSVQueryResult(sqlEng, raw, 50)
		if trunc || len(cols) != 2 || cols[0] != "id" || cols[1] != "name" || len(rows) != 2 || rows[1][1] != "beta" {
			t.Fatalf("TSV parse failed for %s: cols=%v rows=%v trunc=%v", sqlEng, cols, rows, trunc)
		}
	}
}

func TestGetServiceReturnsStructuredDBConnection(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	rawKey, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: "root", Hash: crypto.HashToken(rawKey), Name: "root", Scope: "owner"})
	_ = db.CreateOrg(ctx, &core.Org{ID: "org1", Name: "Acme", Slug: "acme"})

	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir}, DB: db, Cipher: cipher})
	h := srv.Handler()

	createReq := httptest.NewRequest(http.MethodPost, "/v1/services", bytes.NewBufferString(`{"org_id":"org1","kind":"database","engine":"postgres","name":"app-pg","spec_json":"{\"version\":\"19\",\"db_name\":\"appdb\",\"username\":\"pgadmin\",\"password_plain\":\"s@cr:et\",\"encrypted\":false}"}`))
	createReq.Header.Set("Authorization", "Bearer "+rawKey)
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	h.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create db failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created api.ServiceDTO
	_ = json.Unmarshal(createRec.Body.Bytes(), &created)

	getReq := httptest.NewRequest(http.MethodGet, "/v1/services/"+created.ID, nil)
	getReq.Header.Set("Authorization", "Bearer "+rawKey)
	getRec := httptest.NewRecorder()
	h.ServeHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("get db failed: %d %s", getRec.Code, getRec.Body.String())
	}
	var dto api.ServiceDTO
	if err := json.Unmarshal(getRec.Body.Bytes(), &dto); err != nil {
		t.Fatal(err)
	}
	if dto.Connection == nil {
		t.Fatalf("expected structured connection object on GET /v1/services/{id}, got nil: %s", getRec.Body.String())
	}
	if dto.Connection.Username != "pgadmin" || dto.Connection.Database != "appdb" || dto.Connection.Password != "s@cr:et" {
		t.Fatalf("unexpected connection creds: %+v", dto.Connection)
	}
	wantURI := "postgresql://pgadmin:s%40cr%3Aet@" + dto.Code + ":5432/appdb"
	if dto.Connection.InternalURI != wantURI {
		t.Fatalf("want internal_uri %q, got %q", wantURI, dto.Connection.InternalURI)
	}
	if dto.Connection.ExternalEnabled {
		t.Fatalf("external_enabled must default false: %+v", dto.Connection)
	}
}

func TestNamedVolumesNoSSlipAndCaddyACME(t *testing.T) {
	// 1. Named Docker volume allowed & strict rejection of arbitrary non-managed names.
	vol := docker.DBNamedVolume("abc1234567890def")
	if vol != "lightr_vol_abc1234567890def" {
		t.Fatalf("unexpected named volume: %q", vol)
	}
	if err := docker.ValidateBindsWithRoots([]string{vol + ":/var/lib/postgresql"}, []string{"/var/lib/lightr/volumes"}); err != nil {
		t.Fatalf("managed named volume rejected: %v", err)
	}
	if err := docker.ValidateBindsWithRoots([]string{"random_vol:/var/lib/postgresql"}, []string{"/var/lib/lightr/volumes"}); err == nil {
		t.Fatal("unmanaged named volume must be rejected")
	}
	if !slices.Contains(docker.DBMinimalCaps, "DAC_READ_SEARCH") {
		t.Fatalf("DBMinimalCaps missing DAC_READ_SEARCH: %v", docker.DBMinimalCaps)
	}

	// 2. Redis init env exposes REDIS_PASSWORD for env fallback.
	rEnv := docker.DBInitEnv("redis", "", "", "rsec")
	if !slices.Contains(rEnv, "REDIS_PASSWORD=rsec") || !slices.Contains(rEnv, "REDISCLI_AUTH=rsec") {
		t.Fatalf("redis init env missing password vars: %v", rEnv)
	}

	// 3. No sslip.io fallback anywhere.
	if got := caddy.MagicDomain("my-app", "", "203.0.113.10"); got != "" || strings.Contains(got, "sslip.io") {
		t.Fatalf("MagicDomain must return empty without wildcard domain, got %q", got)
	}
	if got := caddy.MagicDomain("My App", "*.pre.example.com", ""); got != "my-app.pre.example.com" {
		t.Fatalf("unexpected wildcard magic domain: %q", got)
	}

	// 4. Caddy Compile enables auto_https even without email and preserves /.well-known/acme-challenge/*.
	cfg, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		Domains:     []core.Domain{{ID: "d1", Hostname: "app.example.com", TLSMode: "auto", Kind: "prod"}},
		Upstreams:   map[string]string{"d1": "172.18.0.5:3000"},
	})
	if err != nil {
		t.Fatalf("caddy compile failed: %v", err)
	}
	raw, _ := json.Marshal(cfg)
	js := string(raw)
	if !strings.Contains(js, `"disable":false`) || !strings.Contains(js, `"disable_redirects":false`) {
		t.Fatalf("automatic_https flags missing: %s", js)
	}
	if !strings.Contains(js, `"/.well-known/acme-challenge/*"`) {
		t.Fatalf("ACME HTTP-01 challenge path not excluded from app route matching: %s", js)
	}
	if !strings.Contains(js, `"module":"acme"`) {
		t.Fatalf("ACME policy missing when email omitted: %s", js)
	}
}

func TestRunnerDetachedFromRequestContext(t *testing.T) {
	dir := t.TempDir()
	db, err := core.Open(context.Background(), filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	runner, err := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}

	reqCtx, reqCancel := context.WithCancel(context.Background())
	done := make(chan bool, 1)
	job, err := runner.Run(reqCtx, jobs.Spec{Kind: "deploy"}, func(jobCtx context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
		time.Sleep(80 * time.Millisecond)
		done <- (jobCtx.Err() == nil)
		return 0, nil
	})
	if err != nil {
		t.Fatalf("run job: %v", err)
	}

	// Simulate HTTP client disconnect / tab close immediately.
	reqCancel()

	if alive := <-done; !alive {
		t.Fatal("background job context was cancelled when HTTP request context closed")
	}

	time.Sleep(60 * time.Millisecond)
	reloaded, err := db.GetJob(context.Background(), job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	if reloaded.Status != core.JobSucceeded {
		t.Fatalf("want job succeeded, got %q", reloaded.Status)
	}
}

func TestBuilderAutoDetectionModes(t *testing.T) {
	cases := []struct {
		name   string
		file   string
		expect string
	}{
		{"dockerfile", "Dockerfile", "dockerfile"},
		{"nixpacks", "nixpacks.toml", "nixpacks"},
		{"railpack", "package.json", "railpack"},
		{"static", "index.html", "static"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, tc.file), []byte("ok\n"), 0o600); err != nil {
				t.Fatalf("write marker: %v", err)
			}
			det, err := build.Detect(dir, "", nil)
			if err != nil {
				t.Fatalf("detect error: %v", err)
			}
			if det.Engine != tc.expect {
				t.Fatalf("want %q, got %q (%s)", tc.expect, det.Engine, strings.Join(det.Reasons, ","))
			}
		})
	}
}

func TestUnconstrainedDockerHostConfig(t *testing.T) {
	appHC := docker.BuildHostConfig(docker.Spec{
		Name:          "lightr_svc_app",
		Image:         "node:22",
		InternalPort:  3000,
		RestartPolicy: "unless-stopped",
	}, nil)
	if appHC.Memory != 0 || appHC.MemorySwap != 0 || appHC.NanoCPUs != 0 || appHC.CPUShares != 0 || appHC.PidsLimit != nil {
		t.Fatalf("expected unconstrained app HostConfig, got memory=%d swap=%d nanocpus=%d shares=%d pids=%v",
			appHC.Memory, appHC.MemorySwap, appHC.NanoCPUs, appHC.CPUShares, appHC.PidsLimit)
	}

	dbHC := docker.BuildHostConfig(docker.Spec{
		Name:          "lightr_svc_db",
		Image:         "postgres:19",
		InternalPort:  5432,
		CapAdd:        docker.DBMinimalCaps,
		RestartPolicy: "unless-stopped",
	}, nil)
	if dbHC.Memory != 0 || dbHC.MemorySwap != 0 || dbHC.NanoCPUs != 0 || dbHC.CPUShares != 0 || dbHC.PidsLimit != nil {
		t.Fatalf("expected unconstrained db HostConfig, got memory=%d swap=%d nanocpus=%d shares=%d pids=%v",
			dbHC.Memory, dbHC.MemorySwap, dbHC.NanoCPUs, dbHC.CPUShares, dbHC.PidsLimit)
	}
	if dbHC.ReadonlyRootfs {
		t.Fatal("expected ReadonlyRootfs=false on db container HostConfig")
	}
}

func TestSequentialFIFODeployQueueAndCancel(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	runner, err := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}
	q := jobs.NewQueue(runner)

	orgID, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: orgID, Name: "fifo", Slug: "fifo-" + orgID[:6]})
	svcA, _ := crypto.NewID()
	svcB, _ := crypto.NewID()
	svcC, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcA, OrgID: orgID, Kind: "app", Engine: "auto", Name: "proj-a", SpecJSON: "{}"})
	_ = db.CreateService(ctx, &core.Service{ID: svcB, OrgID: orgID, Kind: "app", Engine: "auto", Name: "proj-b", SpecJSON: "{}"})
	_ = db.CreateService(ctx, &core.Service{ID: svcC, OrgID: orgID, Kind: "app", Engine: "auto", Name: "proj-c", SpecJSON: "{}"})

	gate := make(chan struct{})
	startedA := make(chan struct{})
	var mu sync.Mutex
	var order []string
	var activeCount, maxConcurrent int

	makeFn := func(label string, waitGate bool) jobs.JobFunc {
		return func(_ context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
			mu.Lock()
			activeCount++
			if activeCount > maxConcurrent {
				maxConcurrent = activeCount
			}
			order = append(order, label)
			mu.Unlock()
			if waitGate {
				close(startedA)
				<-gate
			}
			time.Sleep(20 * time.Millisecond)
			mu.Lock()
			activeCount--
			mu.Unlock()
			return 0, nil
		}
	}

	jA, err := q.Enqueue(ctx, jobs.Spec{ServiceID: svcA, Kind: "deploy"}, makeFn("A", true))
	if err != nil {
		t.Fatalf("enqueue A: %v", err)
	}
	<-startedA

	jB, err := q.Enqueue(ctx, jobs.Spec{ServiceID: svcB, Kind: "deploy"}, makeFn("B", false))
	if err != nil {
		t.Fatalf("enqueue B: %v", err)
	}
	jC, err := q.Enqueue(ctx, jobs.Spec{ServiceID: svcC, Kind: "deploy"}, makeFn("C", false))
	if err != nil {
		t.Fatalf("enqueue C: %v", err)
	}

	if jB.QueuePosition != 1 || jC.QueuePosition != 2 {
		t.Fatalf("expected initial queue positions B=1 C=2, got B=%d C=%d", jB.QueuePosition, jC.QueuePosition)
	}
	if pB, pC := q.Position(jB.ID), q.Position(jC.ID); pB != 1 || pC != 2 {
		t.Fatalf("expected live positions B=1 C=2, got B=%d C=%d", pB, pC)
	}

	// Cancel B while queued; C must shift to #1 and A must continue unaffected.
	if !q.CancelQueued(jB.ID) {
		t.Fatal("expected CancelQueued(B) to return true")
	}
	if posC := q.Position(jC.ID); posC != 1 {
		t.Fatalf("expected C to shift to queue position 1 after canceling B, got %d", posC)
	}
	if gotB, _ := db.GetJob(ctx, jB.ID); gotB.Status != core.JobCancelled {
		t.Fatalf("expected canceled queued job B status=cancelled, got %s", gotB.Status)
	}

	// Release A so C executes next.
	close(gate)
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		gA, _ := db.GetJob(ctx, jA.ID)
		gC, _ := db.GetJob(ctx, jC.ID)
		if gA.Status == core.JobSucceeded && gC.Status == core.JobSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}

	if maxConcurrent != 1 {
		t.Fatalf("expected strict concurrency=1, observed maxConcurrent=%d", maxConcurrent)
	}
	mu.Lock()
	gotOrder := strings.Join(order, ",")
	mu.Unlock()
	if gotOrder != "A,C" {
		t.Fatalf("expected FIFO order A,C after canceling B, got %s", gotOrder)
	}
}

func TestQueueRestartRecoveryFIFO(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	logsDir := filepath.Join(dir, "logs")
	runner, err := jobs.NewRunner(db, logsDir)
	if err != nil {
		t.Fatalf("new runner: %v", err)
	}

	orgID, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: orgID, Name: "rec", Slug: "rec-" + orgID[:6]})
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, OrgID: orgID, Kind: "app", Engine: "auto", Name: "rec-app", SpecJSON: "{}"})

	base := time.Now().UTC().Add(-2 * time.Minute)
	interrupted := &core.Job{ID: "job_running_1", ServiceID: svcID, Kind: "deploy", Status: core.JobRunning, LogPath: filepath.Join(logsDir, "job_running_1.log"), CreatedAt: base.Format(time.RFC3339Nano)}
	q1 := &core.Job{ID: "job_queued_1", ServiceID: svcID, Kind: "deploy", Status: core.JobQueued, LogPath: filepath.Join(logsDir, "job_queued_1.log"), CreatedAt: base.Add(1 * time.Second).Format(time.RFC3339Nano)}
	q2 := &core.Job{ID: "job_queued_2", ServiceID: svcID, Kind: "rollback", Status: core.JobQueued, LogPath: filepath.Join(logsDir, "job_queued_2.log"), CreatedAt: base.Add(2 * time.Second).Format(time.RFC3339Nano)}
	qBackup := &core.Job{ID: "job_backup_q", ServiceID: svcID, Kind: "backup", Status: core.JobQueued, LogPath: filepath.Join(logsDir, "job_backup_q.log"), CreatedAt: base.Add(3 * time.Second).Format(time.RFC3339Nano)}

	for _, j := range []*core.Job{interrupted, q1, q2, qBackup} {
		if err := db.CreateJob(ctx, j); err != nil {
			t.Fatalf("seed job %s: %v", j.ID, err)
		}
	}

	if _, err := runner.Recover(ctx); err != nil {
		t.Fatalf("runner recover: %v", err)
	}
	if got, _ := db.GetJob(ctx, interrupted.ID); got.Status != core.JobFailed {
		t.Fatalf("expected interrupted running job failed, got %s", got.Status)
	}
	if got, _ := db.GetJob(ctx, qBackup.ID); got.Status != core.JobFailed {
		t.Fatalf("expected non-deploy queued job failed on restart, got %s", got.Status)
	}

	var mu sync.Mutex
	var resumed []string
	q := jobs.NewQueue(runner)
	q.SetRebuilder(func(_ context.Context, j *core.Job) (jobs.JobFunc, error) {
		id := j.ID
		return func(_ context.Context, _ jobs.Emit, _ *core.Job) (int64, error) {
			mu.Lock()
			resumed = append(resumed, id)
			mu.Unlock()
			return 0, nil
		}, nil
	})
	count, err := q.Recover(ctx)
	if err != nil {
		t.Fatalf("queue recover: %v", err)
	}
	if count != 2 {
		t.Fatalf("expected 2 recovered queued deploy/rollback jobs, got %d", count)
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		g1, _ := db.GetJob(ctx, q1.ID)
		g2, _ := db.GetJob(ctx, q2.ID)
		if g1.Status == core.JobSucceeded && g2.Status == core.JobSucceeded {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	gotResumed := strings.Join(resumed, ",")
	mu.Unlock()
	if gotResumed != "job_queued_1,job_queued_2" {
		t.Fatalf("expected recovered FIFO order job_queued_1,job_queued_2, got %s", gotResumed)
	}
}
