package jobs

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

type queueItem struct {
	jobID    string
	job      *core.Job
	fn       func(ctx context.Context, emit Emit, job *core.Job) (int64, error)
	redactor *crypto.Redactor
	cancelFn context.CancelFunc
	canceled bool
}

type serviceQueue struct {
	running bool
	pending *queueItem // latest-commit-wins slot: any previous queued item is cancelled immediately
}

// Queue guarantees per-service serial deployment execution while automatically cancelling
// older queued (not-yet-running) deployments when a newer one arrives.
type Queue struct {
	runner *Runner
	mu     sync.Mutex
	queues map[string]*serviceQueue
}

func NewQueue(runner *Runner) *Queue {
	return &Queue{runner: runner, queues: make(map[string]*serviceQueue)}
}

// Enqueue creates a job record (status=queued), cancels any superseded queued job for the
// same service, and runs serially per service.
func (q *Queue) Enqueue(parentCtx context.Context, spec Spec, fn func(ctx context.Context, emit Emit, job *core.Job) (int64, error)) (*core.Job, error) {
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
		spec.Kind = "deploy"
	}
	logPath := filepath.Join(q.runner.logsDir, id+".log")
	now := core.NowUTC()
	job := &core.Job{
		ID: id, ServiceID: spec.ServiceID, ScheduleID: spec.ScheduleID, ProviderID: spec.ProviderID,
		Kind: spec.Kind, Status: core.JobQueued, CommitSHA: spec.CommitSHA, ImageTag: spec.ImageTag,
		LogPath: logPath, CreatedAt: now,
	}
	if err := q.runner.db.CreateJob(parentCtx, job); err != nil {
		return nil, err
	}
	ret := *job
	// Detach from caller request cancellation so queued deploys survive HTTP disconnects.
	_, cancel := context.WithCancel(context.Background())
	item := &queueItem{jobID: id, job: job, fn: fn, redactor: spec.Redactor, cancelFn: cancel}

	var superseded *core.Job
	q.mu.Lock()
	sq := q.queues[spec.ServiceID]
	if sq == nil {
		sq = &serviceQueue{}
		q.queues[spec.ServiceID] = sq
	}
	if sq.pending != nil {
		old := sq.pending
		old.canceled = true
		old.cancelFn()
		superseded = old.job
	}
	sq.pending = item
	if !sq.running {
		sq.running = true
		go q.drain(spec.ServiceID, sq)
	}
	q.mu.Unlock()
	if superseded != nil {
		q.markCancelled(superseded)
	}
	return &ret, nil
}

func (q *Queue) markCancelled(job *core.Job) {
	code := int64(-1)
	job.Status = core.JobCancelled
	job.ExitCode = &code
	job.FinishedAt = core.NowUTC()
	entry := Line{Seq: 1, TS: job.FinishedAt, Stream: "stderr", Line: "superseded by newer queued deployment"}
	if raw, err := json.Marshal(entry); err == nil {
		_ = os.WriteFile(job.LogPath, append(raw, '\n'), 0o600)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = q.runner.db.UpdateJob(ctx, job)
	q.runner.fireEvent("job.finished", *job)
}

func (q *Queue) drain(serviceID string, sq *serviceQueue) {
	for {
		q.mu.Lock()
		item := sq.pending
		sq.pending = nil
		if item == nil {
			sq.running = false
			delete(q.queues, serviceID)
			q.mu.Unlock()
			return
		}
		q.mu.Unlock()
		if item.canceled {
			continue
		}
		q.execute(item)
	}
}

func (q *Queue) execute(item *queueItem) {
	defer item.cancelFn()
	f, err := os.OpenFile(item.job.LogPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		code := int64(1)
		item.job.Status = core.JobFailed
		item.job.ExitCode = &code
		item.job.FinishedAt = core.NowUTC()
		_ = q.runner.db.UpdateJob(context.Background(), item.job)
		return
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	item.job.Status = core.JobRunning
	item.job.StartedAt = core.NowUTC()
	_ = q.runner.db.UpdateJob(context.Background(), item.job)

	aj := &activeJob{id: item.job.ID, cancel: cancel, done: make(chan struct{}), file: f, redactor: item.redactor, subs: make(map[*subscriber]struct{})}
	q.runner.mu.Lock()
	q.runner.active[item.job.ID] = aj
	q.runner.mu.Unlock()
	q.runner.fireEvent("job.started", *item.job)

	defer func() {
		aj.finish()
		cancel()
		q.runner.mu.Lock()
		delete(q.runner.active, item.job.ID)
		q.runner.mu.Unlock()
	}()

	code, runErr := item.fn(jobCtx, aj.emit, item.job)
	status := core.JobSucceeded
	switch {
	case jobCtx.Err() != nil:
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
	item.job.Status = status
	item.job.ExitCode = &code
	item.job.FinishedAt = core.NowUTC()
	uCtx, uCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer uCancel()
	_ = q.runner.db.UpdateJob(uCtx, item.job)
	q.runner.fireEvent("job.finished", *item.job)
}

// CancelQueued lets callers cancel a pending (not-yet-running) queued job as well.
func (q *Queue) CancelQueued(jobID string) bool {
	var cancelled *core.Job
	q.mu.Lock()
	for _, sq := range q.queues {
		if sq.pending != nil && sq.pending.jobID == jobID {
			old := sq.pending
			sq.pending = nil
			old.canceled = true
			old.cancelFn()
			cancelled = old.job
			break
		}
	}
	q.mu.Unlock()
	if cancelled != nil {
		q.markCancelled(cancelled)
		return true
	}
	return false
}
