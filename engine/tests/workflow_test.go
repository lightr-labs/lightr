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
	"testing"
	"time"

	"engine/api"
	"engine/build"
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
			if cs.ExternalIPURL != tc.wantExtIP {
				t.Fatalf("external IP: want %q, got %q", tc.wantExtIP, cs.ExternalIPURL)
			}
			if cs.ExternalURL != tc.wantExtDom {
				t.Fatalf("external uri (with domain): want %q, got %q", tc.wantExtDom, cs.ExternalURL)
			}
			// Without custom domain, external_uri falls back to public IP.
			csIP := docker.BuildDBConnections(tc.engine, "u", "p", "db-1", tc.internalPort, "mydb", false, true, 20001, "", "203.0.113.10")
			if csIP.ExternalHost != "203.0.113.10" || csIP.ExternalURL != tc.wantExtIP {
				t.Fatalf("external IP fallback: want host=203.0.113.10 uri=%q, got host=%q uri=%q", tc.wantExtIP, csIP.ExternalHost, csIP.ExternalURL)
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
