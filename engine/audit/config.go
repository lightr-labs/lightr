package audit

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"engine/core"
	"engine/crypto"
)

const (
	SettingEnabled    = "ai_enabled"
	SettingProvider   = "ai_provider"
	SettingEndpoint   = "ai_endpoint"
	SettingModel      = "ai_model"
	SettingAllowLocal = "ai_allow_local"
	SettingAPIKeyEnc  = "ai_api_key_enc"
)

// Config holds the decrypted runtime BYOK AI provider configuration (platform-level only).
type Config struct {
	Enabled    bool   `json:"enabled"`
	Provider   string `json:"provider"` // openai | anthropic | gemini | custom
	Endpoint   string `json:"endpoint"`
	Model      string `json:"model"`
	AllowLocal bool   `json:"allow_local"`
	APIKey     string `json:"-"`
}

// ConfigView is the strict masked DTO returned by GET /v1/security/ai (zero secrets ever exposed).
type ConfigView struct {
	Enabled      bool   `json:"enabled"`
	Provider     string `json:"provider"`
	Endpoint     string `json:"endpoint"`
	Model        string `json:"model"`
	AllowLocal   bool   `json:"allow_local"`
	HasAPIKey    bool   `json:"has_api_key"`
	APIKeyMasked string `json:"api_key_masked,omitempty"`
}

func (c Config) View() ConfigView {
	v := ConfigView{
		Enabled:    c.Enabled,
		Provider:   c.Provider,
		Endpoint:   c.Endpoint,
		Model:      c.Model,
		AllowLocal: c.AllowLocal,
		HasAPIKey:  c.APIKey != "",
	}
	if v.HasAPIKey {
		v.APIKeyMasked = "••••••••"
	}
	return v
}

func DefaultEndpoint(provider string) string {
	switch strings.ToLower(strings.TrimSpace(provider)) {
	case "openai":
		return "https://api.openai.com/v1"
	case "anthropic":
		return "https://api.anthropic.com/v1"
	case "gemini":
		return "https://generativelanguage.googleapis.com/v1beta/openai"
	default:
		return ""
	}
}

func LoadConfig(ctx context.Context, db *core.DB, cipher *crypto.Cipher) (Config, error) {
	var cfg Config
	if db == nil {
		return cfg, nil
	}
	get := func(k string) string {
		if s, err := db.GetSetting(ctx, k); err == nil {
			return strings.TrimSpace(s.Value)
		}
		return ""
	}
	cfg.Enabled = strings.EqualFold(get(SettingEnabled), "true")
	cfg.Provider = strings.ToLower(get(SettingProvider))
	cfg.Endpoint = strings.TrimRight(get(SettingEndpoint), "/")
	cfg.Model = get(SettingModel)
	cfg.AllowLocal = strings.EqualFold(get(SettingAllowLocal), "true")
	if enc := get(SettingAPIKeyEnc); enc != "" && cipher != nil {
		pt, err := cipher.Decrypt(enc, crypto.AAD("settings", "value", SettingAPIKeyEnc))
		if err != nil {
			return cfg, fmt.Errorf("decrypt ai api key: %w", err)
		}
		cfg.APIKey = pt
	}
	return cfg, nil
}

func SaveConfig(ctx context.Context, db *core.DB, cipher *crypto.Cipher, cfg Config, replaceKey bool) (ConfigView, error) {
	prov := strings.ToLower(strings.TrimSpace(cfg.Provider))
	switch prov {
	case "openai", "anthropic", "gemini", "custom":
	default:
		return ConfigView{}, fmt.Errorf("provider must be openai, anthropic, gemini, or custom")
	}
	ep := strings.TrimRight(strings.TrimSpace(cfg.Endpoint), "/")
	if ep == "" {
		ep = DefaultEndpoint(prov)
	}
	if ep == "" {
		return ConfigView{}, errors.New("endpoint is required for custom AI provider")
	}
	// SSRF validation; explicit allow_local opt-in permitted strictly by platform owners.
	if err := crypto.CheckURL(ctx, ep, cfg.AllowLocal); err != nil {
		return ConfigView{}, fmt.Errorf("invalid AI endpoint: %w", err)
	}
	model := strings.TrimSpace(cfg.Model)
	if model == "" {
		return ConfigView{}, errors.New("model is required")
	}
	var existingKey string
	if st, err := db.GetSetting(ctx, SettingAPIKeyEnc); err == nil && st.Value != "" {
		existingKey = st.Value
	}
	if replaceKey && strings.TrimSpace(cfg.APIKey) != "" {
		if cipher == nil {
			return ConfigView{}, errors.New("encryption cipher unavailable")
		}
		enc, err := cipher.Encrypt(strings.TrimSpace(cfg.APIKey), crypto.AAD("settings", "value", SettingAPIKeyEnc))
		if err != nil {
			return ConfigView{}, err
		}
		existingKey = enc
		if _, err := db.SetSetting(ctx, SettingAPIKeyEnc, enc); err != nil {
			return ConfigView{}, err
		}
	}
	if cfg.Enabled && existingKey == "" && !cfg.AllowLocal {
		return ConfigView{}, errors.New("api_key is required to enable a cloud AI provider")
	}
	enStr := "false"
	if cfg.Enabled {
		enStr = "true"
	}
	alStr := "false"
	if cfg.AllowLocal {
		alStr = "true"
	}
	for k, v := range map[string]string{
		SettingEnabled:    enStr,
		SettingProvider:   prov,
		SettingEndpoint:   ep,
		SettingModel:      model,
		SettingAllowLocal: alStr,
	} {
		if _, err := db.SetSetting(ctx, k, v); err != nil {
			return ConfigView{}, err
		}
	}
	return ConfigView{
		Enabled:      cfg.Enabled,
		Provider:     prov,
		Endpoint:     ep,
		Model:        model,
		AllowLocal:   cfg.AllowLocal,
		HasAPIKey:    existingKey != "",
		APIKeyMasked: maskIf(existingKey != ""),
	}, nil
}

func DeleteConfig(ctx context.Context, db *core.DB) error {
	for _, k := range []string{SettingEnabled, SettingProvider, SettingEndpoint, SettingModel, SettingAllowLocal, SettingAPIKeyEnc} {
		_ = db.DeleteSetting(ctx, k)
	}
	return nil
}

func maskIf(ok bool) string {
	if ok {
		return "••••••••"
	}
	return ""
}
