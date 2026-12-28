package config

import (
	"bytes"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"gopkg.in/yaml.v3"
)

var validHostRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)*[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

const (
	DefaultConfigPath     = "/etc/lightr/config.yaml"
	DefaultDataDir        = "/var/lib/lightr"
	DefaultKeyPath        = "/etc/lightr/master.key"
	DefaultAPIAddr        = "127.0.0.1:9090"
	DefaultPanelAddr      = "127.0.0.1:3000"
	DefaultInternalSocket = "/run/lightr/internal.sock"
	DefaultCaddyAdminURL  = "http://127.0.0.1:2019"
)

// Config holds runtime configuration for lightr.
type Config struct {
	Hostname       string `yaml:"hostname"`
	ACMEEmail      string `yaml:"acme_email"`
	UIOrigin       string `yaml:"ui_origin"`
	DataDir        string `yaml:"data_dir"`
	KeyPath        string `yaml:"key_path"`
	APIAddr        string `yaml:"api_addr"`
	PanelAddr      string `yaml:"panel_addr,omitempty"`
	PanelDir       string `yaml:"panel_dir,omitempty"`
	InternalSocket string `yaml:"internal_socket,omitempty"`
	CaddyAdminURL  string `yaml:"caddy_admin_url"`
	ReleaseBaseURL string `yaml:"release_base_url,omitempty"`
	Mode           string `yaml:"mode,omitempty"` // hub | worker
	PublicIPv4     string `yaml:"public_ipv4,omitempty"`
	PublicIPv6     string `yaml:"public_ipv6,omitempty"`
}

func (c *Config) NeedsHostnameSetup() bool {
	return strings.TrimSpace(c.Hostname) == ""
}

func (c *Config) ApplyDefaults() {
	c.Hostname = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(c.Hostname)), ".")
	c.ACMEEmail = strings.TrimSpace(c.ACMEEmail)
	c.UIOrigin = strings.TrimRight(strings.TrimSpace(c.UIOrigin), "/")
	if c.Hostname != "" && c.Hostname != "localhost" && c.Hostname != "127.0.0.1" {
		lowUI := strings.ToLower(c.UIOrigin)
		if lowUI == "" || strings.Contains(lowUI, "://127.0.0.1") || strings.Contains(lowUI, "://localhost") {
			c.UIOrigin = "https://" + c.Hostname
		}
	}
	c.CaddyAdminURL = strings.TrimRight(strings.TrimSpace(c.CaddyAdminURL), "/")
	if strings.TrimSpace(c.DataDir) == "" {
		c.DataDir = DefaultDataDir
	}
	if strings.TrimSpace(c.KeyPath) == "" {
		c.KeyPath = DefaultKeyPath
	}
	if strings.TrimSpace(c.APIAddr) == "" {
		c.APIAddr = DefaultAPIAddr
	}
	if strings.TrimSpace(c.PanelAddr) == "" {
		c.PanelAddr = DefaultPanelAddr
	}
	if strings.TrimSpace(c.InternalSocket) == "" {
		c.InternalSocket = DefaultInternalSocket
	}
	c.ReleaseBaseURL = strings.TrimRight(strings.TrimSpace(c.ReleaseBaseURL), "/")
	if c.CaddyAdminURL == "" {
		c.CaddyAdminURL = DefaultCaddyAdminURL
	}
	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode == "" {
		c.Mode = "hub"
	}
}

func (c *Config) Validate() error {
	if c.Hostname == "" {
		return errors.New("config: hostname is required")
	}
	if strings.ContainsAny(c.Hostname, " \t\r\n/:*") || !validHostRe.MatchString(c.Hostname) {
		return fmt.Errorf("config: hostname %q must be a valid DNS name", c.Hostname)
	}
	if c.ACMEEmail == "" || !strings.Contains(c.ACMEEmail, "@") || strings.ContainsAny(c.ACMEEmail, " \t\r\n") {
		return errors.New("config: a valid acme_email is required")
	}
	if c.Mode != "hub" && c.Mode != "worker" {
		return fmt.Errorf("config: mode %q must be hub or worker", c.Mode)
	}
	if c.APIAddr != "" {
		if _, _, err := net.SplitHostPort(c.APIAddr); err != nil {
			return fmt.Errorf("config: api_addr %q must be host:port", c.APIAddr)
		}
	}
	if c.CaddyAdminURL != "" {
		cu, err := url.Parse(c.CaddyAdminURL)
		if err != nil || (cu.Scheme != "http" && cu.Scheme != "https") || cu.Host == "" || cu.User != nil {
			return fmt.Errorf("config: caddy_admin_url %q is invalid", c.CaddyAdminURL)
		}
		ch := strings.ToLower(cu.Hostname())
		if ch != "localhost" {
			ip := net.ParseIP(cu.Hostname())
			if ip == nil || !ip.IsLoopback() {
				return fmt.Errorf("config: caddy_admin_url %q must target loopback only", c.CaddyAdminURL)
			}
		}
	}
	if c.PublicIPv4 != "" {
		ip := net.ParseIP(c.PublicIPv4)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("config: public_ipv4 %q is invalid", c.PublicIPv4)
		}
	}
	if c.PublicIPv6 != "" {
		ip := net.ParseIP(c.PublicIPv6)
		if ip == nil || ip.To4() != nil {
			return fmt.Errorf("config: public_ipv6 %q is invalid", c.PublicIPv6)
		}
	}
	if c.UIOrigin != "" {
		u, err := url.Parse(c.UIOrigin)
		if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" || u.User != nil {
			return fmt.Errorf("config: ui_origin %q must be a valid http(s) origin without credentials", c.UIOrigin)
		}
		if (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("config: ui_origin %q must not contain path, query, or fragment", c.UIOrigin)
		}
	}
	if !filepath.IsAbs(c.DataDir) || !filepath.IsAbs(c.KeyPath) {
		return errors.New("config: data_dir and key_path must be absolute paths")
	}
	return nil
}

func (c *Config) DBPath() string      { return filepath.Join(c.DataDir, "state.db") }
func (c *Config) BuildsDir() string   { return filepath.Join(c.DataDir, "builds") }
func (c *Config) LogsDir() string     { return filepath.Join(c.DataDir, "logs") }
func (c *Config) VolumesDir() string  { return filepath.Join(c.DataDir, "volumes") }
func (c *Config) MountsDir() string   { return filepath.Join(c.DataDir, "mounts") }
func (c *Config) BackupsDir() string  { return filepath.Join(c.DataDir, "backups") }

func (c *Config) EnsureDirs() error {
	for _, dir := range []string{c.DataDir, c.BuildsDir(), c.LogsDir(), c.VolumesDir(), c.MountsDir(), c.BackupsDir()} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return fmt.Errorf("create dir %q: %w", dir, err)
		}
	}
	return nil
}

func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

// LoadForServe loads config.yaml allowing an empty hostname during first-run appliance setup.
func LoadForServe(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&cfg); err != nil {
		return nil, fmt.Errorf("parse config %q: %w", path, err)
	}
	cfg.ApplyDefaults()
	if cfg.NeedsHostnameSetup() {
		return &cfg, nil
	}
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	return &cfg, nil
}

func Save(path string, cfg *Config) error {
	cp := *cfg
	cp.ApplyDefaults()
	if err := cp.Validate(); err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	out, err := yaml.Marshal(&cp)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(out); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}
