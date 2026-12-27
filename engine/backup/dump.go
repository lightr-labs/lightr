package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
)

func SnapshotState(ctx context.Context, db *core.DB, cfgPath, keyPath, outPath string, includeKey bool, emit jobs.Emit) error {
	tmp, err := os.MkdirTemp("", "lightr-state-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	snap := filepath.Join(tmp, "state.db")
	if _, err := db.SQL().ExecContext(ctx, "VACUUM INTO ?", snap); err != nil {
		return fmt.Errorf("VACUUM INTO: %w", err)
	}
	files := map[string]string{"state.db": snap}
	if cfgPath != "" {
		if _, err := os.Stat(cfgPath); err == nil {
			files["config.yaml"] = cfgPath
		}
	}
	if includeKey && keyPath != "" {
		if _, err := os.Stat(keyPath); err == nil {
			if emit != nil {
				emit("stderr", "WARNING: include_key=true — bundling master.key")
			}
			files["master.key"] = keyPath
		}
	}
	return tarFiles(outPath, files)
}

var safeDBIdentRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$`)

// ValidateDBIdent enforces safe database name, username, and service ID syntax
// (no leading hyphens, no shell metacharacters, no SQL quote/delimiter characters).
func ValidateDBIdent(label, val string) error {
	if !safeDBIdentRe.MatchString(val) {
		return fmt.Errorf("invalid %s %q: must match ^[A-Za-z0-9_][A-Za-z0-9_-]{0,63}$", label, val)
	}
	return nil
}

func BuildDumpCommand(svc *core.Service, spec core.DBSpec, pw string) (args, env []string, err error) {
	if err := ValidateDBIdent("service id", svc.ID); err != nil {
		return nil, nil, err
	}
	host := "lightr_db_" + svc.ID
	spec.Username, spec.DBName = docker.NormalizeDBCreds(svc.Engine, spec.Username, spec.DBName)
	if svc.Engine != "redis" && svc.Engine != "valkey" {
		if err := ValidateDBIdent("username", spec.Username); err != nil {
			return nil, nil, err
		}
	}
	if svc.Engine == "postgres" || svc.Engine == "pgvector" || svc.Engine == "mysql" || svc.Engine == "mariadb" || svc.Engine == "clickhouse" {
		if err := ValidateDBIdent("db_name", spec.DBName); err != nil {
			return nil, nil, err
		}
	}
	switch svc.Engine {
	case "postgres", "pgvector":
		return []string{"exec", "-e", "PGPASSWORD", host, "pg_dump", "-U", spec.Username, spec.DBName}, []string{"PGPASSWORD=" + pw}, nil
	case "mysql":
		return []string{"exec", "-e", "MYSQL_PWD", host, "mysqldump", "-u", spec.Username, spec.DBName}, []string{"MYSQL_PWD=" + pw}, nil
	case "mariadb":
		return []string{"exec", "-e", "MYSQL_PWD", host, "mariadb-dump", "-u", spec.Username, spec.DBName}, []string{"MYSQL_PWD=" + pw}, nil
	case "mongo":
		return []string{"exec", host, "mongodump", "--username", spec.Username, "--password", pw, "--authenticationDatabase", "admin", "--archive"}, nil, nil
	case "redis":
		return []string{"exec", "-e", "REDISCLI_AUTH", host, "redis-cli", "--rdb", "-"}, []string{"REDISCLI_AUTH=" + pw}, nil
	case "valkey":
		return []string{"exec", "-e", "REDISCLI_AUTH", host, "valkey-cli", "--rdb", "-"}, []string{"REDISCLI_AUTH=" + pw}, nil
	case "clickhouse":
		return []string{"exec", "-e", "CLICKHOUSE_PASSWORD", host, "clickhouse-client", "--user", spec.Username, "--database", spec.DBName, "--query", "BACKUP DATABASE `" + spec.DBName + "` TO STDOUT"}, []string{"CLICKHOUSE_PASSWORD=" + pw}, nil
	default:
		return nil, nil, fmt.Errorf("unsupported db engine %q", svc.Engine)
	}
}

func DumpDB(ctx context.Context, svc *core.Service, cipher *crypto.Cipher, outGz string, emit jobs.Emit) error {
	var spec core.DBSpec
	if err := json.Unmarshal([]byte(svc.SpecJSON), &spec); err != nil {
		return err
	}
	pw := spec.PasswordPlain
	if spec.Encrypted && spec.PasswordEnc != "" {
		var err error
		pw, err = cipher.Decrypt(spec.PasswordEnc, crypto.AAD("services", "spec_json", svc.ID))
		if err != nil {
			return err
		}
	}
	args, extraEnv, err := BuildDumpCommand(svc, spec, pw)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(outGz, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	cmd := exec.CommandContext(ctx, "docker", args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.Stdout = gz
	stderr, _ := cmd.StderrPipe()
	if err := cmd.Start(); err != nil {
		return err
	}
	sc := bufio.NewScanner(stderr)
	for sc.Scan() {
		if emit != nil {
			line := sc.Text()
			if pw != "" {
				line = strings.ReplaceAll(line, pw, "[redacted]")
			}
			emit("stderr", line)
		}
	}
	return cmd.Wait()
}

func EncryptFile(cipher *crypto.Cipher, src, dst, aad string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := cipher.EncryptStream(in, out, aad, crypto.DefaultChunkSize); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	if err := out.Sync(); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func DecryptFile(cipher *crypto.Cipher, src, dst, aad string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if err := cipher.DecryptStream(in, out, aad); err != nil {
		_ = out.Close()
		_ = os.Remove(dst)
		return err
	}
	return out.Close()
}

func FileSHA256(path string) (string, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	return hex.EncodeToString(h.Sum(nil)), n, err
}

func Run(ctx context.Context, db *core.DB, cipher *crypto.Cipher, runner *jobs.Runner, cfgPath, keyPath, backupsDir string, serviceID, providerID, scheduleID, kind string, encrypt, includeKey bool, retention int) (*core.Job, error) {
	return runner.Run(ctx, jobs.Spec{ServiceID: serviceID, ProviderID: providerID, ScheduleID: scheduleID, Kind: "backup"}, func(jCtx context.Context, emit jobs.Emit, job *core.Job) (int64, error) {
		tmp, err := os.MkdirTemp("", "lightr-bkp-*")
		if err != nil {
			return 1, err
		}
		defer os.RemoveAll(tmp)
		raw := filepath.Join(tmp, "bkp.gz")
		switch kind {
		case "state":
			err = SnapshotState(jCtx, db, cfgPath, keyPath, raw, includeKey, emit)
		case "database", "db", "":
			svc, gErr := db.GetService(jCtx, serviceID)
			if gErr != nil {
				return 1, gErr
			}
			err = DumpDB(jCtx, svc, cipher, raw, emit)
		default:
			return 1, fmt.Errorf("invalid backup kind %q", kind)
		}
		if err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		final := raw
		ext := ".gz"
		if encrypt {
			enc := raw + ".enc"
			if err := EncryptFile(cipher, raw, enc, crypto.AAD("jobs", "artifact_key", job.ID)); err != nil {
				return 1, err
			}
			final = enc
			ext = ".gz.enc"
		}
		sum, sz, err := FileSHA256(final)
		if err != nil {
			return 1, err
		}
		key := fmt.Sprintf("%s/%s_%s%s", kind, time.Now().UTC().Format("20060102T150405Z"), job.ID[:6], ext)
		if providerID != "" {
			key, sz, err = Upload(jCtx, db, cipher, providerID, final, key)
			if err != nil {
				emit("stderr", err.Error())
				return 1, err
			}
		} else {
			dest := filepath.Join(backupsDir, filepath.FromSlash(key))
			if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
				return 1, err
			}
			if err := copyFile(final, dest); err != nil {
				return 1, err
			}
			key = dest
		}
		job.ArtifactKey, job.SizeBytes, job.SHA256 = key, sz, sum
		emit("stdout", fmt.Sprintf("Backup stored: %s (%d bytes, sha256=%s)", key, sz, sum[:12]))
		if retention > 0 && scheduleID != "" {
			Prune(jCtx, db, cipher, scheduleID, providerID, retention, emit)
		}
		return 0, nil
	})
}

func tarFiles(outPath string, files map[string]string) error {
	f, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer f.Close()
	gz := gzip.NewWriter(f)
	defer gz.Close()
	tw := tar.NewWriter(gz)
	defer tw.Close()
	for name, src := range files {
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: info.Size(), ModTime: info.ModTime()}); err != nil {
			return err
		}
		in, err := os.Open(src)
		if err != nil {
			return err
		}
		_, err = io.Copy(tw, in)
		_ = in.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}
