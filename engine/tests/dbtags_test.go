package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"engine/api"
	"engine/config"
	"engine/core"
	"engine/crypto"
	"engine/docker"
)

func TestDBVolumePathByMajorVersion(t *testing.T) {
	cases := []struct {
		engine  string
		version string
		want    string
	}{
		{"postgres", "19", "/var/lib/postgresql"},
		{"postgres", "18", "/var/lib/postgresql"},
		{"postgres", "18.2", "/var/lib/postgresql"},
		{"postgres", "17", "/var/lib/postgresql/data"},
		{"postgres", "17-alpine", "/var/lib/postgresql/data"},
		{"postgres", "16", "/var/lib/postgresql/data"},
		{"postgres", "15", "/var/lib/postgresql/data"},
		{"postgres", "", "/var/lib/postgresql"},
		{"pgvector", "pg19", "/var/lib/postgresql"},
		{"pgvector", "pg18", "/var/lib/postgresql"},
		{"pgvector", "pg17", "/var/lib/postgresql/data"},
		{"pgvector", "pg15", "/var/lib/postgresql/data"},
		{"mysql", "9.7", "/var/lib/mysql"},
		{"mariadb", "12.3", "/var/lib/mysql"},
		{"redis", "8", "/data"},
		{"valkey", "9.2", "/data"},
		{"mongo", "9.0", "/data/db"},
		{"clickhouse", "26", "/var/lib/clickhouse"},
	}
	for _, tc := range cases {
		if got := docker.DBVolumePath(tc.engine, tc.version); got != tc.want {
			t.Fatalf("DBVolumePath(%q, %q) = %q, want %q", tc.engine, tc.version, got, tc.want)
		}
	}
}

func TestDBRegistryTagResolverAndFallback(t *testing.T) {
	// 1. Live filtering excludes alpine, rc/beta, and sorts newest first.
	filtered := docker.FilterOfficialDBTags("postgres", []string{
		"19-alpine", "19", "19rc1", "18", "17-bookworm", "17", "16", "15", "14", "latest",
	}, 15, 6)
	want := "19,18,17,16,15"
	if strings.Join(filtered, ",") != want {
		t.Fatalf("FilterOfficialDBTags postgres = %v, want %s", filtered, want)
	}

	// 2. Offline fallback returns late-2026 non-Alpine official defaults.
	docker.SetRegistryTransport(roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Body:       io.NopCloser(strings.NewReader("rate limited")),
			Header:     make(http.Header),
		}, nil
	}))
	defer docker.SetRegistryTransport(nil)

	engines := docker.ListDBEnginesLive(context.Background())
	defaults := map[string]string{}
	for _, e := range engines {
		defaults[e.Name] = e.DefaultVer
		if strings.Contains(e.DefaultVer, "alpine") {
			t.Fatalf("default version for %s must not be alpine: %q", e.Name, e.DefaultVer)
		}
	}
	expectedDefaults := map[string]string{
		"postgres":   "19",
		"pgvector":   "pg19",
		"mysql":      "9.7",
		"mariadb":    "12.3",
		"redis":      "8",
		"valkey":     "9.2",
		"mongo":      "9.0",
		"clickhouse": "26",
	}
	for eng, wantVer := range expectedDefaults {
		if defaults[eng] != wantVer {
			t.Fatalf("fallback default for %s = %q, want %q", eng, defaults[eng], wantVer)
		}
	}
}

func TestAutoCreateDatabaseAllDefaults(t *testing.T) {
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
	_ = db.CreateProject(ctx, &core.Project{ID: "proj1", OrgID: "org1", Name: "default", Network: "lightr_net_proj1"})

	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir}, DB: db, Cipher: cipher})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]any{
		"project_id": "proj1",
		"kind":       "database",
		"engine":     "postgres",
		"name":       "",
		"spec_json":  "{}",
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/v1/services", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+rawKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("auto create db failed: %d %s", resp.StatusCode, string(raw))
	}
	var created struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Image       string `json:"image"`
		Port        int    `json:"port"`
	}
	_ = json.Unmarshal(raw, &created)
	if !strings.HasPrefix(created.Name, "postgres-") {
		t.Fatalf("expected auto-generated postgres-* name, got %q", created.Name)
	}
	if created.Image != "postgres:19" || created.Environment != "prod" || created.Port != 5432 {
		t.Fatalf("unexpected auto db fields: %+v", created)
	}
	stored, err := db.GetService(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var spec core.DBSpec
	if err := json.Unmarshal([]byte(stored.SpecJSON), &spec); err != nil {
		t.Fatal(err)
	}
	if spec.Version != "19" || spec.VolumePath != "/var/lib/postgresql" {
		t.Fatalf("unexpected spec version/volume: %+v", spec)
	}
	if spec.Username != "postgres" || !strings.HasPrefix(spec.DBName, "postgres_") || !spec.Encrypted || spec.PasswordEnc == "" {
		t.Fatalf("unexpected auto credentials: %+v", spec)
	}
}
