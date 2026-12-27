package enterprise

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"engine/core"
	"engine/crypto"
)

const (
	SettingSSO      = "enterprise_sso_policy"
	SettingRBAC     = "enterprise_rbac_policy"
	SettingBranding = "enterprise_branding"
	SettingSIEMEnc  = "enterprise_siem_enc"
	siemAAD         = "settings:enterprise_siem:config"
)

// SSOPolicy configures enterprise directory sync and strict external identity bindings.
type SSOPolicy struct {
	SAMLEnabled       bool     `json:"saml_enabled"`
	DirectorySync     bool     `json:"directory_sync"`
	AllowedDomains    []string `json:"allowed_domains"`
	EnforceEnterprise bool     `json:"enforce_enterprise"`
}

// RBACRule defines one fine-grained custom permission policy rule.
type RBACRule struct {
	Name        string   `json:"name"`
	ProjectID   string   `json:"project_id,omitempty"`
	Environment string   `json:"environment,omitempty"`
	Actions     []string `json:"actions"`
}

// RBACPolicy holds custom role-permission rules extending free default roles.
type RBACPolicy struct {
	Rules []RBACRule `json:"rules"`
}

// Branding holds white-label panel, login, and transactional email identity settings.
type Branding struct {
	PanelName   string `json:"panel_name"`
	LoginTitle  string `json:"login_title"`
	EmailSender string `json:"email_sender"`
	AccentColor string `json:"accent_color"`
}

// Quota defines per-organization hard resource limits and production approval gating.
type Quota struct {
	MaxCPUCores        float64 `json:"max_cpu_cores"`
	MaxMemoryMB        int     `json:"max_memory_mb"`
	MaxStorageGB       int     `json:"max_storage_gb"`
	MaxServices        int     `json:"max_services"`
	ProductionApproval bool    `json:"production_approval"`
}

// SIEMConfig configures an external enterprise audit/event drain (encrypted at rest).
type SIEMConfig struct {
	Enabled  bool   `json:"enabled"`
	Endpoint string `json:"endpoint"`
	Token    string `json:"token,omitempty"`
}

func loadJSONSetting[T any](ctx context.Context, db *core.DB, key string) T {
	var out T
	if db == nil {
		return out
	}
	if st, err := db.GetSetting(ctx, key); err == nil && strings.TrimSpace(st.Value) != "" {
		_ = json.Unmarshal([]byte(st.Value), &out)
	}
	return out
}

func saveJSONSetting(ctx context.Context, db *core.DB, key string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	_, err = db.SetSetting(ctx, key, string(b))
	return err
}

func LoadSSO(ctx context.Context, db *core.DB) SSOPolicy {
	return loadJSONSetting[SSOPolicy](ctx, db, SettingSSO)
}

func SaveSSO(ctx context.Context, db *core.DB, p SSOPolicy) error {
	return saveJSONSetting(ctx, db, SettingSSO, p)
}

func LoadRBAC(ctx context.Context, db *core.DB) RBACPolicy {
	return loadJSONSetting[RBACPolicy](ctx, db, SettingRBAC)
}

func SaveRBAC(ctx context.Context, db *core.DB, p RBACPolicy) error {
	return saveJSONSetting(ctx, db, SettingRBAC, p)
}

func LoadBranding(ctx context.Context, db *core.DB) Branding {
	return loadJSONSetting[Branding](ctx, db, SettingBranding)
}

func SaveBranding(ctx context.Context, db *core.DB, b Branding) error {
	return saveJSONSetting(ctx, db, SettingBranding, b)
}

func quotaKey(orgID string) string { return "enterprise_quota:" + strings.TrimSpace(orgID) }

func LoadQuota(ctx context.Context, db *core.DB, orgID string) Quota {
	return loadJSONSetting[Quota](ctx, db, quotaKey(orgID))
}

func SaveQuota(ctx context.Context, db *core.DB, orgID string, q Quota) error {
	if strings.TrimSpace(orgID) == "" {
		return errors.New("organization identifier is required")
	}
	if q.MaxCPUCores < 0 || q.MaxMemoryMB < 0 || q.MaxStorageGB < 0 || q.MaxServices < 0 {
		return errors.New("quota limits must be non-negative")
	}
	return saveJSONSetting(ctx, db, quotaKey(orgID), q)
}

func SaveSIEM(ctx context.Context, db *core.DB, cipher *crypto.Cipher, cfg SIEMConfig) error {
	if cipher == nil {
		return errors.New("cipher unavailable")
	}
	if cfg.Enabled {
		if err := crypto.CheckURL(ctx, cfg.Endpoint, false); err != nil {
			return err
		}
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	enc, err := cipher.Encrypt(string(b), siemAAD)
	if err != nil {
		return err
	}
	_, err = db.SQL().ExecContext(ctx, `
		INSERT INTO settings (key, value, secret, updated_at) VALUES (?, ?, 1, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, secret = 1, updated_at = excluded.updated_at`,
		SettingSIEMEnc, enc, core.NowUTC())
	return err
}

func LoadSIEMMasked(ctx context.Context, db *core.DB, cipher *crypto.Cipher) map[string]any {
	if db == nil {
		return map[string]any{"configured": false, "enabled": false}
	}
	st, err := db.GetSetting(ctx, SettingSIEMEnc)
	if err != nil || strings.TrimSpace(st.Value) == "" {
		return map[string]any{"configured": false, "enabled": false}
	}
	out := map[string]any{"configured": true, "enabled": false}
	if cipher != nil {
		if pt, dErr := cipher.Decrypt(st.Value, siemAAD); dErr == nil {
			var cfg SIEMConfig
			if json.Unmarshal([]byte(pt), &cfg) == nil {
				out["enabled"] = cfg.Enabled
				out["has_token"] = cfg.Token != ""
			}
		}
	}
	return out
}
