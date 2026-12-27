package git

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path"
	"strings"

	"engine/core"
	"engine/crypto"
)

func VerifySignature(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID string, payload []byte, sigHeader string) (bool, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return false, err
	}
	cfg, err := ResolveConfig(p, cipher)
	if err != nil {
		return false, err
	}
	if cfg.WebhookSecret == "" {
		return false, errors.New("provider has no webhook secret")
	}
	got, err := hex.DecodeString(strings.TrimPrefix(strings.TrimSpace(sigHeader), "sha256="))
	if err != nil {
		return false, nil
	}
	mac := hmac.New(sha256.New, []byte(cfg.WebhookSecret))
	mac.Write(payload)
	return hmac.Equal(got, mac.Sum(nil)), nil
}

// MatchPaths reports whether empty watchPaths or any changed file matches a glob pattern (* or **).
func MatchPaths(watchPaths, changed []string) bool {
	if len(watchPaths) == 0 {
		return true
	}
	if len(changed) == 0 {
		return false
	}
	for _, f := range changed {
		cf := strings.TrimPrefix(path.Clean(strings.ReplaceAll(f, "\\", "/")), "./")
		for _, pat := range watchPaths {
			cp := strings.TrimPrefix(strings.TrimSpace(strings.ReplaceAll(pat, "\\", "/")), "./")
			if cp == "" {
				continue
			}
			if matchGlob(cp, cf) {
				return true
			}
		}
	}
	return false
}

func matchGlob(pattern, name string) bool {
	if strings.Contains(pattern, "**") {
		parts := strings.Split(pattern, "**")
		if len(parts) == 2 {
			pre, suf := parts[0], strings.TrimPrefix(parts[1], "/")
			if pre != "" && !strings.HasPrefix(name, pre) {
				return false
			}
			rest := strings.TrimPrefix(name, pre)
			if suf == "" {
				return true
			}
			if ok, _ := path.Match(suf, rest); ok {
				return true
			}
			if ok, _ := path.Match(suf, path.Base(rest)); ok {
				return true
			}
			for i := 0; i < len(rest); i++ {
				if rest[i] == '/' {
					if ok, _ := path.Match(suf, rest[i+1:]); ok {
						return true
					}
				}
			}
			return false
		}
	}
	if ok, err := path.Match(pattern, name); err == nil && ok {
		return true
	}
	return strings.HasSuffix(pattern, "/") && strings.HasPrefix(name, pattern)
}
