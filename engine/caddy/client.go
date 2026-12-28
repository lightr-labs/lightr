package caddy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"engine/config"
	"engine/core"
	"engine/crypto"
)

type Client struct {
	mu        sync.Mutex
	adminURL  string
	cfg       *config.Config
	db        *core.DB
	cipher    *crypto.Cipher
	accessLog string
	http      *http.Client
}

func defaultAccessLogPath(cfg *config.Config) string {
	// Prefer Caddy's own writable log directory on Linux so unprivileged caddy user
	// never hits permission denied against lightr's mode-0700 /var/lib/lightr/logs.
	if info, err := os.Stat("/var/log/caddy"); err == nil && info.IsDir() {
		return "/var/log/caddy/lightr-access.log"
	}
	return filepath.Join(cfg.LogsDir(), "caddy-access.log")
}

func NewClient(cfg *config.Config, db *core.DB, cipher *crypto.Cipher) *Client {
	u := strings.TrimRight(cfg.CaddyAdminURL, "/")
	if u == "" {
		u = config.DefaultCaddyAdminURL
	}
	return &Client{
		adminURL:  u,
		cfg:       cfg,
		db:        db,
		cipher:    cipher,
		accessLog: defaultAccessLogPath(cfg),
		http:      &http.Client{Timeout: 10 * time.Second},
	}
}

func (c *Client) AccessLogPath() string { return c.accessLog }

func (c *Client) HasRateLimit(ctx context.Context) bool {
	out, err := exec.CommandContext(ctx, "caddy", "list-modules").Output()
	return err == nil && strings.Contains(string(out), "http.handlers.rate_limit")
}

func (c *Client) HasCloudflareDNS(ctx context.Context) bool {
	out, err := exec.CommandContext(ctx, "caddy", "list-modules").Output()
	return err == nil && strings.Contains(string(out), "dns.providers.cloudflare")
}

func (c *Client) Status(ctx context.Context) (bool, string) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.adminURL+"/config/", nil)
	if err != nil {
		return false, err.Error()
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err.Error()
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return true, "ok"
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
	return false, fmt.Sprintf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
}

func (c *Client) GetConfig(ctx context.Context) (json.RawMessage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.adminURL+"/config/", nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("caddy GET /config/ %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	return json.RawMessage(b), nil
}
