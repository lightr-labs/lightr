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

// JobFunc executes a queued deploy/build job and returns its exit code and error.
type JobFunc func(ctx context.Context, emit Emit, job *core.Job) (int64, error)

// Rebuilder reconstructs a JobFunc for persisted queued jobs loaded after an engine restart.
type Rebuilder func(ctx context.Context, job *core.Job) (JobFunc, error)

type queueItem struct {
	jobID    string
	job      *core.Job
	fn       JobFunc
	redactor *crypto.Redactor
	canceled bool
}

// Queue is a strict single-worker (concurrency = 1), SQLite-backed FIFO deploy/build queue.
// When a deploy is actively running, additional deploys persist in `queued` state and execute
// strictly in FIFO order once the active job finishes (succeeded, failed, or canceled).
type Queue struct {
	runner        *Runner
	mu            sync.Mutex
	items         []*queueItem
	runningJobID  string
	runningSvcID  string
	workerRunning bool
	rebuilder     Rebuilder
}

func NewQueue(runner *Runner) *Queue {
	return &Queue{runner: runner}
}

// SetRebuilder registers a callback to rebuild executable deploy functions for jobs recovered
// from SQLite after an engine restart.
func (q *Queue) SetRebuilder(fn Rebuilder) {
	q.mu.Lock()
	q.rebuilder = fn
	q.mu.Unlock()
}

// Enqueue persists a job in `queued` state and appends it to the global FIFO queue.
// Never cancels or supersedes earlier queued jobs.
func (q *Queue) Enqueue(parentCtx context.Context, spec Spec, fn JobFunc) (*core.Job, error) {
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
	item := &queueItem{jobID: id, job: job, fn: fn, redactor: spec.Redactor}
	ret := *job

	q.mu.Lock()
	q.items = append(q.items, item)
	var pos int
	if !q.workerRunning {
		pos = 0
		q.workerRunning = true
		go q.worker()
	} else if q.runningJobID == "" {
		// Worker goroutine is scheduled to pop q.items[0] immediately.
		pos = len(q.items) - 1
	} else {
		pos = len(q.items)
	}
	q.mu.Unlock()

	ret.QueuePosition = pos
	return &ret, nil
}

// Recover loads any persisted `queued` deploy/rollback jobs from SQLite in strict FIFO order
// and starts the single worker goroutine so queued work resumes automatically after a restart.
func (q *Queue) Recover(ctx context.Context) (int, error) {
	persisted, err := q.runner.db.ListQueuedDeployJobs(ctx)
	if err != nil {
		return 0, err
	}
	added := 0
	q.mu.Lock()
	existing := make(map[string]bool, len(q.items)+1)
	if q.runningJobID != "" {
		existing[q.runningJobID] = true
	}
	for _, it := range q.items {
		existing[it.jobID] = true
	}
	for i := range persisted {
		j := persisted[i]
		if existing[j.ID] {
			continue
		}
		jCopy := j
		q.items = append(q.items, &queueItem{jobID: jCopy.ID, job: &jCopy})
		existing[jCopy.ID] = true
		added++
	}
	if len(q.items) > 0 && !q.workerRunning {
		q.workerRunning = true
		go q.worker()
	}
	q.mu.Unlock()
	return added, nil
}

// Position returns the 1-based FIFO position of jobID among waiting queued jobs, or 0 if not waiting.
func (q *Queue) Position(jobID string) int {
	if q == nil || jobID == "" {
		return 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	offset := 1
	if q.runningJobID == "" && q.workerRunning {
		offset = 0
	}
	for i, it := range q.items {
		if it.jobID == jobID {
			if i+offset <= 0 {
				return 0
			}
			return i + offset
		}
	}
	return 0
}

// Positions returns a snapshot map of waiting jobID -> 1-based FIFO position.
func (q *Queue) Positions() map[string]int {
	out := make(map[string]int)
	if q == nil {
		return out
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	offset := 1
	if q.runningJobID == "" && q.workerRunning {
		offset = 0
	}
	for i, it := range q.items {
		if pos := i + offset; pos > 0 {
			out[it.jobID] = pos
		}
	}
	return out
}

// PendingForService returns the earliest waiting queued job ID and its global 1-based queue position.
func (q *Queue) PendingForService(serviceID string) (string, int) {
	if q == nil || serviceID == "" {
		return "", 0
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	offset := 1
	if q.runningJobID == "" && q.workerRunning {
		offset = 0
	}
	for i, it := range q.items {
		if it.job != nil && it.job.ServiceID == serviceID {
			if pos := i + offset; pos > 0 {
				return it.jobID, pos
			}
		}
	}
	return "", 0
}

// IsBusy reports whether a deploy/build job is currently executing or waiting in the queue.
func (q *Queue) IsBusy() bool {
	if q == nil {
		return false
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.runningJobID != "" || len(q.items) > 0
}

func (q *Queue) worker() {
	for {
		q.mu.Lock()
		if len(q.items) == 0 {
			q.runningJobID = ""
			q.runningSvcID = ""
			q.workerRunning = false
			q.mu.Unlock()
			return
		}
		item := q.items[0]
		q.items[0] = nil
		q.items = q.items[1:]
		if item.canceled {
			q.mu.Unlock()
			continue
		}
		q.runningJobID = item.jobID
		if item.job != nil {
			q.runningSvcID = item.job.ServiceID
		}
		reb := q.rebuilder
		q.mu.Unlock()

		q.execute(item, reb)

		q.mu.Lock()
		q.runningJobID = ""
		q.runningSvcID = ""
		q.mu.Unlock()
	}
}

func (q *Queue) markCancelled(job *core.Job, reason string) {
	code := int64(-1)
	job.Status = core.JobCancelled
	job.ExitCode = &code
	job.FinishedAt = core.NowUTC()
	if reason == "" {
		reason = "canceled while queued"
	}
	entry := Line{Seq: 1, TS: job.FinishedAt, Stream: "stderr", Line: reason}
	if raw, err := json.Marshal(entry); err == nil {
		_ = os.WriteFile(job.LogPath, append(raw, '\n'), 0o600)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = q.runner.db.UpdateJob(ctx, job)
	q.runner.fireEvent("job.finished", *job)
}

func (q *Queue) execute(item *queueItem, reb Rebuilder) {
	f, err := os.OpenFile(item.job.LogPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		code := int64(1)
		item.job.Status = core.JobFailed
		item.job.ExitCode = &code
		item.job.FinishedAt = core.NowUTC()
		_ = q.runner.db.UpdateJob(context.Background(), item.job)
		q.runner.fireEvent("job.finished", *item.job)
		return
	}
	// Detach from caller HTTP request cancellation so queued deploys survive disconnects.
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

	fn := item.fn
	if fn == nil {
		if reb == nil {
			code := int64(1)
			aj.emit("stderr", "[stage:error] queue recovery handler unavailable")
			item.job.Status = core.JobFailed
			item.job.ExitCode = &code
			item.job.FinishedAt = core.NowUTC()
			_ = q.runner.db.UpdateJob(context.Background(), item.job)
			q.runner.fireEvent("job.finished", *item.job)
			return
		}
		rebuilt, rErr := reb(jobCtx, item.job)
		if rErr != nil {
			code := int64(1)
			aj.emit("stderr", "[stage:error] queue recovery failed: "+rErr.Error())
			item.job.Status = core.JobFailed
			item.job.ExitCode = &code
			item.job.FinishedAt = core.NowUTC()
			_ = q.runner.db.UpdateJob(context.Background(), item.job)
			q.runner.fireEvent("job.finished", *item.job)
			return
		}
		fn = rebuilt
	}

	aj.emit("stdout", fmt.Sprintf("[stage:start] starting %s job %s", item.job.Kind, item.job.ID[:min(len(item.job.ID), 8)]))
	code, runErr := fn(jobCtx, aj.emit, item.job)
	status := core.JobSucceeded
	switch {
	case jobCtx.Err() != nil:
		status = core.JobCancelled
		aj.emit("stderr", "[stage:cancelled] job cancelled")
		if code == 0 {
			code = -1
		}
	case runErr != nil || code != 0:
		status = core.JobFailed
		if runErr != nil {
			aj.emit("stderr", "[stage:error] "+runErr.Error())
		} else {
			aj.emit("stderr", fmt.Sprintf("[stage:error] job exited with code %d", code))
		}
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

// CancelQueued removes a pending (not-yet-running) queued job from the FIFO queue
// without affecting the currently running job or other queued items.
func (q *Queue) CancelQueued(jobID string) bool {
	var cancelled *core.Job
	q.mu.Lock()
	for i, it := range q.items {
		if it.jobID == jobID {
			it.canceled = true
			cancelled = it.job
			q.items = append(q.items[:i], q.items[i+1:]...)
			break
		}
	}
	q.mu.Unlock()
	if cancelled != nil {
		q.markCancelled(cancelled, "canceled while queued")
		return true
	}
	// Handle persisted queued rows that may not be loaded in memory yet.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if j, err := q.runner.db.GetJob(ctx, jobID); err == nil && j.Status == core.JobQueued {
		q.markCancelled(j, "canceled while queued")
		return true
	}
	return false
}
