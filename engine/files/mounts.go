package files

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"engine/core"
	"engine/crypto"
)

func (s *Sandbox) Materialize(ctx context.Context, db *core.DB, cipher *crypto.Cipher, serviceID string) ([]string, error) {
	mounts, err := db.ListMounts(ctx, serviceID)
	if err != nil {
		return nil, err
	}
	var binds []string
	for _, m := range mounts {
		if m.HostPath != "" {
			if strings.ContainsRune(m.TargetPath, ':') {
				return nil, fmt.Errorf("invalid mount target path %q", m.TargetPath)
			}
			safeHost, err := s.Contain(m.HostPath)
			if err != nil {
				return nil, fmt.Errorf("mount host_path rejected: %w", err)
			}
			m.HostPath = safeHost
		}
		if m.Kind == "file" {
			content := m.ContentPlain
			if m.Encrypted && m.ContentEnc != "" {
				pt, err := cipher.Decrypt(m.ContentEnc, crypto.AAD("mounts", "content_enc", m.ID))
				if err != nil {
					return nil, err
				}
				content = pt
			}
			if err := os.MkdirAll(filepath.Dir(m.HostPath), 0o700); err != nil {
				return nil, err
			}
			mode := parseMode(m.Mode, 0o644) & 0o777
			if m.Encrypted {
				mode = 0o600
			}
			if err := os.WriteFile(m.HostPath, []byte(content), mode); err != nil {
				return nil, err
			}
			if err := os.Chmod(m.HostPath, mode); err != nil {
				return nil, err
			}
		}
		if m.HostPath != "" && m.TargetPath != "" {
			b := m.HostPath + ":" + m.TargetPath
			if m.Readonly {
				b += ":ro"
			}
			binds = append(binds, b)
		}
	}
	return binds, nil
}
