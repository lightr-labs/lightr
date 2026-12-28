package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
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
	"engine/dns"
	"engine/docker"
	"engine/jobs"
)

func TestAll8DatabaseConnectionStringsAndMounts(t *testing.T) {
	cases := []struct {
		engine       string
		internalPort int
		wantInternal string
		wantExtDom   string
	}{
		{"postgres", 5432, "postgresql://u:p@db-1:5432/mydb", "postgresql://u:p@db.example.com:5432/mydb"},
		{"pgvector", 5432, "postgresql://u:p@db-1:5432/mydb", "postgresql://u:p@db.example.com:5432/mydb"},
		{"mysql", 3306, "mysql://u:p@db-1:3306/mydb", "mysql://u:p@db.example.com:3306/mydb"},
		{"mariadb", 3306, "mysql://u:p@db-1:3306/mydb", "mysql://u:p@db.example.com:3306/mydb"},
		{"redis", 6379, "redis://:p@db-1:6379/0", "rediss://:p@db.example.com:6379/0"},
		{"valkey", 6379, "redis://:p@db-1:6379/0", "rediss://:p@db.example.com:6379/0"},
		{"mongo", 27017, "mongodb://u:p@db-1:27017/mydb?authSource=admin", "mongodb://u:p@db.example.com:27017/mydb?authSource=admin&tls=true"},
		{"clickhouse", 8123, "clickhouse://u:p@db-1:9000/mydb", "clickhouse://u:p@db.example.com:9440/mydb?secure=true"},
	}

	for _, tc := range cases {
		t.Run(tc.engine, func(t *testing.T) {
			cs := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 0, "db.example.com", "203.0.113.10")
			if cs.InternalURL != tc.wantInternal {
				t.Fatalf("internal: want %q, got %q", tc.wantInternal, cs.InternalURL)
			}
			if cs.ExternalDomainURL != tc.wantExtDom || cs.ExternalURL != tc.wantExtDom {
				t.Fatalf("external domain: want %q, got dom=%q uri=%q", tc.wantExtDom, cs.ExternalDomainURL, cs.ExternalURL)
			}
			if cs.ExternalIPURL != "" || strings.Contains(cs.ExternalURL, "203.0.113.10") || strings.Contains(cs.ExternalURL, ":20000") {
				t.Fatalf("external URI must never expose raw IP or :20000, got uri=%q ip_uri=%q", cs.ExternalURL, cs.ExternalIPURL)
			}
			// Without custom domain, never emit a raw IP external URI.
			csNoDom := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 0, "", "203.0.113.10")
			if csNoDom.ExternalHost != "" || csNoDom.ExternalURL != "" {
				t.Fatalf("without domain, expected empty external host/uri, got host=%q uri=%q", csNoDom.ExternalHost, csNoDom.ExternalURL)
			}
			// Raw IP passed as customDomain is rejected.
			csRawIP := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 0, "203.0.113.10", "203.0.113.10")
			if csRawIP.ExternalDomain != "" || csRawIP.ExternalURL != "" {
				t.Fatalf("raw IP must not be accepted as external domain: domain=%q uri=%q", csRawIP.ExternalDomain, csRawIP.ExternalURL)
			}
			if tc.engine == "clickhouse" {
				if cs.InternalHTTPURL != "http://u:p@db-1:8123/mydb" {
					t.Fatalf("unexpected clickhouse internal HTTP URL: %q", cs.InternalHTTPURL)
				}
				if cs.ExternalHTTPURL != "https://u:p@db.example.com/mydb" {
					t.Fatalf("unexpected clickhouse external HTTPS URL: %q", cs.ExternalHTTPURL)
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

func TestDBCredentialsParityAndNoPostgresRoot(t *testing.T) {
	// 1. PostgreSQL and pgvector must NEVER default or fall back to role "root".
	for _, eng := range []string{"postgres", "pgvector"} {
		for _, badUser := range []string{"", "root", "ROOT", "  root  "} {
			u, db := docker.NormalizeDBCreds(eng, badUser, "")
			if u != "postgres" || db != "postgres" {
				t.Fatalf("%s NormalizeDBCreds(%q, \"\") = (%q, %q), want (postgres, postgres)", eng, badUser, u, db)
			}
			env := docker.DBInitEnv(eng, badUser, "", "sec123")
			if !slices.Contains(env, "POSTGRES_USER=postgres") || !slices.Contains(env, "POSTGRES_DB=postgres") || !slices.Contains(env, "POSTGRES_PASSWORD=sec123") {
				t.Fatalf("%s DBInitEnv(%q) unexpected: %v", eng, badUser, env)
			}
			if slices.Contains(env, "POSTGRES_USER=root") {
				t.Fatalf("%s DBInitEnv emitted forbidden POSTGRES_USER=root: %v", eng, env)
			}
			conCmd, _, err := docker.DBConsoleCmd(eng, badUser, "", "sec123")
			if err != nil {
				t.Fatalf("%s DBConsoleCmd err: %v", eng, err)
			}
			if strings.Join(conCmd, " ") != "psql -U postgres -d postgres" {
				t.Fatalf("%s DBConsoleCmd(%q) = %v, want psql -U postgres -d postgres", eng, badUser, conCmd)
			}
			qCmd, _, _, err := docker.DBQueryCmd(eng, badUser, "", "sec123", "SELECT 1;")
			if err != nil {
				t.Fatalf("%s DBQueryCmd err: %v", eng, err)
			}
			if !slices.Contains(qCmd, "-U") || slices.Contains(qCmd, "root") {
				t.Fatalf("%s DBQueryCmd(%q) must not pass root: %v", eng, badUser, qCmd)
			}
		}
		eu, ep, ed := docker.ExtractDBCredsFromEnv(eng, []string{"POSTGRES_PASSWORD=pw1"})
		if eu != "postgres" || ep != "pw1" || ed != "postgres" {
			t.Fatalf("%s ExtractDBCredsFromEnv fallback = (%q, %q, %q), want (postgres, pw1, postgres)", eng, eu, ep, ed)
		}
	}

	// 2. Stored credentials, container init env, extracted env, and generated URIs match across all 8 engines.
	cases := []struct {
		engine   string
		user     string
		db       string
		pw       string
		wantUser string
		wantDB   string
		wantEnv  []string
		wantNo   string
		port     int
		uriSub   string
	}{
		{"postgres", "appuser", "appdb", "p@ss1", "appuser", "appdb", []string{"POSTGRES_USER=appuser", "POSTGRES_DB=appdb", "POSTGRES_PASSWORD=p@ss1"}, "", 5432, "postgresql://appuser:p%40ss1@db1:5432/appdb"},
		{"pgvector", "vecuser", "vecdb", "p@ss2", "vecuser", "vecdb", []string{"POSTGRES_USER=vecuser", "POSTGRES_DB=vecdb", "POSTGRES_PASSWORD=p@ss2"}, "", 5432, "postgresql://vecuser:p%40ss2@db1:5432/vecdb"},
		{"mysql", "root", "mydb", "m@ss1", "root", "mydb", []string{"MYSQL_ROOT_PASSWORD=m@ss1", "MYSQL_DATABASE=mydb"}, "MYSQL_USER=root", 3306, "mysql://root:m%40ss1@db1:3306/mydb"},
		{"mysql", "appmysql", "mydb", "m@ss2", "appmysql", "mydb", []string{"MYSQL_USER=appmysql", "MYSQL_PASSWORD=m@ss2", "MYSQL_ROOT_PASSWORD=m@ss2", "MYSQL_DATABASE=mydb"}, "", 3306, "mysql://appmysql:m%40ss2@db1:3306/mydb"},
		{"mariadb", "root", "madb", "ma@1", "root", "madb", []string{"MARIADB_ROOT_PASSWORD=ma@1", "MARIADB_DATABASE=madb"}, "MARIADB_USER=root", 3306, "mysql://root:ma%401@db1:3306/madb"},
		{"redis", "", "", "r@1", "", "", []string{"REDIS_PASSWORD=r@1", "REDISCLI_AUTH=r@1"}, "", 6379, "redis://:r%401@db1:6379/0"},
		{"valkey", "", "", "v@1", "", "", []string{"REDIS_PASSWORD=v@1", "REDISCLI_AUTH=v@1"}, "", 6379, "redis://:v%401@db1:6379/0"},
		{"mongo", "admin", "mgdb", "mg@1", "admin", "mgdb", []string{"MONGO_INITDB_ROOT_USERNAME=admin", "MONGO_INITDB_ROOT_PASSWORD=mg@1", "MONGO_INITDB_DATABASE=mgdb"}, "", 27017, "mongodb://admin:mg%401@db1:27017/mgdb?authSource=admin"},
		{"clickhouse", "default", "default", "ch@1", "default", "default", []string{"CLICKHOUSE_USER=default", "CLICKHOUSE_PASSWORD=ch@1", "CLICKHOUSE_DB=default"}, "", 9000, "clickhouse://default:ch%401@db1:9000/default"},
	}
	for _, tc := range cases {
		u, db := docker.NormalizeDBCreds(tc.engine, tc.user, tc.db)
		if u != tc.wantUser || db != tc.wantDB {
			t.Fatalf("%s normalize = (%q,%q), want (%q,%q)", tc.engine, u, db, tc.wantUser, tc.wantDB)
		}
		env := docker.DBInitEnv(tc.engine, u, db, tc.pw)
		for _, want := range tc.wantEnv {
			if !slices.Contains(env, want) {
				t.Fatalf("%s DBInitEnv missing %q: %v", tc.engine, want, env)
			}
		}
		if tc.wantNo != "" && slices.Contains(env, tc.wantNo) {
			t.Fatalf("%s DBInitEnv must not emit %q: %v", tc.engine, tc.wantNo, env)
		}
		eu, ep, ed := docker.ExtractDBCredsFromEnv(tc.engine, env)
		if eu != tc.wantUser || ep != tc.pw || ed != tc.wantDB {
			t.Fatalf("%s ExtractDBCredsFromEnv = (%q,%q,%q), want (%q,%q,%q)", tc.engine, eu, ep, ed, tc.wantUser, tc.pw, tc.wantDB)
		}
		cs := docker.BuildDBConnections(tc.engine, eu, ep, "db1", tc.port, ed, false, false, 0, "", "")
		if cs.InternalURL != tc.uriSub {
			t.Fatalf("%s InternalURL = %q, want %q", tc.engine, cs.InternalURL, tc.uriSub)
		}
	}

	// 3. FormatDBAuthError enriches FATAL: role "root" does not exist without leaking secrets.
	msg := docker.FormatDBAuthError("postgres", "root", "appdb", `psql: error: connection to server on socket "/var/run/postgresql/.s.PGSQL.5432" failed: FATAL:  role "root" does not exist`)
	if !strings.Contains(msg, "Authentication mismatch") || !strings.Contains(msg, `user="root"`) || !strings.Contains(msg, `database="appdb"`) {
		t.Fatalf("unexpected FormatDBAuthError output: %q", msg)
	}

	// 4. POST /v1/services rejects username="root" for postgres and pgvector.
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	runner, _ := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	keyID, _ := crypto.NewID()
	apiTok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(apiTok), Scope: "admin"})
	orgID, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: orgID, Name: "dbtest", Slug: "dbtest-" + orgID[:6]})
	cfg := &config.Config{Hostname: "db.example.com", DataDir: dir}
	srv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: jobs.NewQueue(runner)})
	h := srv.Handler()

	for _, eng := range []string{"postgres", "pgvector"} {
		payload := map[string]any{
			"org_id":    orgID,
			"kind":      "database",
			"engine":    eng,
			"name":      eng + "-bad",
			"spec_json": `{"username":"root","db_name":"testdb"}`,
		}
		raw, _ := json.Marshal(payload)
		req := httptest.NewRequest(http.MethodPost, "/v1/services", bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer "+apiTok)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 rejecting username=root for %s, got %d body=%s", eng, rec.Code, rec.Body.String())
		}
	}
}

func TestProjectDeployStartAndPersistedBuildLogs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	runner, err := jobs.NewRunner(db, filepath.Join(dir, "logs"))
	if err != nil {
		t.Fatalf("runner: %v", err)
	}
	q := jobs.NewQueue(runner)
	keyID, _ := crypto.NewID()
	apiTok, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: keyID, Name: "root", Hash: crypto.HashToken(apiTok), Scope: "admin"})
	orgID, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: orgID, Name: "proj", Slug: "proj-" + orgID[:6]})

	cfg := &config.Config{Hostname: "app.example.com", DataDir: dir}
	srv := api.NewServer(api.Deps{Version: "1.0.0", Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: q})
	h := srv.Handler()

	// 1. Unconfigured project: Start returns explicit 400 error instead of silent failure.
	emptySvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: emptySvcID, OrgID: orgID, Kind: "app", Engine: "auto", Name: "empty-app", SpecJSON: "{}"})
	reqStart := httptest.NewRequest(http.MethodPost, "/v1/projects/"+emptySvcID+"/start", nil)
	reqStart.Header.Set("Authorization", "Bearer "+apiTok)
	recStart := httptest.NewRecorder()
	h.ServeHTTP(recStart, reqStart)
	if recStart.Code != http.StatusBadRequest || !strings.Contains(recStart.Body.String(), "no repository URL or container image configured") {
		t.Fatalf("expected explicit 400 on unconfigured project start, got %d body=%s", recStart.Code, recStart.Body.String())
	}

	// 2. Deploy via /v1/projects/{id}/deploy executes on worker, persists stage + error logs, transitions state to failed.
	reqDep := httptest.NewRequest(http.MethodPost, "/v1/projects/"+emptySvcID+"/deploy", bytes.NewReader([]byte(`{}`)))
	reqDep.Header.Set("Authorization", "Bearer "+apiTok)
	reqDep.Header.Set("Content-Type", "application/json")
	recDep := httptest.NewRecorder()
	h.ServeHTTP(recDep, reqDep)
	if recDep.Code != http.StatusAccepted {
		t.Fatalf("expected 202 from /v1/projects/{id}/deploy, got %d body=%s", recDep.Code, recDep.Body.String())
	}
	var jobDTO api.JobDTO
	if err := json.Unmarshal(recDep.Body.Bytes(), &jobDTO); err != nil {
		t.Fatalf("decode job dto: %v", err)
	}
	deadline := time.Now().Add(3 * time.Second)
	var finalJob *core.Job
	for time.Now().Before(deadline) {
		finalJob, _ = db.GetJob(ctx, jobDTO.ID)
		if finalJob != nil && finalJob.Status == core.JobFailed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if finalJob == nil || finalJob.Status != core.JobFailed {
		t.Fatalf("expected deploy job failed cleanly, got %+v", finalJob)
	}
	updatedSvc, _ := db.GetService(ctx, emptySvcID)
	if updatedSvc.State != "failed" {
		t.Fatalf("expected project state failed after failed deploy, got %q", updatedSvc.State)
	}
	reqStream := httptest.NewRequest(http.MethodGet, "/v1/jobs/"+jobDTO.ID+"/stream", nil)
	reqStream.Header.Set("Authorization", "Bearer "+apiTok)
	recStream := httptest.NewRecorder()
	h.ServeHTTP(recStream, reqStream)
	streamBody := recStream.Body.String()
	if !strings.Contains(streamBody, "stage") || !strings.Contains(streamBody, "no repository URL or container image configured") {
		t.Fatalf("expected persisted stage + error lines in job stream, got: %s", streamBody)
	}

	// 3. Project with image (no container yet): Start auto-enqueues build/deploy job and returns 202 with queued_job_id.
	imgSvcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: imgSvcID, OrgID: orgID, Kind: "app", Engine: "image", Image: "nginx:alpine", Name: "img-app", SpecJSON: "{}"})
	reqImgStart := httptest.NewRequest(http.MethodPost, "/v1/services/"+imgSvcID+"/start", nil)
	reqImgStart.Header.Set("Authorization", "Bearer "+apiTok)
	recImgStart := httptest.NewRecorder()
	h.ServeHTTP(recImgStart, reqImgStart)
	if recImgStart.Code != http.StatusAccepted {
		t.Fatalf("expected 202 auto-deploy on image project start, got %d body=%s", recImgStart.Code, recImgStart.Body.String())
	}
	var startedDTO api.ServiceDTO
	if err := json.Unmarshal(recImgStart.Body.Bytes(), &startedDTO); err != nil {
		t.Fatalf("decode service dto: %v", err)
	}
	if startedDTO.QueuedJobID == "" {
		t.Fatalf("expected queued_job_id returned from start auto-deploy, got %+v", startedDTO)
	}

	// 4. Queued job stream emits explicit [stage:queue] frame instead of blank screen.
	queuedJob := &core.Job{
		ID:        "job_queued_stream",
		ServiceID: imgSvcID,
		Kind:      "deploy",
		Status:    core.JobQueued,
		LogPath:   filepath.Join(dir, "logs", "job_queued_stream.log"),
		CreatedAt: core.NowUTC(),
	}
	if err := db.CreateJob(ctx, queuedJob); err != nil {
		t.Fatalf("create queued job: %v", err)
	}
	reqQS := httptest.NewRequest(http.MethodGet, "/v1/jobs/"+queuedJob.ID+"/stream", nil)
	reqQS.Header.Set("Authorization", "Bearer "+apiTok)
	recQS := httptest.NewRecorder()
	h.ServeHTTP(recQS, reqQS)
	if !strings.Contains(recQS.Body.String(), `"stage":"queue"`) {
		t.Fatalf("expected explicit queue stage frame on queued job stream, got: %s", recQS.Body.String())
	}
}

func TestPostgresHealthcheckAndRoleEnsureNeverUseRoot(t *testing.T) {
	for _, eng := range []string{"postgres", "pgvector"} {
		def, ok := docker.LookupDB(eng)
		if !ok {
			t.Fatalf("missing engine %s", eng)
		}
		// Default registry healthcheck must never be bare pg_isready (which probes as OS user root).
		hcRaw := strings.Join(def.Healthcheck, " ")
		if !strings.Contains(hcRaw, "pg_isready -U") || !strings.Contains(hcRaw, "postgres") {
			t.Fatalf("%s default healthcheck must bind non-root user: %v", eng, def.Healthcheck)
		}
		// DBHealthcheck with blank or "root" must bind postgres, never root.
		for _, bad := range []string{"", "root", "ROOT"} {
			hc := strings.Join(docker.DBHealthcheck(eng, bad, ""), " ")
			if hc != "CMD-SHELL pg_isready -U postgres -d postgres" {
				t.Fatalf("%s DBHealthcheck(%q) = %q, want postgres", eng, bad, hc)
			}
		}
		// Provisioned custom role and db must be preserved cleanly.
		hcCustom := strings.Join(docker.DBHealthcheck(eng, "app_role", "app_db"), " ")
		if hcCustom != "CMD-SHELL pg_isready -U app_role -d app_db" {
			t.Fatalf("%s DBHealthcheck(app_role, app_db) = %q", eng, hcCustom)
		}
	}

	// EnsurePostgresRoleCmd must never pass root and must keep passwords strictly in env.
	cmd, env, err := docker.EnsurePostgresRoleCmd("root", "", "p'a$s@1")
	if err != nil {
		t.Fatalf("EnsurePostgresRoleCmd err: %v", err)
	}
	if !slices.Contains(env, "PG_ENSURE_USER=postgres") || !slices.Contains(env, "PG_ENSURE_DB=postgres") || !slices.Contains(env, "PG_ENSURE_PASS=p'a$s@1") {
		t.Fatalf("EnsurePostgresRoleCmd unexpected env: %v", env)
	}
	script := strings.Join(cmd, " ")
	if strings.Contains(script, "p'a$s@1") {
		t.Fatal("password must never be interpolated into EnsurePostgresRoleCmd script")
	}
	if !strings.Contains(script, `pg_isready -U "$BOOT_USER"`) || !strings.Contains(script, `\gexec`) {
		t.Fatalf("EnsurePostgresRoleCmd missing safe pg_isready or gexec: %s", script)
	}

	// EnsurePostgresRoleCmd preserves custom provisioned role/db.
	_, cEnv, err := docker.EnsurePostgresRoleCmd("svc_user", "svc_db", "pw")
	if err != nil {
		t.Fatalf("EnsurePostgresRoleCmd custom err: %v", err)
	}
	if !slices.Contains(cEnv, "PG_ENSURE_USER=svc_user") || !slices.Contains(cEnv, "PG_ENSURE_DB=svc_db") {
		t.Fatalf("EnsurePostgresRoleCmd did not preserve custom creds: %v", cEnv)
	}
}

func TestWritableBuildEnvFallback(t *testing.T) {
	dir := t.TempDir()
	// Create a regular file so MkdirAll fails (simulating read-only /root/.docker).
	blocker := filepath.Join(dir, "ro-file")
	if err := os.WriteFile(blocker, []byte("x"), 0o400); err != nil {
		t.Fatalf("write blocker: %v", err)
	}
	in := []string{"PATH=/usr/bin", "HOME=" + blocker, "DOCKER_CONFIG=" + filepath.Join(blocker, ".docker")}
	out := build.EnsureWritableBuildEnv(in)

	var dockerCfg, home string
	for _, kv := range out {
		if after, ok := strings.CutPrefix(kv, "DOCKER_CONFIG="); ok {
			dockerCfg = after
		}
		if after, ok := strings.CutPrefix(kv, "HOME="); ok {
			home = after
		}
	}
	if dockerCfg == "" || strings.HasPrefix(dockerCfg, blocker) {
		t.Fatalf("expected writable DOCKER_CONFIG fallback, got %q (env=%v)", dockerCfg, out)
	}
	if home == "" || home == blocker {
		t.Fatalf("expected writable HOME fallback, got %q (env=%v)", home, out)
	}
}

func TestPostgresSCRAMAuthAndCaddyAutoPortTLS(t *testing.T) {
	// 1. PostgreSQL / pgvector init env must enforce scram-sha-256 local & host auth.
	for _, eng := range []string{"postgres", "pgvector"} {
		env := docker.DBInitEnv(eng, "appuser", "appdb", "secret123")
		if !slices.Contains(env, "POSTGRES_HOST_AUTH_METHOD=scram-sha-256") {
			t.Fatalf("%s DBInitEnv missing POSTGRES_HOST_AUTH_METHOD=scram-sha-256: %v", eng, env)
		}
		if !slices.Contains(env, "POSTGRES_INITDB_ARGS=--auth-local=scram-sha-256 --auth-host=scram-sha-256") {
			t.Fatalf("%s DBInitEnv missing scram-sha-256 POSTGRES_INITDB_ARGS: %v", eng, env)
		}
	}

	// 2. Caddy ResolveServiceUpstreams resolves Port: auto (0) to actual container port or 8080 fallback.
	svcDiscovered := core.Service{ID: "s1", Kind: "app", AutoPort: true, ContainerIP: "172.18.0.9", Port: 3000}
	domAuto := core.Domain{ID: "d1", ServiceID: "s1", Hostname: "app.pre.example.com", Kind: "preview", Port: 0, TLSMode: "auto"}
	dials := caddy.ResolveServiceUpstreams(svcDiscovered, domAuto)
	if len(dials) != 1 || dials[0] != "172.18.0.9:3000" {
		t.Fatalf("expected resolved auto port 172.18.0.9:3000, got %v", dials)
	}
	svcZeroPort := core.Service{ID: "s2", Kind: "app", AutoPort: true, ContainerIP: "172.18.0.10", Port: 0}
	domZero := core.Domain{ID: "d2", ServiceID: "s2", Hostname: "zero.pre.example.com", Kind: "preview", Port: 0, TLSMode: "auto"}
	dialsZero := caddy.ResolveServiceUpstreams(svcZeroPort, domZero)
	if len(dialsZero) != 1 || dialsZero[0] != "172.18.0.10:8080" {
		t.Fatalf("expected fallback auto port 172.18.0.10:8080, got %v", dialsZero)
	}

	// 3. Caddy Compile routes auto-port domain, enables automatic_https, and omits empty ACME email.
	cfg, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		APIAddr:     "127.0.0.1:9090",
		Domains:     []core.Domain{domAuto},
		Upstreams:   map[string]string{"d1": dials[0]},
	})
	if err != nil {
		t.Fatalf("caddy compile failed: %v", err)
	}
	raw, _ := json.Marshal(cfg)
	js := string(raw)
	if !strings.Contains(js, "172.18.0.9:3000") {
		t.Fatalf("compiled caddy config missing resolved upstream: %s", js)
	}
	if !strings.Contains(js, `"disable":false`) || !strings.Contains(js, `"disable_redirects":false`) {
		t.Fatalf("compiled caddy config missing automatic_https: %s", js)
	}
	if strings.Contains(js, `"email":""`) {
		t.Fatalf("compiled caddy config must omit empty ACME email: %s", js)
	}
}

func TestCaddySyncFallbackOnUnwritableAccessLog(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	var mu sync.Mutex
	var bodies []string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/load" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var raw bytes.Buffer
		_, _ = raw.ReadFrom(r.Body)
		mu.Lock()
		attempt := len(bodies) + 1
		bodies = append(bodies, raw.String())
		mu.Unlock()
		if attempt == 1 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"loading config: loading new config: setting up custom log 'lightr_access': opening log writer using &logging.FileWriter{Filename:\"/var/lib/lightr/logs/caddy-access.log\"}: mkdir /var/lib/lightr/logs: permission denied"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer ts.Close()

	cfg := &config.Config{
		DataDir:       dir,
		CaddyAdminURL: ts.URL,
		Hostname:      "api.example.com",
		APIAddr:       "127.0.0.1:9090",
	}
	client := caddy.NewClient(cfg, db, nil)
	if err := client.Sync(ctx); err != nil {
		t.Fatalf("expected Sync to recover cleanly without lightr_access log, got: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(bodies) != 2 {
		t.Fatalf("expected 2 POST /load attempts (initial + fallback), got %d", len(bodies))
	}
	if !strings.Contains(bodies[0], "lightr_access") {
		t.Fatalf("expected first POST /load payload to include lightr_access: %s", bodies[0])
	}
	if strings.Contains(bodies[1], "lightr_access") || strings.Contains(bodies[1], `"logging"`) {
		t.Fatalf("expected retry POST /load payload to omit lightr_access and logging: %s", bodies[1])
	}
}

func TestCaddyDefaultStdoutAccessLog(t *testing.T) {
	dir := t.TempDir()
	cfg := &config.Config{
		DataDir:  dir,
		Hostname: "api.example.com",
		APIAddr:  "127.0.0.1:9090",
	}
	client := caddy.NewClient(cfg, nil, nil)
	if got := client.AccessLogPath(); got != "stdout" {
		t.Fatalf("expected default Caddy AccessLogPath to be stdout, got %q", got)
	}
	compiled, err := caddy.Compile(caddy.Options{
		AdminListen: "127.0.0.1:2019",
		APIHostname: "api.example.com",
		APIAddr:     "127.0.0.1:9090",
		AccessLog:   client.AccessLogPath(),
	})
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	raw, _ := json.Marshal(compiled)
	js := string(raw)
	if !strings.Contains(js, `"output":"stdout"`) {
		t.Fatalf("expected stdout access log writer in compiled Caddy config: %s", js)
	}
	if strings.Contains(js, "/var/lib/lightr/logs") {
		t.Fatalf("compiled Caddy config must never reference /var/lib/lightr/logs: %s", js)
	}
}

func TestPreviewOnDemandHTTP01AndInternalAskAllowlist(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	_, _ = db.SetSetting(ctx, "preview_wildcard_domain", "pre.example.com")
	_, _ = db.SetSetting(ctx, "preview_wildcard_verified", "true")
	_, _ = db.SetSetting(ctx, "preview_dns_provider_id", "")

	orgID, _ := crypto.NewID()
	_ = db.CreateOrg(ctx, &core.Org{ID: orgID, Name: "Acme", Slug: "acme"})
	svcID, _ := crypto.NewID()
	_ = db.CreateService(ctx, &core.Service{ID: svcID, OrgID: orgID, Kind: "preview", Engine: "auto", Name: "demo-pv", SpecJSON: "{}"})
	domID, _ := crypto.NewID()
	_ = db.CreateDomain(ctx, &core.Domain{ID: domID, ServiceID: svcID, Hostname: "demo-123456.pre.example.com", Kind: "preview", Port: 3000, HTTPS: true, DNSStatus: "verified"})

	// 1. Caddy Compile under Manual DNS configures On-Demand TLS with loopback /internal/caddy/ask
	// and never emits an impossible HTTP-01 wildcard (*.pre.example.com) subject.
	compiled, err := caddy.Compile(caddy.Options{
		AdminListen:     "127.0.0.1:2019",
		APIHostname:     "api.example.com",
		APIAddr:         "127.0.0.1:9090",
		AccessLog:       "stdout",
		PreviewWildcard: "pre.example.com",
		PreviewAskURL:   caddy.LoopbackAskURL("0.0.0.0:9090", "/internal/caddy/ask"),
	})
	if err != nil {
		t.Fatalf("compile failed: %v", err)
	}
	raw, _ := json.Marshal(compiled)
	js := string(raw)
	if !strings.Contains(js, "http://127.0.0.1:9090/internal/caddy/ask") {
		t.Fatalf("expected loopback /internal/caddy/ask in On-Demand TLS config: %s", js)
	}
	if strings.Contains(js, `"*.pre.example.com"`) {
		t.Fatalf("Manual DNS mode must never emit impossible wildcard HTTP-01 subject: %s", js)
	}

	// 2. dns.BuildChecks reports On-Demand HTTP-01 ready (never misleading tls: internal error).
	checks := dns.BuildChecks(dns.Result{
		Hostname:          "*.pre.example.com",
		Status:            "verified",
		Wildcard:          true,
		WildcardProbeHost: "probe-deadbeef.pre.example.com",
		CAAAllowed:        true,
		TLSMode:           "on_demand_http01",
		SSLStatus:         "active",
	})
	var tlsCheck *dns.CheckItem
	for i := range checks {
		if checks[i].ID == "tls" {
			tlsCheck = &checks[i]
			break
		}
	}
	if tlsCheck == nil || tlsCheck.Status != "pass" || !strings.Contains(tlsCheck.Detail, "On-Demand HTTP-01") {
		t.Fatalf("unexpected On-Demand HTTP-01 TLS check: %+v", tlsCheck)
	}

	// 3. /internal/caddy/ask allows loopback registered preview hosts and rejects unknown, wildcard, and non-loopback callers.
	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir, APIAddr: "127.0.0.1:9090"}, DB: db, Cipher: cipher})
	h := srv.Handler()

	allowReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=demo-123456.pre.example.com", nil)
	allowReq.RemoteAddr = "127.0.0.1:54321"
	allowRec := httptest.NewRecorder()
	h.ServeHTTP(allowRec, allowReq)
	if allowRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for registered preview host from loopback, got %d (%s)", allowRec.Code, allowRec.Body.String())
	}

	badHostReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=unknown.pre.example.com", nil)
	badHostReq.RemoteAddr = "127.0.0.1:54321"
	badHostRec := httptest.NewRecorder()
	h.ServeHTTP(badHostRec, badHostReq)
	if badHostRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for unregistered host, got %d", badHostRec.Code)
	}

	wcReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=*.pre.example.com", nil)
	wcReq.RemoteAddr = "127.0.0.1:54321"
	wcRec := httptest.NewRecorder()
	h.ServeHTTP(wcRec, wcReq)
	if wcRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wildcard host, got %d", wcRec.Code)
	}

	remoteReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain=demo-123456.pre.example.com", nil)
	remoteReq.RemoteAddr = "203.0.113.55:54321"
	remoteRec := httptest.NewRecorder()
	h.ServeHTTP(remoteRec, remoteReq)
	if remoteRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-loopback caller, got %d", remoteRec.Code)
	}
}

func TestServicePreviewProxyStripsFrameHeaders(t *testing.T) {
	cleaned := api.StripFrameBlockingCSP("default-src 'self'; frame-ancestors 'none'; script-src 'self'")
	if strings.Contains(strings.ToLower(cleaned), "frame-ancestors") {
		t.Fatalf("frame-ancestors was not stripped: %q", cleaned)
	}
	if !strings.Contains(cleaned, "default-src 'self'") || !strings.Contains(cleaned, "script-src 'self'") {
		t.Fatalf("other CSP directives should be preserved: %q", cleaned)
	}
	if empty := api.StripFrameBlockingCSP("frame-ancestors 'self'"); empty != "" {
		t.Fatalf("expected empty CSP when only frame-ancestors present, got %q", empty)
	}
}

func TestDBExternalTCPPortBindingsAndTCPVerify(t *testing.T) {
	// 1. Enabling external TCP binds strictly HostIP=0.0.0.0 and HostPort=<external_port> to <internal>/tcp.
	exposed, bindings, err := docker.BuildPortBindings(5432, 20001, true)
	if err != nil {
		t.Fatalf("BuildPortBindings enabled err: %v", err)
	}
	if len(exposed) != 1 || len(bindings) != 1 {
		t.Fatalf("expected 1 exposed port and 1 binding, got exposed=%d bindings=%d", len(exposed), len(bindings))
	}
	for port, list := range bindings {
		if port.String() != "5432/tcp" || len(list) != 1 {
			t.Fatalf("unexpected port key/list: %s %v", port, list)
		}
		if list[0].HostIP.String() != "0.0.0.0" || list[0].HostPort != "20001" {
			t.Fatalf("expected HostIP=0.0.0.0 HostPort=20001, got %+v", list[0])
		}
	}

	// HostConfig preserves the named Docker volume alongside PortBindings.
	volBind := docker.DBNamedVolume("svc1234567890") + ":/var/lib/postgresql"
	hc := docker.BuildHostConfig(docker.Spec{
		Name:         "lightr_svc_pg",
		Image:        "postgres:19",
		Binds:        []string{volBind},
		InternalPort: 5432,
		HostPort:     20001,
		BindPublic:   true,
	}, bindings)
	if !slices.Contains(hc.Binds, volBind) || len(hc.PortBindings) != 1 {
		t.Fatalf("HostConfig lost volume or PortBindings: binds=%v ports=%v", hc.Binds, hc.PortBindings)
	}

	// 2. Disabling external TCP yields empty PortBindings so the host port is closed.
	_, emptyBindings, err := docker.BuildPortBindings(5432, 0, false)
	if err != nil {
		t.Fatalf("BuildPortBindings disabled err: %v", err)
	}
	if len(emptyBindings) != 0 {
		t.Fatalf("expected empty PortBindings when disabled, got %v", emptyBindings)
	}

	// 3. VerifyTCPListen succeeds on an active local listener and fails on a closed port.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := docker.VerifyTCPListen(context.Background(), "127.0.0.1", port, 2*time.Second); err != nil {
		_ = ln.Close()
		t.Fatalf("expected VerifyTCPListen to succeed on active port %d: %v", port, err)
	}
	_ = ln.Close()
	if err := docker.VerifyTCPListen(context.Background(), "127.0.0.1", port, 600*time.Millisecond); err == nil {
		t.Fatalf("expected VerifyTCPListen to fail on closed port %d", port)
	}
}

func TestAutoPreviewRandomPrefixAndProxyFrameStrip(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatalf("cipher: %v", err)
	}
	rawKey, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: "root", Hash: crypto.HashToken(rawKey), Name: "root", Scope: "owner"})
	_ = db.CreateOrg(ctx, &core.Org{ID: "org1", Name: "Acme", Slug: "acme"})
	_, _ = db.SetSetting(ctx, "preview_wildcard_domain", "pre.example.com")
	_, _ = db.SetSetting(ctx, "preview_wildcard_verified", "true")

	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir, APIAddr: "127.0.0.1:9090"}, DB: db, Cipher: cipher})
	h := srv.Handler()

	// 1. Creating an app WITHOUT magic_domain: true automatically assigns <random6>-<slug>.pre.example.com.
	createReq := httptest.NewRequest(http.MethodPost, "/v1/services", bytes.NewBufferString(`{"org_id":"org1","kind":"app","engine":"image","name":"web-app","image":"nginx:alpine","auto_deploy":false}`))
	createReq.Header.Set("Authorization", "Bearer "+rawKey)
	createReq.Header.Set("Content-Type", "application/json")
	createRec := httptest.NewRecorder()
	h.ServeHTTP(createRec, createReq)
	if createRec.Code != http.StatusCreated {
		t.Fatalf("create app failed: %d %s", createRec.Code, createRec.Body.String())
	}
	var created struct {
		Service api.ServiceDTO `json:"service"`
		Domain  core.Domain    `json:"domain"`
	}
	if err := json.Unmarshal(createRec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create resp: %v", err)
	}
	pat := regexp.MustCompile(`^[a-z0-9]{6}\.pre\.example\.com$`)
	if !pat.MatchString(created.Domain.Hostname) || created.Domain.Kind != "preview" {
		t.Fatalf("expected auto-assigned random-prefix preview domain matching %s, got %+v", pat.String(), created.Domain)
	}

	// 2. /internal/caddy/ask approves the auto-assigned preview host from loopback.
	askReq := httptest.NewRequest(http.MethodGet, "/internal/caddy/ask?domain="+created.Domain.Hostname, nil)
	askReq.RemoteAddr = "127.0.0.1:54321"
	askRec := httptest.NewRecorder()
	h.ServeHTTP(askRec, askReq)
	if askRec.Code != http.StatusOK {
		t.Fatalf("expected 200 from /internal/caddy/ask for %s, got %d (%s)", created.Domain.Hostname, askRec.Code, askRec.Body.String())
	}

	// 3. Authenticated preview proxy strips X-Frame-Options + CSP frame-ancestors and rewrites Location.
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; img-src *")
		w.Header().Set("Location", "/dashboard")
		w.WriteHeader(http.StatusFound)
	}))
	defer upstream.Close()
	_, portStr, _ := net.SplitHostPort(strings.TrimPrefix(upstream.URL, "http://"))
	var upPort int
	for _, ch := range portStr {
		upPort = upPort*10 + int(ch-'0')
	}
	svcRow, _ := db.GetService(ctx, created.Service.ID)
	svcRow.ContainerIP = "127.0.0.1"
	svcRow.Port = upPort
	svcRow.State = "running"
	_ = db.UpdateService(ctx, svcRow)

	pxReq := httptest.NewRequest(http.MethodGet, "/v1/services/"+created.Service.ID+"/preview-proxy/", nil)
	pxReq.Header.Set("Authorization", "Bearer "+rawKey)
	pxRec := httptest.NewRecorder()
	h.ServeHTTP(pxRec, pxReq)
	if pxRec.Code != http.StatusFound {
		t.Fatalf("expected 302 from preview-proxy, got %d (%s)", pxRec.Code, pxRec.Body.String())
	}
	if pxRec.Header().Get("X-Frame-Options") != "" {
		t.Fatalf("X-Frame-Options must be stripped, got %q", pxRec.Header().Get("X-Frame-Options"))
	}
	csp := pxRec.Header().Get("Content-Security-Policy")
	if strings.Contains(strings.ToLower(csp), "frame-ancestors") || !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP frame-ancestors not cleanly stripped: %q", csp)
	}
	wantLoc := "/api/preview/" + created.Service.ID + "/dashboard"
	if got := pxRec.Header().Get("Location"); got != wantLoc {
		t.Fatalf("expected rewritten Location %q, got %q", wantLoc, got)
	}
}

func TestSelectDockerfileTarget(t *testing.T) {
	cases := []struct {
		name        string
		dockerfile  string
		wantTarget  string
		wantSkipped string
	}{
		{
			name: "uptime_kuma_multistage",
			dockerfile: strings.Join([]string{
				"FROM louislam/uptime-kuma:builder-go3 AS build_healthcheck",
				"FROM louislam/uptime-kuma:base3 AS build",
				"FROM $BASE_IMAGE AS release",
				"FROM release AS rootless",
				"FROM release AS nightly",
				"FROM nightly AS nightly-rootless",
				"FROM louislam/uptime-kuma:base3 AS pr-test3",
				"FROM louislam/uptime-kuma:base3 AS upload-artifact",
			}, "\n"),
			wantTarget:  "release",
			wantSkipped: "upload-artifact",
		},
		{
			name:        "single_stage",
			dockerfile:  "FROM node:22-alpine\nCMD [\"node\", \"index.js\"]\n",
			wantTarget:  "",
			wantSkipped: "",
		},
		{
			name:        "normal_builder_runner",
			dockerfile:  "FROM node:22 AS builder\nRUN npm run build\nFROM node:22-alpine AS runner\nCMD [\"node\", \"server.js\"]\n",
			wantTarget:  "",
			wantSkipped: "",
		},
		{
			name:        "trailing_test_prefers_app",
			dockerfile:  "FROM golang:1.24 AS builder\nFROM alpine:3.20 AS app\nFROM golang:1.24 AS test\n",
			wantTarget:  "app",
			wantSkipped: "test",
		},
		{
			name:        "platform_flag_and_lint_stage",
			dockerfile:  "FROM --platform=$BUILDPLATFORM node:22 AS builder\nFROM nginx:alpine AS prod\nFROM node:22 AS lint\n",
			wantTarget:  "prod",
			wantSkipped: "lint",
		},
		{
			name:        "inline_comment_on_from_stage",
			dockerfile:  "FROM node:22 AS builder # build stage\nFROM node:22-alpine AS runner # runtime\nFROM node:22 AS upload-artifact # ci only\n",
			wantTarget:  "runner",
			wantSkipped: "upload-artifact",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotTarget, gotSkipped := build.SelectDockerfileTarget(tc.dockerfile)
			if gotTarget != tc.wantTarget || gotSkipped != tc.wantSkipped {
				t.Fatalf("SelectDockerfileTarget() = (%q, %q), want (%q, %q)", gotTarget, gotSkipped, tc.wantTarget, tc.wantSkipped)
			}
		})
	}
}

func TestBuilderInstallCmdAndAutoFallback(t *testing.T) {
	rpCmd, err := build.InstallCmd("railpack")
	if err != nil || !strings.Contains(rpCmd, " -y") {
		t.Fatalf("unexpected railpack install cmd: %q (err=%v)", rpCmd, err)
	}
	nxCmd, err := build.InstallCmd("nixpacks")
	if err != nil || !strings.Contains(nxCmd, " -y") {
		t.Fatalf("unexpected nixpacks install cmd: %q (err=%v)", nxCmd, err)
	}
	pkCmd, err := build.InstallCmd("pack")
	if err != nil || strings.Contains(pkCmd, "releases/latest/download/pack-linux.tgz") || !strings.Contains(pkCmd, "pack-${TAG}-") {
		t.Fatalf("unexpected pack install cmd: %q (err=%v)", pkCmd, err)
	}

	// Simulate PATH containing only nixpacks (no railpack, no pack).
	binDir := t.TempDir()
	nxBin := filepath.Join(binDir, "nixpacks")
	if err := os.WriteFile(nxBin, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake nixpacks: %v", err)
	}
	t.Setenv("PATH", binDir)
	chosen, note := build.ResolveAvailableAuto("railpack")
	if chosen != "nixpacks" || note == "" {
		t.Fatalf("expected fallback railpack -> nixpacks, got (%q, %q)", chosen, note)
	}

	// Simulate PATH with no CLI builders installed.
	t.Setenv("PATH", t.TempDir())
	chosen, note = build.ResolveAvailableAuto("railpack")
	if chosen != "railpack" || note != "" {
		t.Fatalf("expected unchanged railpack when none installed, got (%q, %q)", chosen, note)
	}

	// Ensure pack alias resolves cleanly and MinimalHostEnv includes /usr/local/bin & DOCKER_BUILDKIT=1.
	if b, err := build.Lookup("pack"); err != nil || b.Name() != "buildpacks" {
		t.Fatalf("expected pack alias -> buildpacks, got (%v, %v)", b, err)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("DOCKER_BUILDKIT", "")
	envStr := strings.Join(build.MinimalHostEnv(), "\n")
	if !strings.Contains(envStr, "/usr/local/bin") {
		t.Fatalf("MinimalHostEnv missing /usr/local/bin: %s", envStr)
	}
	if !strings.Contains(envStr, "DOCKER_BUILDKIT=1") {
		t.Fatalf("MinimalHostEnv missing DOCKER_BUILDKIT=1: %s", envStr)
	}

	// Ensure docker/dockerfile is auto-detected with repo root as build context (e.g. uptime-kuma).
	kumaDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(kumaDir, "package.json"), []byte(`{"name":"uptime-kuma"}`), 0o600)
	_ = os.MkdirAll(filepath.Join(kumaDir, "docker"), 0o755)
	_ = os.WriteFile(filepath.Join(kumaDir, "docker", "dockerfile"), []byte("FROM node:22 AS release\nFROM node:22 AS upload-artifact\n"), 0o600)
	det, err := build.Detect(kumaDir, "", nil)
	if err != nil {
		t.Fatalf("detect error: %v", err)
	}
	if det.Engine != "dockerfile" || det.RootDir != "." || !strings.EqualFold(det.Dockerfile, "docker/dockerfile") {
		t.Fatalf("expected dockerfile / root '.' / 'docker/dockerfile', got %+v", det)
	}
}
