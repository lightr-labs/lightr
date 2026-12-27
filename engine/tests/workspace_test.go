package tests

import (
	"context"
	"strings"
	"testing"

	"engine/api"
	"engine/docker"
)

func TestDBQueryCmdSecurityAndEngines(t *testing.T) {
	t.Run("postgres uses env password and preserves query verbatim", func(t *testing.T) {
		cmd, env, format, err := docker.DBQueryCmd("postgres", "app", "mydb", "s3cr3t", "SELECT 1; -- $(id)")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if format != "tsv" {
			t.Fatalf("want format tsv, got %q", format)
		}
		if len(env) != 1 || env[0] != "PGPASSWORD=s3cr3t" {
			t.Fatalf("unexpected env: %v", env)
		}
		for _, part := range cmd {
			if strings.Contains(part, "s3cr3t") {
				t.Fatalf("password leaked into cmd arg: %v", cmd)
			}
		}
		if cmd[len(cmd)-1] != "SELECT 1; -- $(id)" {
			t.Fatalf("query altered: %q", cmd[len(cmd)-1])
		}
	})

	t.Run("mysql and mariadb use MYSQL_PWD", func(t *testing.T) {
		for _, eng := range []string{"mysql", "mariadb"} {
			cmd, env, format, err := docker.DBQueryCmd(eng, "root", "app", "pw!", "SHOW TABLES;")
			if err != nil {
				t.Fatalf("%s error: %v", eng, err)
			}
			if format != "tsv" {
				t.Fatalf("%s want tsv, got %q", eng, format)
			}
			if len(env) != 1 || env[0] != "MYSQL_PWD=pw!" {
				t.Fatalf("%s unexpected env: %v", eng, env)
			}
			for _, part := range cmd {
				if strings.Contains(part, "pw!") {
					t.Fatalf("%s password leaked into cmd: %v", eng, cmd)
				}
			}
		}
	})

	t.Run("redis splits quoted tokens cleanly", func(t *testing.T) {
		cmd, env, format, err := docker.DBQueryCmd("redis", "", "", "rpw", `SET "my key" "hello world"`)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if format != "raw" {
			t.Fatalf("want raw, got %q", format)
		}
		if len(env) != 1 || env[0] != "REDISCLI_AUTH=rpw" {
			t.Fatalf("unexpected env: %v", env)
		}
		want := []string{"redis-cli", "--no-auth-warning", "SET", "my key", "hello world"}
		if len(cmd) != len(want) {
			t.Fatalf("want %v, got %v", want, cmd)
		}
		for i := range want {
			if cmd[i] != want[i] {
				t.Fatalf("arg %d: want %q, got %q", i, want[i], cmd[i])
			}
		}
	})

	t.Run("rejects empty query and unsupported engine", func(t *testing.T) {
		if _, _, _, err := docker.DBQueryCmd("postgres", "app", "app", "", "   "); err == nil {
			t.Fatal("expected error for empty query")
		}
		if _, _, _, err := docker.DBQueryCmd("sqlite", "app", "app", "", "SELECT 1"); err == nil {
			t.Fatal("expected error for unsupported engine")
		}
	})
}

func TestParseTSVQueryResult(t *testing.T) {
	raw := "id\tname\n1\talpha\n2\tbeta\n3\tgamma\n(3 rows)\n"
	cols, rows, trunc := api.ParseTSVQueryResult("postgres", raw, 2)
	if len(cols) != 2 || cols[0] != "id" || cols[1] != "name" {
		t.Fatalf("unexpected cols: %v", cols)
	}
	if !trunc {
		t.Fatal("expected truncation when maxRows=2 and 3 rows returned")
	}
	if len(rows) != 2 || rows[1][1] != "beta" {
		t.Fatalf("unexpected rows: %v", rows)
	}

	emptyCols, emptyRows, emptyTrunc := api.ParseTSVQueryResult("postgres", "\n", 50)
	if len(emptyCols) != 0 || len(emptyRows) != 0 || emptyTrunc {
		t.Fatalf("expected empty result, got %v %v %v", emptyCols, emptyRows, emptyTrunc)
	}
	_ = context.Background()
}
