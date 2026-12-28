package main

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/alecthomas/kong"
	systemd "github.com/coreos/go-systemd/v22/daemon"

	"engine/api"
	"engine/auth"
	"engine/build"
	"engine/caddy"
	"engine/cluster"
	"engine/config"
	"engine/core"
	"engine/cron"
	"engine/crypto"
	"engine/dns"
	"engine/docker"
	"engine/email"
	"engine/files"
	"engine/jobs"
	"engine/migrate"
	"engine/monitor"
	"engine/notify"
	"engine/router"
	"engine/shield"
	"engine/supervisor"
	"engine/system"
)

var (
	Version = "0.0.0-dev"
	Commit  = "unknown"
	Channel = "dev"
)

type CLI struct {
	Init       InitCmd       `cmd:"" help:"Initialize lightr config, master key, state.db, and root API key."`
	Serve      ServeCmd      `cmd:"" help:"Run the lightr backend engine."`
	TokenReset TokenResetCmd `cmd:"" name:"token-reset" help:"Rotate the root admin API key."`
	Rekey         RekeyCmd         `cmd:"" help:"Atomically rotate the AES-256-GCM master key."`
	Doctor        DoctorCmd        `cmd:"" help:"Run self-diagnostic health checks."`
	ResetPassword ResetPasswordCmd `cmd:"" name:"reset-password" help:"Reset a user's password and clear TOTP locally."`
	BridgeReset   BridgeResetCmd   `cmd:"" name:"bridge-reset" help:"Rotate the Frontend Bridge Secret safely."`
	LoginURL      LoginURLCmd      `cmd:"" name:"login-url" help:"Generate a single-use 10-minute passwordless login URL."`
	Migrate       MigrateCmd       `cmd:"" help:"Export instance snapshot and start a temporary pinned-TLS migration listener."`
	Shield        ShieldCmd        `cmd:"" help:"Emergency console inspection and recovery for host firewall and bans."`
	ReleaseSign   ReleaseSignCmd   `cmd:"" name:"release-sign" help:"Sign a release binary and emit a signed paired release manifest."`
	Version       VersionCmd       `cmd:"" help:"Print version."`
}

type InitCmd struct {
	Host         string `name:"host" required:""`
	Email        string `name:"email" required:""`
	UIOrigin     string `name:"ui-origin" optional:""`
	Mode         string `name:"mode" default:"hub" enum:"hub,worker"`
	Config       string `name:"config" default:"/etc/lightr/config.yaml"`
	DataDir      string `name:"data-dir" default:"/var/lib/lightr"`
	SkipDNSCheck bool   `name:"skip-dns-check"`
}

type ServeCmd struct {
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type TokenResetCmd struct {
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type RekeyCmd struct {
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type DoctorCmd struct {
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type ResetPasswordCmd struct {
	Email         string `name:"email" required:""`
	PasswordStdin bool   `name:"password-stdin" help:"Read new password from standard input (never pass secrets as flags)."`
	Config        string `name:"config" default:"/etc/lightr/config.yaml"`
}

type BridgeResetCmd struct {
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type LoginURLCmd struct {
	Email  string `name:"email" optional:""`
	Config string `name:"config" default:"/etc/lightr/config.yaml"`
}

type MigrateCmd struct {
	Bind   string        `name:"bind" default:"0.0.0.0"`
	Port   int           `name:"port" default:"0"`
	TTL    time.Duration `name:"ttl" default:"15m"`
	Config string        `name:"config" default:"/etc/lightr/config.yaml"`
}

type ShieldCmd struct {
	Action  string `arg:"" enum:"status,unban,unlock,reset"`
	IP      string `name:"ip" optional:""`
	Account string `name:"account" optional:""`
	Config  string `name:"config" default:"/etc/lightr/config.yaml"`
}

type ReleaseSignCmd struct {
	PrivKeyEnv       string `name:"priv-key-env" default:"LIGHTR_RELEASE_SIGNING_KEY"`
	Channel          string `name:"channel" default:"light" enum:"light,test,beta,rc"`
	BackendVersion   string `name:"backend-version" required:""`
	Commit           string `name:"commit" optional:""`
	ProtocolRevision string `name:"protocol-revision" default:"1"`
	FrontendRelease  string `name:"frontend-release" required:""`
	Artifact         string `name:"artifact" required:""`
	ArtifactURL      string `name:"artifact-url" required:""`
	OutSig           string `name:"out-sig" required:""`
	OutManifest      string `name:"out-manifest" required:""`
	Changelog        string `name:"changelog" optional:""`
	OutNotes         string `name:"out-notes" optional:""`
}

type VersionCmd struct{}

func main() {
	slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelInfo})))
	var cli CLI
	ctx := kong.Parse(&cli, kong.Name("lightr"), kong.Description("lightr deployment engine"), kong.UsageOnError())
	if err := ctx.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func (c *VersionCmd) Run() error { fmt.Println(Version); return nil }

func (c *InitCmd) Run() error {
	keyPath := config.DefaultKeyPath
	if c.Config != config.DefaultConfigPath {
		keyPath = filepath.Join(filepath.Dir(c.Config), "master.key")
	}
	cfg := &config.Config{Hostname: c.Host, ACMEEmail: c.Email, UIOrigin: c.UIOrigin, Mode: c.Mode, DataDir: c.DataDir, KeyPath: keyPath}
	cfg.ApplyDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if !c.SkipDNSCheck {
		if ips, err := net.LookupIP(cfg.Hostname); err != nil || len(ips) == 0 {
			return fmt.Errorf("DNS check failed for %q: %w", cfg.Hostname, err)
		}
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	if _, err := os.Stat(cfg.KeyPath); os.IsNotExist(err) {
		if _, err := crypto.GenerateKeyFile(cfg.KeyPath); err != nil {
			return err
		}
	} else if err != nil {
		return err
	} else if _, err := crypto.LoadCipher(cfg.KeyPath); err != nil {
		return err
	}
	if err := config.Save(c.Config, cfg); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	_, _ = db.SetSetting(ctx, "hostname", cfg.Hostname)
	_, _ = db.SetSetting(ctx, "ui_origin", cfg.UIOrigin)
	keys, _ := db.ListKeys(ctx)
	var raw string
	if len(keys) == 0 {
		raw, err = newRootKey(ctx, db)
		if err != nil {
			return err
		}
	}
	var bridgeSecret string
	if _, err := db.GetSetting(ctx, auth.SettingBridgeHash); err != nil {
		bridgeSecret, err = auth.RotateBridgeSecret(ctx, db)
		if err != nil {
			return err
		}
	}
	fmt.Printf("lightr initialized.\nConfig:       %s\nState DB:     %s\nBackend URL:  https://%s\nFrontend URL: %s\n", c.Config, cfg.DBPath(), cfg.Hostname, cfg.UIOrigin)
	if bridgeSecret != "" {
		fmt.Printf("\nBridge Secret (shown ONCE — pair with Frontend):\n%s\n", bridgeSecret)
	}
	if raw != "" {
		fmt.Printf("\nRoot API Key (shown ONCE):\n%s\n", raw)
	}
	return nil
}

func (c *BridgeResetCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	raw, err := auth.RotateBridgeSecret(ctx, db)
	if err != nil {
		return err
	}
	fmt.Printf("Bridge Secret rotated (shown ONCE):\n%s\n", raw)
	return nil
}

func (c *LoginURLCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	var uid string
	if c.Email != "" {
		if u, err := db.GetUserByEmail(ctx, c.Email); err == nil {
			uid = u.ID
			_, _ = shield.ClearAccountLockoutDirect(ctx, db, u.Email)
			if u.Username != "" {
				_, _ = shield.ClearAccountLockoutDirect(ctx, db, u.Username)
			}
		}
	}
	ui := cfg.UIOrigin
	if st, err := db.GetSetting(ctx, "ui_origin"); err == nil && st.Value != "" {
		ui = st.Value
	}
	tok, loginURL, err := auth.IssueLoginToken(ctx, db, ui, uid, c.Email, "cli", 10*time.Minute)
	if err != nil {
		return err
	}
	if loginURL != "" {
		fmt.Printf("Single-use Login URL (expires in 10 minutes):\n%s\n", loginURL)
	} else {
		fmt.Printf("Single-use Login Token (expires in 10 minutes):\n%s\n", tok)
	}
	return nil
}

func (c *MigrateCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	tmp, err := os.CreateTemp("", "mig-bundle-*")
	if err != nil {
		return err
	}
	bundlePath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(bundlePath)
	meta, err := migrate.ExportBundle(ctx, db, cfg.DataDir, cfg.KeyPath, c.Config, bundlePath, Version)
	if err != nil {
		return err
	}
	srv, key, err := migrate.StartServer(migrate.ServerOpts{
		BindIP:     c.Bind,
		Port:       c.Port,
		TTL:        c.TTL,
		BundlePath: bundlePath,
		Meta:       meta,
	})
	if err != nil {
		return err
	}
	defer srv.Close()
	fmt.Printf("Migration listener active (expires in %s).\nMigration Key (shown ONCE):\n%s\n", c.TTL, key)
	select {
	case <-srv.Done():
		fmt.Println("Migration listener closed.")
	case <-ctx.Done():
		srv.Close()
	}
	return nil
}

func (c *ShieldCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	switch c.Action {
	case "status":
		pol := shield.LoadPolicy(ctx, db)
		out, _ := json.MarshalIndent(pol, "", "  ")
		fmt.Println(string(out))
	case "unban":
		if strings.TrimSpace(c.IP) == "" {
			return fmt.Errorf("ip is required for unban")
		}
		pol := shield.LoadPolicy(ctx, db)
		kept := make([]shield.ListEntry, 0, len(pol.Denylist))
		for _, e := range pol.Denylist {
			if strings.TrimSpace(e.Value) != strings.TrimSpace(c.IP) {
				kept = append(kept, e)
			}
		}
		pol.Denylist = kept
		if _, err := shield.SavePolicy(ctx, db, pol); err != nil {
			return err
		}
		g := shield.NewGuard(db, nil, shield.LoadProtectionPolicy(ctx, db), nil)
		_ = g.UnbanSource(strings.TrimSpace(c.IP))
		fmt.Printf("Removed %s from denylist and active bans.\n", strings.TrimSpace(c.IP))
	case "unlock":
		if strings.TrimSpace(c.Account) == "" {
			return fmt.Errorf("account is required for unlock")
		}
		if _, err := shield.ClearAccountLockoutDirect(ctx, db, c.Account); err != nil {
			return err
		}
		fmt.Printf("Cleared account lockout for %s.\n", strings.TrimSpace(c.Account))
	case "reset":
		def := shield.DefaultPolicy()
		if _, err := shield.SavePolicy(ctx, db, def); err != nil {
			return err
		}
		fmt.Println("Firewall policy reset to safe defaults.")
	}
	return nil
}

func (c *ReleaseSignCmd) Run() error {
	rawKey := strings.TrimSpace(os.Getenv(c.PrivKeyEnv))
	if rawKey == "" {
		return fmt.Errorf("signing key environment variable %s is empty", c.PrivKeyEnv)
	}
	keyBytes, err := hex.DecodeString(rawKey)
	if err != nil {
		return fmt.Errorf("invalid hex signing key: %w", err)
	}
	var priv ed25519.PrivateKey
	switch len(keyBytes) {
	case ed25519.SeedSize:
		priv = ed25519.NewKeyFromSeed(keyBytes)
	case ed25519.PrivateKeySize:
		priv = ed25519.PrivateKey(keyBytes)
	default:
		return fmt.Errorf("invalid signing key length: got %d", len(keyBytes))
	}
	data, err := os.ReadFile(c.Artifact)
	if err != nil {
		return err
	}
	shaBytes := sha256.Sum256(data)
	shaHex := hex.EncodeToString(shaBytes[:])
	sig := ed25519.Sign(priv, data)
	if err := os.WriteFile(c.OutSig, sig, 0o644); err != nil {
		return err
	}
	m := system.PairedManifest{
		Channel:           strings.ToLower(strings.TrimSpace(c.Channel)),
		Version:           strings.TrimSpace(c.BackendVersion),
		BackendVersion:    strings.TrimSpace(c.BackendVersion),
		Commit:            strings.TrimSpace(c.Commit),
		ProtocolRevision:  strings.TrimSpace(c.ProtocolRevision),
		FrontendRelease:   strings.TrimSpace(c.FrontendRelease),
		ArtifactURL:       strings.TrimSpace(c.ArtifactURL),
		ArtifactSHA256:    shaHex,
		ArtifactSignature: hex.EncodeToString(sig),
		PublishedAt:       core.NowUTC(),
	}
	if strings.TrimSpace(c.Changelog) != "" {
		rawCL, err := os.ReadFile(c.Changelog)
		if err != nil {
			return fmt.Errorf("read changelog: %w", err)
		}
		notes, err := system.ExtractReleaseNotes(string(rawCL), c.BackendVersion)
		if err != nil {
			return err
		}
		m.Notes = &notes
		if strings.TrimSpace(c.OutNotes) != "" {
			if err := os.WriteFile(c.OutNotes, []byte(notes.RawMarkdown+"\n"), 0o644); err != nil {
				return err
			}
		}
	}
	if err := system.SignManifest(priv, &m); err != nil {
		return err
	}
	out, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(c.OutManifest, append(out, '\n'), 0o644)
}

func (c *TokenResetCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	if keys, err := db.ListKeys(ctx); err == nil {
		for _, k := range keys {
			if k.Scope == "admin" && k.Name == "root" {
				_ = db.DeleteKey(ctx, k.ID)
			}
		}
	}
	raw, err := newRootKey(ctx, db)
	if err != nil {
		return err
	}
	fmt.Printf("Root API key rotated:\n%s\n", raw)
	return nil
}

func (c *RekeyCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	res, err := crypto.Rekey(ctx, db.SQL(), cfg.KeyPath)
	if err != nil {
		return err
	}
	out, _ := json.MarshalIndent(res, "", "  ")
	fmt.Printf("Master key rotated cleanly.\nBackup saved: %s.bak\n%s\n", cfg.KeyPath, string(out))
	return nil
}

func (c *ResetPasswordCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	var pw string
	var generated bool
	if c.PasswordStdin {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && len(line) == 0 {
			return fmt.Errorf("read password from stdin: %w", err)
		}
		pw = strings.TrimRight(line, "\r\n")
		if len(pw) < 12 {
			return fmt.Errorf("password must be at least 12 characters")
		}
	} else {
		tok, err := crypto.NewToken()
		if err != nil {
			return err
		}
		pw = tok[:20]
		generated = true
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	u, err := db.GetUserByEmail(ctx, c.Email)
	if err != nil {
		return err
	}
	u.PasswordHash, u.TOTPEnc, u.TOTPEnabled, u.TOTPLastStep = hash, "", false, 0
	if err := db.UpdateUser(ctx, u); err != nil {
		return err
	}
	if err := db.ReplaceRecoveryCodes(ctx, u.ID, nil); err != nil {
		return err
	}
	if err := db.DeleteUserSessionsExcept(ctx, u.ID, ""); err != nil {
		return err
	}
	_, _ = shield.ClearAccountLockoutDirect(ctx, db, u.Email)
	if u.Username != "" {
		_, _ = shield.ClearAccountLockoutDirect(ctx, db, u.Username)
	}
	if generated {
		fmt.Printf("Password reset and TOTP cleared for %s.\nNew temporary password (shown ONCE):\n%s\n", u.Email, pw)
	} else {
		fmt.Printf("Password reset and TOTP cleared for %s.\n", u.Email)
	}
	return nil
}

func (c *DoctorCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()
	dkr, _ := docker.NewClient()
	if dkr != nil {
		defer dkr.Close()
	}
	cipher, err := crypto.LoadCipher(cfg.KeyPath)
	if err != nil {
		return fmt.Errorf("load master key: %w", err)
	}
	cad := caddy.NewClient(cfg, db, cipher)
	rep := system.Doctor(ctx, cfg, db, dkr, cad)
	out, _ := json.MarshalIndent(rep, "", "  ")
	fmt.Println(string(out))
	if !rep.Healthy {
		return fmt.Errorf("doctor reported failing checks")
	}
	return nil
}

func (c *ServeCmd) Run() error {
	cfg, err := config.LoadForServe(c.Config)
	if err != nil {
		return err
	}
	if err := cfg.EnsureDirs(); err != nil {
		return err
	}
	cipher, err := crypto.LoadCipher(cfg.KeyPath)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	db, err := core.Open(ctx, cfg.DBPath())
	if err != nil {
		return err
	}
	defer db.Close()

	runner, err := jobs.NewRunner(db, cfg.LogsDir())
	if err != nil {
		return err
	}
	_, _ = runner.Recover(ctx)

	notif := notify.NewDispatcher(db, cipher)
	defer notif.Close()

	mailer := email.NewService(db, cipher)
	mailer.Start(ctx)
	defer mailer.Close()

	var busPtr atomic.Pointer[api.EventBus]
	dkr, err := docker.NewClient()
	if err != nil {
		slog.Warn("docker init warning", "err", err)
	} else {
		defer dkr.Close()
		dkr.SetBindRoots([]string{cfg.MountsDir(), cfg.VolumesDir()})
		dkr.SetAllowedOrigin(cfg.UIOrigin)
		go dkr.Watch(ctx, func(ev docker.Event) {
			t := notify.ContainerCrashed
			if ev.Action == "oom" {
				t = notify.ContainerOOM
			}
			notif.Emit(t, fmt.Sprintf("Container %s: %s", ev.Action, ev.Name), "service_id="+ev.ServiceID, nil)
			if b := busPtr.Load(); b != nil && ev.ServiceID != "" {
				if sv, err := db.GetService(ctx, ev.ServiceID); err == nil && sv.OrgID != "" {
					b.Publish(api.BusEvent{
						OrgID: sv.OrgID, Type: "container.event", Resource: "services", ResourceID: ev.ServiceID,
						Status: ev.Action, Message: "container " + ev.Action + ": " + ev.Name,
					})
				}
			}
		})
	}
	cad := caddy.NewClient(cfg, db, cipher)
	l4Router := router.New(db, cipher, cfg.DataDir)
	l4Router.SetDocker(dkr)
	defer l4Router.Close()
	sb, err := files.NewSandbox(cfg.MountsDir(), cfg.VolumesDir())
	if err != nil {
		return err
	}
	cr, err := cron.NewEngine(db, cipher, dkr, runner, notif, c.Config, cfg.KeyPath, cfg.BackupsDir())
	if err != nil {
		return err
	}
	cr.Start(ctx)
	defer cr.Stop()

	ver, err := dns.NewVerifier(db, cad, cfg.PublicIPv4, cfg.PublicIPv6)
	if err != nil {
		return err
	}
	ver.Start(ctx)
	defer ver.Stop()

	col := system.NewCollector(db, dkr, notif, cfg.DataDir)
	mon := monitor.NewEngine(db, dkr, notif, cfg.DataDir)
	mon.Start(ctx)

	sem := build.NewSemaphore()
	jan, _ := system.NewJanitor(db, dkr, cfg.DataDir)
	if jan != nil {
		jan.SetBuildActive(sem.IsActive)
		jan.Start(ctx)
	}

	q := jobs.NewQueue(runner)
	cpx := cluster.NewProxy(cipher)
	var hb *cluster.Heartbeat
	if cfg.Mode != "worker" {
		hb = cluster.NewHeartbeat(db, cpx, notif)
		hb.Start(ctx)
	}

	srv := api.NewServer(api.Deps{
		Version: Version, Config: cfg, DB: db, Cipher: cipher, Runner: runner, Queue: q,
		Docker: dkr, Caddy: cad, Router: l4Router, DNS: ver, Cron: cr, Notify: notif, Email: mailer, Files: sb,
		Metrics: col, Monitor: mon, Janitor: jan, BuildSem: sem, Cluster: cpx, ConfigPath: c.Config,
	})
	if n, rErr := q.Recover(ctx); rErr != nil {
		slog.Warn("deploy queue recovery warning", "err", rErr)
	} else if n > 0 {
		slog.Info("resumed queued deploy jobs", "count", n)
	}
	busPtr.Store(srv.Bus())
	hs := &http.Server{
		Addr:              cfg.APIAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := hs.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	// Keyless host-local Unix domain socket used exclusively by the supervised Next.js panel server.
	var sockServer *http.Server
	var sockPath string
	if sp := strings.TrimSpace(cfg.InternalSocket); sp != "" {
		if err := os.MkdirAll(filepath.Dir(sp), 0o700); err == nil {
			_ = os.Remove(sp)
			if uln, uErr := net.Listen("unix", sp); uErr == nil {
				_ = os.Chmod(sp, 0o600)
				sockPath = sp
				sockServer = &http.Server{
					Handler:           srv.InternalHandler(),
					ReadHeaderTimeout: 10 * time.Second,
					IdleTimeout:       120 * time.Second,
					MaxHeaderBytes:    1 << 20,
				}
				go func() {
					slog.Info("internal unix socket listening", "path", sp)
					if err := sockServer.Serve(uln); err != nil && err != http.ErrServerClosed {
						slog.Warn("internal unix socket stopped", "err", err)
					}
				}()
			} else {
				slog.Warn("internal unix socket unavailable; falling back to loopback", "path", sp, "err", uErr)
			}
		}
	}

	// Supervise bundled Next.js standalone panel (no-op cleanly in headless/dev mode).
	panelURL := strings.TrimRight(strings.TrimSpace(cfg.UIOrigin), "/")
	if panelURL == "" && cfg.Hostname != "" {
		panelURL = "https://" + cfg.Hostname
	}
	panelSup := supervisor.NewPanel(supervisor.PanelOptions{
		Dir:            cfg.PanelDir,
		ListenAddr:     cfg.PanelAddr,
		InternalSocket: sockPath,
		InternalAPIURL: "http://" + cfg.APIAddr,
		PanelURL:       panelURL,
	})
	if cfg.Mode != "worker" {
		panelSup.Start(ctx)
	}

	_, _ = systemd.SdNotify(false, systemd.SdNotifyReady)
	go watchdog(ctx)
	notif.Emit(notify.SystemBoot, "lightr started", cfg.Hostname, nil)

	var rec *system.Reconciler
	if dkr != nil {
		if r, err := system.NewReconciler(db, dkr, cad); err == nil {
			rec = r
			rec.Start(ctx)
		}
	}
	go func() {
		time.Sleep(1 * time.Second)
		if err := l4Router.Reconcile(ctx); err != nil {
			slog.Warn("l4 database router initial reconcile warning", "err", err)
		}
	}()

	select {
	case <-ctx.Done():
	case err := <-errCh:
		return err
	}
	// Staged graceful shutdown: panel -> HTTP -> unix socket -> background loops -> WAL checkpoint.
	panelSup.Stop()
	sc, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = hs.Shutdown(sc)
	if sockServer != nil {
		_ = sockServer.Shutdown(sc)
	}
	if sockPath != "" {
		_ = os.Remove(sockPath)
	}
	if rec != nil {
		rec.Stop()
	}
	if jan != nil {
		jan.Stop()
	}
	if hb != nil {
		hb.Stop()
	}
	mon.Stop()
	_ = db.Checkpoint(sc)
	return nil
}

func watchdog(ctx context.Context) {
	iv, err := systemd.SdWatchdogEnabled(false)
	if err != nil || iv == 0 {
		return
	}
	t := time.NewTicker(iv / 2)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = systemd.SdNotify(false, systemd.SdNotifyWatchdog)
		}
	}
}

func newRootKey(ctx context.Context, db *core.DB) (string, error) {
	id, err := crypto.NewID()
	if err != nil {
		return "", err
	}
	raw, err := crypto.NewToken()
	if err != nil {
		return "", err
	}
	if err := db.CreateKey(ctx, &core.Key{ID: id, Name: "root", Hash: crypto.HashToken(raw), Scope: "admin"}); err != nil {
		return "", err
	}
	return raw, nil
}
