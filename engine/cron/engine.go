package cron

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/go-co-op/gocron/v2"

	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
	"engine/notify"
)

type Engine struct {
	db         *core.DB
	cipher     *crypto.Cipher
	docker     *docker.Client
	runner     *jobs.Runner
	notify     *notify.Dispatcher
	cfgPath    string
	keyPath    string
	backupsDir string

	mu      sync.Mutex
	sched   gocron.Scheduler
	jobMap  map[string]gocron.Job
	sysJob  gocron.Job
	running map[string]bool
	baseCtx context.Context
}

func NewEngine(db *core.DB, cipher *crypto.Cipher, dkr *docker.Client, runner *jobs.Runner, n *notify.Dispatcher, cfgPath, keyPath, backupsDir string) (*Engine, error) {
	s, err := gocron.NewScheduler(gocron.WithGlobalJobOptions(gocron.WithSingletonMode(gocron.LimitModeReschedule)))
	if err != nil {
		return nil, err
	}
	return &Engine{db: db, cipher: cipher, docker: dkr, runner: runner, notify: n, cfgPath: cfgPath, keyPath: keyPath, backupsDir: backupsDir, sched: s, jobMap: make(map[string]gocron.Job), running: make(map[string]bool), baseCtx: context.Background()}, nil
}

func Validate(expr string) error {
	expr = strings.TrimSpace(expr)
	if len(strings.Fields(expr)) != 5 {
		return errors.New("cron expression must have 5 fields")
	}
	tmp, err := gocron.NewScheduler()
	if err != nil {
		return err
	}
	defer func() { _ = tmp.Shutdown() }()
	_, err = tmp.NewJob(gocron.CronJob(expr, false), gocron.NewTask(func() {}))
	return err
}

func (e *Engine) Start(ctx context.Context) {
	e.mu.Lock()
	e.baseCtx = ctx
	e.mu.Unlock()
	if list, err := e.db.ListSchedules(ctx, "", ""); err == nil {
		for _, sc := range list {
			if sc.Enabled {
				_ = e.Register(sc)
			}
		}
	}
	e.sched.Start()
}

func (e *Engine) Stop() {
	if e.sched != nil {
		_ = e.sched.Shutdown()
	}
}

func (e *Engine) Register(sc core.Schedule) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if prev, ok := e.jobMap[sc.ID]; ok {
		_ = e.sched.RemoveJob(prev.ID())
		delete(e.jobMap, sc.ID)
	}
	if !sc.Enabled {
		return nil
	}
	tz := strings.TrimSpace(sc.Timezone)
	if tz == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	baseCtx := e.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	j, err := e.sched.NewJob(gocron.CronJob(fmt.Sprintf("CRON_TZ=%s %s", tz, sc.Cron), false), gocron.NewTask(func() {
		if _, err := e.Trigger(baseCtx, sc.ID); err != nil {
			slog.Warn("schedule trigger failed", "id", sc.ID, "err", err)
		}
	}))
	if err != nil {
		return err
	}
	e.jobMap[sc.ID] = j
	return nil
}

func (e *Engine) Unregister(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if prev, ok := e.jobMap[id]; ok {
		_ = e.sched.RemoveJob(prev.ID())
		delete(e.jobMap, id)
	}
}

// RegisterSystem registers or replaces the platform-wide full-system backup cron job.
func (e *Engine) RegisterSystem(enabled bool, expr, tz string, fn func(context.Context)) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.sysJob != nil {
		_ = e.sched.RemoveJob(e.sysJob.ID())
		e.sysJob = nil
	}
	if !enabled {
		return nil
	}
	if strings.TrimSpace(tz) == "" {
		tz = "UTC"
	}
	if _, err := time.LoadLocation(tz); err != nil {
		return fmt.Errorf("invalid timezone %q: %w", tz, err)
	}
	if len(strings.Fields(expr)) != 5 {
		return errors.New("cron expression must have 5 fields")
	}
	baseCtx := e.baseCtx
	if baseCtx == nil {
		baseCtx = context.Background()
	}
	j, err := e.sched.NewJob(gocron.CronJob(fmt.Sprintf("CRON_TZ=%s %s", tz, expr), false), gocron.NewTask(func() {
		if fn != nil {
			fn(baseCtx)
		}
	}))
	if err != nil {
		return err
	}
	e.sysJob = j
	return nil
}

// SystemNextRun returns the next scheduled execution timestamp for the full-system backup job.
func (e *Engine) SystemNextRun() string {
	e.mu.Lock()
	j := e.sysJob
	e.mu.Unlock()
	if j == nil {
		return ""
	}
	t, err := j.NextRun()
	if err != nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// NextRun returns the next scheduled execution timestamp (RFC3339) for a registered schedule ID.
func (e *Engine) NextRun(id string) string {
	e.mu.Lock()
	j, ok := e.jobMap[id]
	e.mu.Unlock()
	if !ok || j == nil {
		return ""
	}
	t, err := j.NextRun()
	if err != nil || t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}
