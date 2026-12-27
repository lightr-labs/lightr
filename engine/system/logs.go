package system

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

// JournalHeartbeatInterval controls keepalive cadence on host service log streams.
var JournalHeartbeatInterval = 15 * time.Second

var ErrDisallowedUnit = errors.New("service must be strictly 'lightr' or 'caddy'")

func ValidateUnit(service string) (string, error) {
	switch strings.TrimSpace(service) {
	case "lightr":
		return "lightr.service", nil
	case "caddy":
		return "caddy.service", nil
	default:
		return "", ErrDisallowedUnit
	}
}

func StreamJournal(ctx context.Context, service string, lines int, follow bool, w http.ResponseWriter) error {
	unit, err := ValidateUnit(service)
	if err != nil {
		return err
	}
	if lines <= 0 || lines > 2000 {
		lines = 200
	}
	args := []string{"-u", unit, "-n", strconv.Itoa(lines), "--no-pager"}
	if follow {
		args = append(args, "-f")
	}
	cmd := exec.CommandContext(ctx, "journalctl", args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ctrl := http.NewResponseController(w)
	var writeMu sync.Mutex
	red := crypto.NewRedactor()
	writeLine := func(s string) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := io.WriteString(w, s+"\n"); err != nil {
			return err
		}
		_ = ctrl.Flush()
		return nil
	}
	hbStop := make(chan struct{})
	if follow {
		go func() {
			t := time.NewTicker(JournalHeartbeatInterval)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-hbStop:
					return
				case <-t.C:
					_ = writeLine("[heartbeat] " + core.NowUTC())
				}
			}
		}()
	}
	defer close(hbStop)
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 32*1024), 512*1024)
	for sc.Scan() {
		if err := writeLine(red.Scrub(sc.Text())); err != nil {
			break
		}
	}
	_ = cmd.Wait()
	return nil
}

func MatchAccessHost(line []byte, hostname string) bool {
	target := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	var e struct {
		Request struct {
			Host string `json:"host"`
		} `json:"request"`
	}
	if json.Unmarshal(line, &e) != nil {
		return false
	}
	h := strings.ToLower(strings.TrimSpace(e.Request.Host))
	if i := strings.IndexByte(h, ':'); i > 0 {
		h = h[:i]
	}
	return strings.TrimSuffix(h, ".") == target
}

func StreamAccessLogs(ctx context.Context, logPath, hostname string, follow bool, w http.ResponseWriter) error {
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ctrl := http.NewResponseController(w)
	red := crypto.NewRedactor()
	writeRaw := func(tr []byte) {
		scrubbed := red.Scrub(string(tr))
		_, _ = w.Write([]byte(scrubbed + "\n"))
		_ = ctrl.Flush()
	}
	f, err := os.Open(logPath)
	if err != nil {
		b, _ := json.Marshal(map[string]string{"event": "heartbeat", "ts": core.NowUTC()})
		_, _ = w.Write(append(b, '\n'))
		_ = ctrl.Flush()
		return nil
	}
	defer func() { _ = f.Close() }()
	// Avoid reading unbounded historical files into memory/streams on initial open.
	var offset int64
	if fi, err := f.Stat(); err == nil {
		const maxTail = 2 << 20 // 2 MiB tail window
		if fi.Size() > maxTail {
			offset = fi.Size() - maxTail
			_, _ = f.Seek(offset, io.SeekStart)
		}
		offset, _ = f.Seek(0, io.SeekCurrent)
	}
	r := bufio.NewReader(f)
	if offset > 0 {
		// Discard partial first line after seeking into the middle of the file.
		_, _ = r.ReadBytes('\n')
	}
	for {
		line, err := r.ReadBytes('\n')
		if len(line) > 0 {
			tr := []byte(strings.TrimRight(string(line), "\r\n"))
			if MatchAccessHost(tr, hostname) {
				writeRaw(tr)
			}
		}
		if err != nil {
			break
		}
	}
	if !follow {
		return nil
	}
	pTick := time.NewTicker(500 * time.Millisecond)
	hTick := time.NewTicker(15 * time.Second)
	defer pTick.Stop()
	defer hTick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-hTick.C:
			b, _ := json.Marshal(map[string]string{"event": "heartbeat", "ts": core.NowUTC()})
			if _, err := w.Write(append(b, '\n')); err != nil {
				return nil
			}
			_ = ctrl.Flush()
		case <-pTick.C:
			for {
				line, err := r.ReadBytes('\n')
				if len(line) > 0 {
					tr := []byte(strings.TrimRight(string(line), "\r\n"))
					if MatchAccessHost(tr, hostname) {
						writeRaw(tr)
					}
				}
				if err != nil {
					break
				}
			}
			// Detect log rotation/truncation so follow never stalls on an unlinked inode.
			if nf, err := os.Open(logPath); err == nil {
				oldFI, oErr := f.Stat()
				newFI, nErr := nf.Stat()
				if oErr == nil && nErr == nil && (!os.SameFile(oldFI, newFI) || newFI.Size() < oldFI.Size()) {
					_ = f.Close()
					f = nf
					r = bufio.NewReader(f)
				} else {
					_ = nf.Close()
				}
			}
		}
	}
}
