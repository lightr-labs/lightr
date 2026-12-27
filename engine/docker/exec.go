package docker

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"engine/jobs"
)

// ExecIdleTimeout closes inactive interactive terminal/console WebSocket sessions cleanly.
var ExecIdleTimeout = 30 * time.Minute

type resizeMsg struct {
	Type string `json:"type"`
	Cols uint   `json:"cols"`
	Rows uint   `json:"rows"`
}

// ParseResizeMessage extracts a terminal resize control payload from a WebSocket text frame.
func ParseResizeMessage(data []byte) (cols, rows uint, ok bool) {
	if len(data) == 0 || data[0] != '{' {
		return 0, 0, false
	}
	var m resizeMsg
	if json.Unmarshal(data, &m) != nil || m.Type != "resize" {
		return 0, 0, false
	}
	if m.Cols == 0 || m.Rows == 0 || m.Cols > 1000 || m.Rows > 500 {
		return 0, 0, false
	}
	return m.Cols, m.Rows, true
}

// WSOriginPatterns computes strict WebSocket OriginPatterns from a configured Frontend URL.
// Fails closed (returns an unmatchable pattern) when uiOrigin is empty or malformed.
func WSOriginPatterns(uiOrigin string) []string {
	u, err := url.Parse(strings.TrimSpace(uiOrigin))
	if err != nil || u.Host == "" {
		return []string{"invalid.invalid"}
	}
	return []string{strings.ToLower(u.Host)}
}

func (c *Client) Exec(ctx context.Context, containerID string, cmd []string, emit jobs.Emit) (int64, error) {
	er, err := c.cli.ExecCreate(ctx, containerID, client.ExecCreateOptions{AttachStdout: true, AttachStderr: true, TTY: true, Cmd: cmd})
	if err != nil {
		return -1, err
	}
	ar, err := c.cli.ExecAttach(ctx, er.ID, client.ExecAttachOptions{TTY: true})
	if err != nil {
		return -1, err
	}
	defer ar.Close()
	go func() {
		<-ctx.Done()
		ar.Close()
	}()
	sc := bufio.NewScanner(ar.Reader)
	sc.Buffer(make([]byte, 32*1024), 512*1024)
	for sc.Scan() {
		if emit != nil {
			emit("stdout", sc.Text())
		}
	}
	insp, err := c.cli.ExecInspect(ctx, er.ID, client.ExecInspectOptions{})
	if err != nil {
		return -1, err
	}
	return int64(insp.ExitCode), sc.Err()
}

type limitedWriter struct {
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *limitedWriter) Write(p []byte) (int, error) {
	if w.limit <= 0 {
		return len(p), nil
	}
	remain := w.limit - w.buf.Len()
	if remain <= 0 {
		w.truncated = true
		return len(p), nil
	}
	if len(p) > remain {
		_, _ = w.buf.Write(p[:remain])
		w.truncated = true
		return len(p), nil
	}
	return w.buf.Write(p)
}

// ExecOutput runs a non-interactive command inside a container with separated stdout/stderr.
// Output buffers are capped at maxBytes (default 1 MiB).
func (c *Client) ExecOutput(ctx context.Context, containerID string, cmd, env []string, maxBytes int) (stdout, stderr string, exitCode int, truncated bool, err error) {
	if maxBytes <= 0 {
		maxBytes = 1 << 20
	}
	er, err := c.cli.ExecCreate(ctx, containerID, client.ExecCreateOptions{
		AttachStdout: true,
		AttachStderr: true,
		TTY:          false,
		Cmd:          cmd,
		Env:          env,
	})
	if err != nil {
		return "", "", -1, false, err
	}
	ar, err := c.cli.ExecAttach(ctx, er.ID, client.ExecAttachOptions{TTY: false})
	if err != nil {
		return "", "", -1, false, err
	}
	defer ar.Close()

	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			ar.Close()
		case <-done:
		}
	}()

	outBuf := &limitedWriter{limit: maxBytes}
	errBuf := &limitedWriter{limit: maxBytes}
	_, copyErr := stdcopy.StdCopy(outBuf, errBuf, ar.Reader)
	close(done)

	if ctx.Err() != nil {
		return outBuf.buf.String(), errBuf.buf.String(), -1, outBuf.truncated || errBuf.truncated, ctx.Err()
	}
	insp, inspErr := c.cli.ExecInspect(ctx, er.ID, client.ExecInspectOptions{})
	if inspErr != nil {
		return outBuf.buf.String(), errBuf.buf.String(), -1, outBuf.truncated || errBuf.truncated, inspErr
	}
	if copyErr != nil && !errors.Is(copyErr, io.EOF) {
		return outBuf.buf.String(), errBuf.buf.String(), insp.ExitCode, outBuf.truncated || errBuf.truncated, copyErr
	}
	return outBuf.buf.String(), errBuf.buf.String(), insp.ExitCode, outBuf.truncated || errBuf.truncated, nil
}

func (c *Client) ExecWS(ctx context.Context, containerID string, cmd []string, w http.ResponseWriter, r *http.Request) error {
	return c.ExecWSEnv(ctx, containerID, cmd, nil, w, r)
}

func (c *Client) ExecWSEnv(ctx context.Context, containerID string, cmd, env []string, w http.ResponseWriter, r *http.Request) error {
	c.mu.Lock()
	origin := c.allowedOrigin
	c.mu.Unlock()
	return c.ExecWSOrigin(ctx, containerID, cmd, env, origin, w, r)
}

// DefaultShellCmd returns the portable shell command preferring bash and falling back to sh.
func DefaultShellCmd() []string {
	return []string{"/bin/sh", "-c", "if command -v bash >/dev/null 2>&1; then exec bash; else exec sh; fi"}
}

func (c *Client) ExecWSOrigin(ctx context.Context, containerID string, cmd, env []string, uiOrigin string, w http.ResponseWriter, r *http.Request) error {
	if len(cmd) == 0 {
		cmd = DefaultShellCmd()
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: WSOriginPatterns(uiOrigin),
	})
	if err != nil {
		return err
	}
	defer ws.Close(websocket.StatusNormalClosure, "ended")

	er, err := c.cli.ExecCreate(ctx, containerID, client.ExecCreateOptions{AttachStdin: true, AttachStdout: true, AttachStderr: true, TTY: true, Cmd: cmd, Env: env})
	if err != nil {
		_ = ws.Write(ctx, websocket.MessageText, []byte("\r\n[exec error] "+err.Error()+"\r\n"))
		return err
	}
	ar, err := c.cli.ExecAttach(ctx, er.ID, client.ExecAttachOptions{TTY: true})
	if err != nil {
		_ = ws.Write(ctx, websocket.MessageText, []byte("\r\n[attach error] "+err.Error()+"\r\n"))
		return err
	}
	defer ar.Close()

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		tk := time.NewTicker(25 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-tk.C:
				_ = ws.Ping(runCtx)
			}
		}
	}()
	var lastActive atomic.Int64
	lastActive.Store(time.Now().UnixNano())
	if ExecIdleTimeout > 0 {
		go func() {
			iv := min(max(ExecIdleTimeout/4, 250*time.Millisecond), 30*time.Second)
			tk := time.NewTicker(iv)
			defer tk.Stop()
			for {
				select {
				case <-runCtx.Done():
					return
				case <-tk.C:
					if time.Since(time.Unix(0, lastActive.Load())) > ExecIdleTimeout {
						cancel()
						return
					}
				}
			}
		}()
	}

	errCh := make(chan error, 2)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ar.Reader.Read(buf)
			if n > 0 {
				lastActive.Store(time.Now().UnixNano())
				if wErr := ws.Write(runCtx, websocket.MessageBinary, buf[:n]); wErr != nil {
					errCh <- wErr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}()
	go func() {
		for {
			msgType, data, err := ws.Read(runCtx)
			if err != nil {
				errCh <- err
				return
			}
			lastActive.Store(time.Now().UnixNano())
			if msgType == websocket.MessageText {
				if cols, rows, ok := ParseResizeMessage(data); ok {
					_, _ = c.cli.ExecResize(runCtx, er.ID, client.ExecResizeOptions{Width: cols, Height: rows})
					continue
				}
			}
			if _, wErr := ar.Conn.Write(data); wErr != nil {
				errCh <- wErr
				return
			}
		}
	}()
	err = <-errCh
	cancel()
	if err == nil || errors.Is(err, io.EOF) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}
