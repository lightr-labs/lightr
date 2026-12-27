package docker

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/client"

	"engine/core"
	"engine/crypto"
)

// HeartbeatInterval controls keepalive cadence on log streams.
var HeartbeatInterval = 15 * time.Second

type LogOpts struct {
	Tail     string
	Follow   bool
	Since    string
	Stream   string // all, stdout, stderr
	Search   string
	Redactor *crypto.Redactor
}

// SplitDockerTimestamp strips a leading RFC3339/RFC3339Nano timestamp injected by Docker
// when Timestamps:true is requested, returning a single clean timestamp and message body.
func SplitDockerTimestamp(raw string) (ts, msg string) {
	if idx := strings.IndexByte(raw, ' '); idx > 18 && idx <= 40 {
		cand := raw[:idx]
		if parsed, err := time.Parse(time.RFC3339Nano, cand); err == nil {
			return parsed.UTC().Format("2006-01-02T15:04:05.000Z"), raw[idx+1:]
		}
	}
	return core.NowUTC(), raw
}

// MatchFilter compiles nothing on the hot path when precompiled re is supplied.
func MatchFilter(stream, line, wantStream, search string) bool {
	if wantStream != "" && wantStream != "all" && stream != wantStream {
		return false
	}
	if search == "" {
		return true
	}
	if len(search) <= 256 {
		if re, err := regexp.Compile(search); err == nil {
			return re.MatchString(line)
		}
	}
	return strings.Contains(strings.ToLower(line), strings.ToLower(search))
}

func (c *Client) StreamLogs(ctx context.Context, containerID string, opts LogOpts, w http.ResponseWriter) error {
	return c.StreamServiceLogs(ctx, containerID, nil, opts, w)
}

// StreamServiceLogs streams demuxed container logs with heartbeats, secret redaction,
// and seamless zero-downtime handoff when getContainerID reports a newly deployed container.
func (c *Client) StreamServiceLogs(ctx context.Context, containerID string, getContainerID func() string, opts LogOpts, w http.ResponseWriter) error {
	setNDJSONHeaders(w)
	ctrl := http.NewResponseController(w)
	var writeMu sync.Mutex
	emit := func(v any) {
		b, err := json.Marshal(v)
		if err != nil {
			return
		}
		writeMu.Lock()
		_, _ = w.Write(append(b, '\n'))
		_ = ctrl.Flush()
		writeMu.Unlock()
	}
	var searchRe *regexp.Regexp
	searchLower := strings.ToLower(opts.Search)
	if opts.Search != "" && len(opts.Search) <= 256 {
		searchRe, _ = regexp.Compile(opts.Search)
	}
	red := opts.Redactor
	if red == nil {
		red = crypto.NewRedactor()
	}
	hbStop := make(chan struct{})
	go func() {
		t := time.NewTicker(HeartbeatInterval)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-hbStop:
				return
			case <-t.C:
				emit(map[string]string{"event": "heartbeat", "ts": core.NowUTC()})
			}
		}
	}()
	defer close(hbStop)

	curID := containerID
	tail := opts.Tail
	if tail == "" {
		tail = "200"
	}
	since := opts.Since

	for {
		cCtx, cCancel := context.WithCancel(ctx)
		if opts.Follow && getContainerID != nil {
			go func(activeID string) {
				tk := time.NewTicker(1 * time.Second)
				defer tk.Stop()
				for {
					select {
					case <-cCtx.Done():
						return
					case <-tk.C:
						if next := getContainerID(); next != "" && next != activeID {
							cCancel()
							return
						}
					}
				}
			}(curID)
		}

		rc, err := c.cli.ContainerLogs(cCtx, curID, client.ContainerLogsOptions{
			ShowStdout: opts.Stream == "" || opts.Stream == "all" || opts.Stream == "stdout",
			ShowStderr: opts.Stream == "" || opts.Stream == "all" || opts.Stream == "stderr",
			Timestamps: true, Follow: opts.Follow, Since: since, Tail: tail,
		})
		if err != nil {
			cCancel()
			if ctx.Err() != nil {
				return nil
			}
			return err
		}

		insp, _ := c.Inspect(cCtx, curID)
		isTTY := insp.Container.Config != nil && insp.Container.Config.Tty
		emitLine := func(stream, rawLine string) {
			if opts.Stream != "" && opts.Stream != "all" && stream != opts.Stream {
				return
			}
			ts, line := SplitDockerTimestamp(rawLine)
			line = red.Scrub(line)
			if opts.Search != "" {
				if searchRe != nil {
					if !searchRe.MatchString(line) {
						return
					}
				} else if !strings.Contains(strings.ToLower(line), searchLower) {
					return
				}
			}
			emit(map[string]string{"ts": ts, "stream": stream, "container_id": curID, "line": line})
		}

		if isTTY {
			sc := bufio.NewScanner(rc)
			sc.Buffer(make([]byte, 32*1024), 512*1024)
			for sc.Scan() {
				emitLine("stdout", sc.Text())
			}
			err = sc.Err()
		} else {
			prOut, pwOut := io.Pipe()
			prErr, pwErr := io.Pipe()
			done := make(chan struct{}, 2)
			scan := func(stream string, r io.Reader) {
				defer func() { done <- struct{}{} }()
				sc := bufio.NewScanner(r)
				sc.Buffer(make([]byte, 32*1024), 512*1024)
				for sc.Scan() {
					emitLine(stream, sc.Text())
				}
			}
			go scan("stdout", prOut)
			go scan("stderr", prErr)
			_, err = stdcopy.StdCopy(pwOut, pwErr, rc)
			_ = pwOut.Close()
			_ = pwErr.Close()
			<-done
			<-done
		}
		_ = rc.Close()
		cCancel()

		if !opts.Follow || ctx.Err() != nil || getContainerID == nil {
			return err
		}
		if next := getContainerID(); next != "" && next != curID {
			emit(map[string]string{
				"event":  "container_switched",
				"old_id": curID,
				"new_id": next,
				"ts":     core.NowUTC(),
			})
			curID = next
			tail = "50"
			since = time.Now().UTC().Format(time.RFC3339)
			continue
		}
		return err
	}
}

func setNDJSONHeaders(w http.ResponseWriter) {
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
}
