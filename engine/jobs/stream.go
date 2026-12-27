package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"engine/core"
)

// HeartbeatInterval controls keepalive frame cadence on live streams.
var HeartbeatInterval = 15 * time.Second

type Heartbeat struct {
	Event string `json:"event"`
	TS    string `json:"ts"`
}

type Done struct {
	Event    string `json:"event"`
	Status   string `json:"status"`
	ExitCode *int64 `json:"exit_code,omitempty"`
}

// Stream replays persisted NDJSON lines from seq 1, attaches seamlessly to live updates
// without dropping or duplicating lines (deduped by seq), emits 15s heartbeats, and ends with done.
func (r *Runner) Stream(ctx context.Context, jobID string, w http.ResponseWriter) error {
	job, err := r.db.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	cleanDir := filepath.Clean(r.logsDir) + string(os.PathSeparator)
	cleanLog := filepath.Clean(job.LogPath)
	if !strings.HasPrefix(cleanLog, cleanDir) {
		return errors.New("job log path escapes logs directory")
	}
	job.LogPath = cleanLog
	r.mu.Lock()
	aj := r.active[jobID]
	var sub *subscriber
	if aj != nil {
		sub = aj.subscribe()
	}
	r.mu.Unlock()
	if aj != nil {
		defer aj.unsubscribe(sub)
	}

	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	rc := http.NewResponseController(w)
	flush := func() { _ = rc.Flush() }

	var lastSeq int64
	if err := replay(job.LogPath, &lastSeq, w, flush); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if aj == nil && lastSeq == 0 && job.Status == core.JobQueued {
		_ = writeJSON(w, Line{
			Seq:    0,
			TS:     core.NowUTC(),
			Stage:  "queue",
			Stream: "stdout",
			Line:   "queued — waiting for active deploy to finish",
		})
		flush()
	}

	if aj != nil {
		done := aj.done
		hb := time.NewTicker(HeartbeatInterval)
		defer hb.Stop()
	loop:
		for {
			if sub.overflow.Swap(false) {
				_ = replay(job.LogPath, &lastSeq, w, flush)
			}
			select {
			case <-ctx.Done():
				return nil
			case <-hb.C:
				if err := writeJSON(w, Heartbeat{Event: "heartbeat", TS: core.NowUTC()}); err != nil {
					return err
				}
				flush()
			case entry := <-sub.ch:
				if entry.Seq > lastSeq {
					if err := writeJSON(w, entry); err != nil {
						return err
					}
					lastSeq = entry.Seq
					flush()
				}
			case <-done:
				for {
					select {
					case entry := <-sub.ch:
						if entry.Seq > lastSeq {
							_ = writeJSON(w, entry)
							lastSeq = entry.Seq
							flush()
						}
					default:
						break loop
					}
				}
			}
		}
		_ = replay(job.LogPath, &lastSeq, w, flush)
		if updated, err := r.waitTerminal(ctx, jobID); err == nil {
			job = updated
		}
	}

	_ = writeJSON(w, Done{Event: "done", Status: job.Status, ExitCode: job.ExitCode})
	flush()
	return nil
}

func (r *Runner) waitTerminal(ctx context.Context, jobID string) (*core.Job, error) {
	deadline := time.Now().Add(2 * time.Second)
	for {
		j, err := r.db.GetJob(ctx, jobID)
		if err != nil {
			return nil, err
		}
		if j.Status != core.JobQueued && j.Status != core.JobRunning {
			return j, nil
		}
		if time.Now().After(deadline) {
			return j, nil
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-time.After(15 * time.Millisecond):
		}
	}
}

func replay(path string, lastSeq *int64, w io.Writer, flush func()) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		raw := sc.Bytes()
		if len(raw) == 0 {
			continue
		}
		var entry Line
		if json.Unmarshal(raw, &entry) != nil || entry.Seq <= *lastSeq {
			continue
		}
		_, _ = w.Write(raw)
		_, _ = w.Write([]byte{'\n'})
		*lastSeq = entry.Seq
		flush()
	}
	return sc.Err()
}

func writeJSON(w io.Writer, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = w.Write(append(raw, '\n'))
	return err
}
