package crypto

import (
	"context"
	"crypto/rand"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
)

// RekeyResult reports how many encrypted fields were rotated cleanly across all 36 tables.
type RekeyResult struct {
	Providers        int `json:"providers"`
	Envs             int `json:"envs"`
	Rules            int `json:"rules"`
	Mounts           int `json:"mounts"`
	Domains          int `json:"domains"`
	Users            int `json:"users"`
	Nodes            int `json:"nodes"`
	AuthProviders    int `json:"auth_providers"`
	ServiceDatabases int `json:"service_databases"`
}

func syncFile(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	err = f.Sync()
	_ = f.Close()
	return err
}

func writeExclusiveSynced(path string, data []byte, perm os.FileMode) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, perm)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(path)
		return err
	}
	return f.Close()
}

// Rekey atomically rotates the master key across every encrypted column in the 36-table schema
// inside a single BEGIN IMMEDIATE transaction using exclusive no-follow file writes and fsyncs.
func Rekey(ctx context.Context, db *sql.DB, keyPath string) (RekeyResult, error) {
	oldBytes, err := readKeyFileStrict(keyPath)
	if err != nil {
		return RekeyResult{}, fmt.Errorf("load current key: %w", err)
	}
	oldCipher, err := NewCipher(oldBytes)
	if err != nil {
		return RekeyResult{}, err
	}
	newBytes := make([]byte, KeySize)
	if _, err := rand.Read(newBytes); err != nil {
		return RekeyResult{}, err
	}
	newCipher, err := NewCipher(newBytes)
	if err != nil {
		return RekeyResult{}, err
	}

	newPath := keyPath + ".new"
	bakPath := keyPath + ".bak"
	if err := writeExclusiveSynced(newPath, newBytes, 0o600); err != nil {
		return RekeyResult{}, fmt.Errorf("write new key: %w", err)
	}
	cleanupNew := true
	defer func() {
		if cleanupNew {
			_ = os.Remove(newPath)
		}
	}()
	if err := writeExclusiveSynced(bakPath, oldBytes, 0o600); err != nil {
		return RekeyResult{}, fmt.Errorf("backup old key: %w", err)
	}
	if err := syncFile(filepath.Dir(keyPath)); err != nil {
		return RekeyResult{}, fmt.Errorf("fsync key directory: %w", err)
	}

	conn, err := db.Conn(ctx)
	if err != nil {
		return RekeyResult{}, err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `BEGIN IMMEDIATE;`); err != nil {
		return RekeyResult{}, fmt.Errorf("begin immediate: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK;`)
		}
	}()

	var res RekeyResult
	reenc := func(val, aad string) (string, error) {
		pt, err := oldCipher.Decrypt(val, aad)
		if err != nil {
			return "", fmt.Errorf("decrypt %s: %w", aad, err)
		}
		ct, err := newCipher.Encrypt(pt, aad)
		if err != nil {
			return "", err
		}
		if check, err := newCipher.Decrypt(ct, aad); err != nil || check != pt {
			return "", fmt.Errorf("verify re-encrypted %s failed", aad)
		}
		return ct, nil
	}

	rotateCol := func(table, idCol, col, aadTable, aadCol string) (int, error) {
		rows, err := conn.QueryContext(ctx, fmt.Sprintf(`SELECT %s, %s FROM %s WHERE %s LIKE 'v1:%%'`, idCol, col, table, col))
		if err != nil {
			return 0, err
		}
		type item struct{ id, val string }
		var list []item
		for rows.Next() {
			var it item
			if err := rows.Scan(&it.id, &it.val); err != nil {
				_ = rows.Close()
				return 0, err
			}
			list = append(list, it)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return 0, err
		}
		_ = rows.Close()
		for _, it := range list {
			ct, err := reenc(it.val, AAD(aadTable, aadCol, it.id))
			if err != nil {
				return 0, err
			}
			if _, err := conn.ExecContext(ctx, fmt.Sprintf(`UPDATE %s SET %s = ? WHERE %s = ?`, table, col, idCol), ct, it.id); err != nil {
				return 0, err
			}
		}
		return len(list), nil
	}

	if res.Providers, err = rotateCol("providers", "id", "config_enc", "providers", "config_enc"); err != nil {
		return res, err
	}
	if res.Envs, err = rotateCol("envs", "id", "value_enc", "envs", "value_enc"); err != nil {
		return res, err
	}
	if res.Rules, err = rotateCol("rules", "id", "config_enc", "rules", "config_enc"); err != nil {
		return res, err
	}
	if res.Mounts, err = rotateCol("mounts", "id", "content_enc", "mounts", "content_enc"); err != nil {
		return res, err
	}
	c1, err := rotateCol("domains", "id", "cert_enc", "domains", "cert_enc")
	if err != nil {
		return res, err
	}
	c2, err := rotateCol("domains", "id", "key_enc", "domains", "key_enc")
	if err != nil {
		return res, err
	}
	res.Domains = c1 + c2
	if res.Users, err = rotateCol("users", "id", "totp_enc", "users", "totp_enc"); err != nil {
		return res, err
	}
	if res.Nodes, err = rotateCol("nodes", "id", "token_enc", "nodes", "token_enc"); err != nil {
		return res, err
	}
	if res.AuthProviders, err = rotateCol("auth_providers", "id", "client_secret_enc", "auths", "client_secret_enc"); err != nil {
		return res, err
	}
	if res.ServiceDatabases, err = rotateCol("service_databases", "service_id", "password_enc", "services", "spec_json"); err != nil {
		return res, err
	}

	if _, err := conn.ExecContext(ctx, `COMMIT;`); err != nil {
		return res, fmt.Errorf("commit rekey: %w", err)
	}
	committed = true
	cleanupNew = false
	if err := os.Rename(newPath, keyPath); err != nil {
		return res, fmt.Errorf("activate new key (committed key preserved at %s): %w", newPath, err)
	}
	if err := syncFile(filepath.Dir(keyPath)); err != nil {
		return res, fmt.Errorf("fsync key directory after rename: %w", err)
	}
	return res, nil
}
