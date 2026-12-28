package supervisor

import (
	"context"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
)

// PanelOptions configures the supervised Next.js standalone child process.
type PanelOptions struct {
	Dir            string
	ListenAddr     string
	InternalSocket string
	InternalAPIURL string
	PanelURL       string
}

// Panel supervises the bundled Next.js standalone server (server.js) as a child
// process of the lightr daemon with bounded restart backoff and graceful SIGTERM shutdown.
type Panel struct {
	opts PanelOptions

	mu     sync.Mutex
	cmd    *exec.Cmd
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

// DiscoverPanelDir locates the bundled Next.js standalone directory containing server.js.
func DiscoverPanelDir(explicit string) string {
	candidates := []string{}
	if explicit != "" {
		candidates = append(candidates, explicit)
	}
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append(candidates,
			filepath.Join(exeDir, "panel"),
			filepath.Join(filepath.Dir(exeDir), "panel"),
		)
	}
	candidates = append(candidates, "/opt/lightr/panel")
	for _, dir := range candidates {
		if info, err := os.Stat(filepath.Join(dir, "server.js")); err == nil && !info.IsDir() {
			return dir
		}
	}
	return ""
}

func NewPanel(opts PanelOptions) *Panel {
	return &Panel{opts: opts}
}

// Start launches the supervised Next.js standalone server if server.js exists.
// Returns false cleanly when running in headless/dev mode without a bundled panel.
func (p *Panel) Start(parentCtx context.Context) bool {
	dir := DiscoverPanelDir(p.opts.Dir)
	if dir == "" {
		return false
	}
	nodeBin, err := exec.LookPath("node")
	if err != nil {
		slog.Warn("bundled panel found but node runtime is unavailable", "dir", dir)
		return false
	}
	host, port, err := net.SplitHostPort(p.opts.ListenAddr)
	if err != nil || port == "" {
		host, port = "127.0.0.1", "3000"
	}
	if host == "" {
		host = "127.0.0.1"
	}

	ctx, cancel := context.WithCancel(parentCtx)
	p.mu.Lock()
	p.cancel = cancel
	p.wg.Add(1)
	p.mu.Unlock()

	go p.loop(ctx, nodeBin, dir, host, port)
	return true
}

func (p *Panel) loop(ctx context.Context, nodeBin, dir, host, port string) {
	defer p.wg.Done()
	backoff := 1 * time.Second
	for {
		if ctx.Err() != nil {
			return
		}
		cmd := exec.Command(nodeBin, "server.js")
		cmd.Dir = dir
		cmd.Stdout = os.Stdout
		cmd.Stderr = os.Stderr
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		env := append(os.Environ(),
			"NODE_ENV=production",
			"NEXT_TELEMETRY_DISABLED=1",
			"HOSTNAME="+host,
			"PORT="+port,
			"LIGHTR_INTERNAL_SOCKET="+p.opts.InternalSocket,
			"API_URL="+p.opts.InternalAPIURL,
		)
		if p.opts.PanelURL != "" {
			env = append(env, "PANEL_URL="+p.opts.PanelURL)
		}
		cmd.Env = env

		startedAt := time.Now()
		if err := cmd.Start(); err != nil {
			slog.Warn("failed to start panel standalone server", "err", err)
		} else {
			slog.Info("panel standalone server started", "dir", dir, "addr", fmt.Sprintf("%s:%s", host, port), "pid", cmd.Process.Pid)
			p.mu.Lock()
			p.cmd = cmd
			p.mu.Unlock()

			waitErr := cmd.Wait()
			p.mu.Lock()
			p.cmd = nil
			p.mu.Unlock()
			if ctx.Err() != nil {
				return
			}
			slog.Warn("panel standalone server exited unexpectedly", "err", waitErr, "restart_in", backoff.String())
		}

		// Reset backoff if process ran healthily for >30s.
		if time.Since(startedAt) > 30*time.Second {
			backoff = 1 * time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(backoff):
		}
		if backoff < 10*time.Second {
			backoff *= 2
			if backoff > 10*time.Second {
				backoff = 10 * time.Second
			}
		}
	}
}

// Stop terminates the supervised Next.js standalone server gracefully (SIGTERM -> SIGKILL).
func (p *Panel) Stop() {
	p.mu.Lock()
	cancel := p.cancel
	cmd := p.cmd
	p.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if cmd != nil && cmd.Process != nil {
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		done := make(chan struct{})
		go func() {
			p.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
			return
		case <-time.After(5 * time.Second):
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	p.wg.Wait()
}
