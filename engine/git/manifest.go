package git

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"golang.org/x/crypto/ssh"

	"engine/core"
	"engine/crypto"
)

// ProviderConfig holds the JSON config stored inside providers.config_enc / config_plain for kind='git'.
type ProviderConfig struct {
	BaseURL       string `json:"base_url,omitempty"`
	AppID         string `json:"app_id,omitempty"`
	InstallID     string `json:"installation_id,omitempty"`
	Username      string `json:"username,omitempty"`
	Secret        string `json:"secret,omitempty"`
	WebhookSecret string `json:"webhook_secret,omitempty"`
	SSHPublicKey  string `json:"ssh_public_key,omitempty"`
	SSHPrivateKey string `json:"ssh_private_key,omitempty"`
}

func ResolveConfig(p *core.Provider, cipher *crypto.Cipher) (ProviderConfig, error) {
	raw := p.ConfigPlain
	if p.Encrypted && p.ConfigEnc != "" {
		pt, err := cipher.Decrypt(p.ConfigEnc, crypto.AAD("providers", "config_enc", p.ID))
		if err != nil {
			return ProviderConfig{}, err
		}
		raw = pt
	}
	var cfg ProviderConfig
	if strings.TrimSpace(raw) != "" {
		if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
			return ProviderConfig{}, err
		}
	}
	return cfg, nil
}

func SaveConfig(p *core.Provider, cfg ProviderConfig, cipher *crypto.Cipher) error {
	b, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	if p.Encrypted {
		enc, err := cipher.Encrypt(string(b), crypto.AAD("providers", "config_enc", p.ID))
		if err != nil {
			return err
		}
		p.ConfigEnc, p.ConfigPlain = enc, ""
	} else {
		p.ConfigPlain, p.ConfigEnc = string(b), ""
	}
	return nil
}

func GenerateSSHKey() (pub, privPEM string, err error) {
	kpub, kpriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", "", err
	}
	sp, err := ssh.NewPublicKey(kpub)
	if err != nil {
		return "", "", err
	}
	pkcs8, err := x509.MarshalPKCS8PrivateKey(kpriv)
	if err != nil {
		return "", "", err
	}
	pemBytes := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: pkcs8})
	return strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sp))) + " lightr-deploy-key", string(pemBytes), nil
}

func BuildManifest(ctx context.Context, db *core.DB, cipher *crypto.Cipher, apiHost, name, org string) (string, map[string]any, error) {
	id, err := crypto.NewID()
	if err != nil {
		return "", nil, err
	}
	if strings.TrimSpace(name) == "" {
		name = "lightr-" + id[:6]
	}
	whSecret, _ := crypto.NewToken()
	p := &core.Provider{ID: id, Kind: "git", Driver: "github_app", Name: name, Encrypted: true, Enabled: true}
	if err := SaveConfig(p, ProviderConfig{BaseURL: "https://github.com", WebhookSecret: whSecret}, cipher); err != nil {
		return "", nil, err
	}
	if err := db.CreateProvider(ctx, p); err != nil {
		return "", nil, err
	}
	base := "https://" + apiHost
	manifest := map[string]any{
		"name": name, "url": base,
		"hook_attributes":     map[string]any{"url": base + "/v1/webhooks/git/" + id, "active": true},
		"redirect_url":        base + "/v1/git/github/callback?provider_id=" + id,
		"public":              false,
		"default_events":      []string{"push", "pull_request"},
		"default_permissions": map[string]string{"contents": "read", "metadata": "read", "pull_requests": "read"},
	}
	if org != "" {
		manifest["organization"] = org
	}
	return id, manifest, nil
}

func CompleteCallback(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, code string) (*core.Provider, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cli := &http.Client{Timeout: 15 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("https://api.github.com/app-manifests/%s/conversions", url.PathEscape(code)), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := cli.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("github conversion %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}
	var conv struct {
		ID            int64  `json:"id"`
		Name          string `json:"name"`
		PEM           string `json:"pem"`
		WebhookSecret string `json:"webhook_secret"`
	}
	if err := json.Unmarshal(body, &conv); err != nil {
		return nil, err
	}
	if conv.Name != "" {
		p.Name = conv.Name
	}
	cfg, _ := ResolveConfig(p, cipher)
	cfg.AppID = fmt.Sprintf("%d", conv.ID)
	if conv.PEM != "" {
		cfg.Secret = conv.PEM
	}
	if conv.WebhookSecret != "" {
		cfg.WebhookSecret = conv.WebhookSecret
	}
	p.Encrypted = true
	if err := SaveConfig(p, cfg, cipher); err != nil {
		return nil, err
	}
	if err := db.UpdateProvider(ctx, p); err != nil {
		return nil, err
	}
	return p, nil
}
