package backup

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
)

func Restore(ctx context.Context, db *core.DB, cipher *crypto.Cipher, runner *jobs.Runner, jobID string, skipSafety bool) (*core.Job, error) {
	orig, err := db.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return runner.Run(ctx, jobs.Spec{ServiceID: orig.ServiceID, ProviderID: orig.ProviderID, Kind: "restore"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		tmp, err := os.MkdirTemp("", "lightr-rst-*")
		if err != nil {
			return 1, err
		}
		defer os.RemoveAll(tmp)
		dl := filepath.Join(tmp, "dl.bin")
		if orig.ProviderID != "" {
			if err := Download(jCtx, db, cipher, orig.ProviderID, orig.ArtifactKey, dl); err != nil {
				return 1, err
			}
		} else if err := copyFile(orig.ArtifactKey, dl); err != nil {
			return 1, err
		}
		got, _, err := FileSHA256(dl)
		if err != nil {
			return 1, err
		}
		if orig.SHA256 == "" {
			return 1, fmt.Errorf("backup job %s is missing sha256 digest; refusing unverified restore", orig.ID)
		}
		if !strings.EqualFold(got, orig.SHA256) {
			return 1, fmt.Errorf("sha256 mismatch: got %s want %s", got, orig.SHA256)
		}
		arc := dl
		if strings.HasSuffix(orig.ArtifactKey, ".enc") {
			arc = filepath.Join(tmp, "dec.gz")
			if err := DecryptFile(cipher, dl, arc, crypto.AAD("jobs", "artifact_key", orig.ID)); err != nil {
				return 1, err
			}
		}
		if orig.ServiceID == "" {
			emit("stdout", "State backup verified and decrypted cleanly.")
			return 0, nil
		}
		svc, err := db.GetService(jCtx, orig.ServiceID)
		if err != nil {
			return 1, err
		}

		// Mandatory pre-restore safety snapshot before overwriting live data (opt-out only with skipSafety=true).
		if !skipSafety {
			safetyDir := filepath.Dir(orig.ArtifactKey)
			isTemp := false
			if orig.ProviderID != "" || safetyDir == "." {
				safetyDir = tmp
				isTemp = true
			}
			_ = os.MkdirAll(safetyDir, 0o700)
			safetyPath := filepath.Join(safetyDir, fmt.Sprintf("pre-restore-%s-%s.gz", svc.ID, time.Now().UTC().Format("20060102T150405Z")))
			if err := DumpDB(jCtx, svc, cipher, safetyPath, emit); err != nil {
				emit("stderr", "pre-restore safety snapshot failed: "+err.Error())
				return 1, fmt.Errorf("pre-restore safety snapshot failed: %w", err)
			}
			if !isTemp && strings.HasSuffix(orig.ArtifactKey, ".enc") && cipher != nil {
				encSafety := safetyPath + ".enc"
				if err := EncryptFile(cipher, safetyPath, encSafety, crypto.AAD("jobs", "artifact_key", orig.ID)); err == nil {
					_ = os.Remove(safetyPath)
					safetyPath = encSafety
				}
			}
			if !isTemp {
				emit("stdout", "pre-restore safety snapshot saved: "+safetyPath)
			}
		}

		var spec core.DBSpec
		if err := json.Unmarshal([]byte(svc.SpecJSON), &spec); err != nil {
			return 1, err
		}
		pw := spec.PasswordPlain
		if spec.Encrypted && spec.PasswordEnc != "" {
			pw, err = cipher.Decrypt(spec.PasswordEnc, crypto.AAD("services", "spec_json", svc.ID))
			if err != nil {
				return 1, err
			}
		}
		args, extraEnv, err := BuildRestoreCommand(svc, spec, pw)
		if err != nil {
			return 1, err
		}
		arcFile, err := os.Open(arc)
		if err != nil {
			return 1, err
		}
		defer arcFile.Close()
		gz, err := gzip.NewReader(arcFile)
		if err != nil {
			return 1, err
		}
		defer gz.Close()
		cmd := exec.CommandContext(jCtx, "docker", args...)
		if len(extraEnv) > 0 {
			cmd.Env = append(os.Environ(), extraEnv...)
		}
		cmd.Stdin = gz
		out, err := cmd.CombinedOutput()
		if err != nil {
			msg := string(out)
			if pw != "" {
				msg = strings.ReplaceAll(msg, pw, "[redacted]")
			}
			emit("stderr", msg)
			return 1, err
		}
		emit("stdout", "Database restore completed.")
		return 0, nil
	})
}

func BuildRestoreCommand(svc *core.Service, spec core.DBSpec, pw string) (args, env []string, err error) {
	if err := ValidateDBIdent("service id", svc.ID); err != nil {
		return nil, nil, err
	}
	spec.Username, spec.DBName = docker.NormalizeDBCreds(svc.Engine, spec.Username, spec.DBName)
	if err := ValidateDBIdent("username", spec.Username); err != nil {
		return nil, nil, err
	}
	if svc.Engine != "mongo" {
		if err := ValidateDBIdent("db_name", spec.DBName); err != nil {
			return nil, nil, err
		}
	}
	host := "lightr_db_" + svc.ID
	switch svc.Engine {
	case "postgres", "pgvector":
		return []string{"exec", "-i", "-e", "PGPASSWORD", host, "psql", "-v", "ON_ERROR_STOP=1", "--single-transaction", "-U", spec.Username, "-d", spec.DBName}, []string{"PGPASSWORD=" + pw}, nil
	case "mysql":
		return []string{"exec", "-i", "-e", "MYSQL_PWD", host, "mysql", "-u", spec.Username, spec.DBName}, []string{"MYSQL_PWD=" + pw}, nil
	case "mariadb":
		return []string{"exec", "-i", "-e", "MYSQL_PWD", host, "mariadb", "-u", spec.Username, spec.DBName}, []string{"MYSQL_PWD=" + pw}, nil
	case "mongo":
		return []string{"exec", "-i", host, "mongorestore", "--username", spec.Username, "--password", pw, "--authenticationDatabase", "admin", "--archive"}, nil, nil
	case "clickhouse":
		return []string{"exec", "-i", "-e", "CLICKHOUSE_PASSWORD", host, "clickhouse-client", "--user", spec.Username, "--database", spec.DBName, "--multiquery"}, []string{"CLICKHOUSE_PASSWORD=" + pw}, nil
	default:
		return nil, nil, fmt.Errorf("manual restore required for engine %s", svc.Engine)
	}
}
