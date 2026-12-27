package jobs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"engine/core"
	"engine/crypto"
)

var validJobIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// Line is a single NDJSON line persisted per job and broadcast to live subscribers.
type Line struct {
	Seq        int64  `json:"seq"`
	TS         string `json:"ts"`
	Stage      string `json:"stage,omitempty"`
	DurationMS int64  `json:"duration_ms,omitempty"`
	Stream     string `json:"stream"`
	Line       string `json:"line"`
}

// Emit appends one log line ("stdout" or "stderr") to a job stream.
type Emit func(stream, line string)

// Spec defines optional foreign-key links and metadata for a job.
type Spec struct {
	ID         string
	ServiceID  string
	ScheduleID string
	ProviderID string
	Kind       string // deploy, rollback, backup, restore, cron, prune, install
	CommitSHA  string
	ImageTag   string
	Redactor   *crypto.Redactor
}

type subscriber struct {
	ch       chan Line
	overflow atomic.Bool
}

type activeJob struct {
	id         string
	cancel     context.CancelFunc
	done       chan struct{}
	mu         sync.Mutex
	file       *os.File
	seq        int64
	closed     bool
	stageName  string
	stageStart time.Time
	redactor   *crypto.Redactor
	subs       map[*subscriber]struct{}
}

func (a *activeJob) emit(stream, line string) {
	now := time.Now()
	var stage string
	if strings.HasPrefix(line, "[stage:") {
		if idx := strings.IndexByte(line, ']'); idx > 7 {
			stage = line[7:idx]
			line = strings.TrimPrefix(line[idx+1:], " ")
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.closed {
		return
	}
	if a.redactor != nil {
		line = a.redactor.Scrub(line)
	} else {
		line = crypto.NewRedactor().Scrub(line)
	}
	var durMS int64
	if stage != "" {
		if a.stageName != "" && a.stageName != stage {
			durMS = max(now.Sub(a.stageStart).Milliseconds(), 0)
		}
		if a.stageName != stage {
			a.stageName = stage
			a.stageStart = now
		}
	}
	entry := Line{
		TS:         now.UTC().Format("2006-01-02T15:04:05.000Z"),
		Stage:      stage,
		DurationMS: durMS,
		Stream:     stream,
		Line:       line,
	}
	a.seq++
	entry.Seq = a.seq
	if raw, err := json.Marshal(entry); err == nil && a.file != nil {
		raw = append(raw, '\n')
		_, _ = a.file.Write(raw)
		_ = a.file.Sync()
	}
	for sub := range a.subs {
		select {
		case sub.ch <- entry:
		default:
			sub.overflow.Store(true)
		}
	}
}

func (a *activeJob) subscribe() *subscriber {
	sub := &subscriber{ch: make(chan Line, 1024)}
	a.mu.Lock()
	if !a.closed {
		a.subs[sub] = struct{}{}
	}
	a.mu.Unlock()
	return sub
}

func (a *activeJob) unsubscribe(sub *subscriber) {
	a.mu.Lock()
	delete(a.subs, sub)
	a.mu.Unlock()
}

func (a *activeJob) finish() {
	a.mu.Lock()
	if !a.closed {
		a.closed = true
		if a.file != nil {
			_ = a.file.Sync()
			_ = a.file.Close()
			a.file = nil
		}
		clear(a.subs)
		close(a.done)
	}
	a.mu.Unlock()
}

// Runner manages background jobs with NDJSON persistence, live streaming, and cancellation.
type Runner struct {
	db        *core.DB
	logsDir   string
	mu        sync.Mutex
	active    map[string]*activeJob
	eventHook func(eventType string, job core.Job)
}

// SetEventHook registers a callback invoked on job.started and job.finished transitions.
func (r *Runner) SetEventHook(fn func(eventType string, job core.Job)) {
	r.mu.Lock()
	r.eventHook = fn
	r.mu.Unlock()
}

func (r *Runner) fireEvent(eventType string, job core.Job) {
	r.mu.Lock()
	fn := r.eventHook
	r.mu.Unlock()
	if fn != nil {
		fn(eventType, job)
	}
}

func NewRunner(db *core.DB, logsDir string) (*Runner, error) {
	if err := os.MkdirAll(logsDir, 0o700); err != nil {
		return nil, err
	}
	return &Runner{db: db, logsDir: logsDir, active: make(map[string]*activeJob)}, nil
}

func (r *Runner) Recover(ctx context.Context) (int64, error) {
	return r.db.ReconcileJobsOnRestart(ctx)
}

func (r *Runner) Run(parentCtx context.Context, spec Spec, fn func(ctx context.Context, emit Emit, job *core.Job) (int64, error)) (*core.Job, error) {
	id := spec.ID
	if id == "" {
		var err error
		id, err = crypto.NewID()
		if err != nil {
			return nil, err
		}
	} else if !validJobIDRe.MatchString(id) {
		return nil, fmt.Errorf("invalid job id %q", id)
	}
	if spec.Kind == "" {
		spec.Kind = "cron"
	}
	logPath := filepath.Join(r.logsDir, id+".log")
	f, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	now := core.NowUTC()
	job := &core.Job{
		ID: id, ServiceID: spec.ServiceID, ScheduleID: spec.ScheduleID, ProviderID: spec.ProviderID,
		Kind: spec.Kind, Status: core.JobRunning, CommitSHA: spec.CommitSHA, ImageTag: spec.ImageTag,
		LogPath: logPath, CreatedAt: now, StartedAt: now,
	}
	if err := r.db.CreateJob(parentCtx, job); err != nil {
		_ = f.Close()
		_ = os.Remove(logPath)
		return nil, err
	}
	ret := *job
	// Detach background execution from the caller's HTTP request context so closing a
	// browser tab or hitting a proxy timeout never auto-cancels an active job/build.
	// Explicit cancellation remains available via Runner.Cancel(jobID).
	jobCtx, cancel := context.WithCancel(context.Background())
	aj := &activeJob{id: id, cancel: cancel, done: make(chan struct{}), file: f, redactor: spec.Redactor, subs: make(map[*subscriber]struct{})}
	r.mu.Lock()
	r.active[id] = aj
	r.mu.Unlock()
	r.fireEvent("job.started", ret)

	go func() {
		defer func() {
			aj.finish()
			cancel()
			r.mu.Lock()
			delete(r.active, id)
			r.mu.Unlock()
		}()
		code, runErr := fn(jobCtx, aj.emit, job)
		status := core.JobSucceeded
		switch {
		case errors.Is(jobCtx.Err(), context.Canceled):
			status = core.JobCancelled
			if code == 0 {
				code = -1
			}
		case runErr != nil || code != 0:
			status = core.JobFailed
			if code == 0 {
				code = 1
			}
		}
		job.Status = status
		job.ExitCode = &code
		job.FinishedAt = core.NowUTC()
		uCtx, uCancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer uCancel()
		_ = r.db.UpdateJob(uCtx, job)
		r.fireEvent("job.finished", *job)
	}()
	return &ret, nil
}

func (r *Runner) RunCommand(parentCtx context.Context, spec Spec, name string, args ...string) (*core.Job, error) {
	return r.Run(parentCtx, spec, func(ctx context.Context, emit Emit, _ *core.Job) (int64, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return -1, err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return -1, err
		}
		if err := cmd.Start(); err != nil {
			return -1, err
		}
		var wg sync.WaitGroup
		scan := func(stream string, rc io.Reader) {
			defer wg.Done()
			sc := bufio.NewScanner(rc)
			sc.Buffer(make([]byte, 64*1024), 1024*1024)
			for sc.Scan() {
				emit(stream, sc.Text())
			}
		}
		wg.Add(2)
		go scan("stdout", stdout)
		go scan("stderr", stderr)
		wg.Wait()
		err = cmd.Wait()
		if err == nil {
			return 0, nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return int64(exitErr.ExitCode()), err
		}
		return -1, err
	})
}

func (r *Runner) Cancel(ctx context.Context, jobID string) error {
	r.mu.Lock()
	aj, ok := r.active[jobID]
	r.mu.Unlock()
	if ok {
		aj.cancel()
		return nil
	}
	job, err := r.db.GetJob(ctx, jobID)
	if err != nil {
		return err
	}
	return fmt.Errorf("job %q is not running (status: %s)", job.ID, job.Status)
}
