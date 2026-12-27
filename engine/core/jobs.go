package core

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const (
	JobQueued    = "queued"
	JobRunning   = "running"
	JobSucceeded = "succeeded"
	JobFailed    = "failed"
	JobCancelled = "cancelled"
)

type Job struct {
	ID            string `json:"id"`
	ServiceID     string `json:"service_id,omitempty"`
	ScheduleID    string `json:"schedule_id,omitempty"`
	ProviderID    string `json:"provider_id,omitempty"`
	Kind          string `json:"kind"` // deploy, rollback, backup, restore, cron, prune, install
	Status        string `json:"status"`
	QueuePosition int    `json:"queue_position,omitempty"`
	CommitSHA     string `json:"commit_sha,omitempty"`
	ImageTag      string `json:"image_tag,omitempty"`
	ArtifactKey   string `json:"artifact_key,omitempty"`
	SizeBytes     int64  `json:"size_bytes"`
	SHA256        string `json:"sha256,omitempty"`
	ExitCode      *int64 `json:"exit_code,omitempty"`
	LogPath       string `json:"log_path"`
	CreatedAt     string `json:"created_at"`
	StartedAt     string `json:"started_at,omitempty"`
	FinishedAt    string `json:"finished_at,omitempty"`
}

const jobCols = `id, service_id, schedule_id, provider_id, kind, status, commit_sha, image_tag,
	artifact_key, size_bytes, sha256, exit_code, log_path, created_at, started_at, finished_at`

func scanJob(sc interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var svcID, schedID, provID, sha, img, art, sum, startedAt, finishedAt sql.NullString
	var exitCode sql.NullInt64
	if err := sc.Scan(
		&j.ID, &svcID, &schedID, &provID, &j.Kind, &j.Status, &sha, &img,
		&art, &j.SizeBytes, &sum, &exitCode, &j.LogPath, &j.CreatedAt, &startedAt, &finishedAt,
	); err != nil {
		return nil, err
	}
	j.ServiceID = svcID.String
	j.ScheduleID = schedID.String
	j.ProviderID = provID.String
	j.CommitSHA = sha.String
	j.ImageTag = img.String
	j.ArtifactKey = art.String
	j.SHA256 = sum.String
	if exitCode.Valid {
		v := exitCode.Int64
		j.ExitCode = &v
	}
	j.StartedAt = startedAt.String
	j.FinishedAt = finishedAt.String
	return &j, nil
}

func (d *DB) CreateJob(ctx context.Context, j *Job) error {
	if j.CreatedAt == "" {
		j.CreatedAt = NowUTC()
	}
	_, err := d.sql.ExecContext(ctx, `INSERT INTO jobs (`+jobCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		j.ID, nullString(j.ServiceID), nullString(j.ScheduleID), nullString(j.ProviderID),
		j.Kind, j.Status, nullString(j.CommitSHA), nullString(j.ImageTag),
		nullString(j.ArtifactKey), j.SizeBytes, nullString(j.SHA256), nullInt64(j.ExitCode),
		j.LogPath, j.CreatedAt, nullString(j.StartedAt), nullString(j.FinishedAt),
	)
	if err != nil {
		return fmt.Errorf("create job: %w", err)
	}
	return nil
}

func (d *DB) GetJob(ctx context.Context, id string) (*Job, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id = ?`, id)
	j, err := scanJob(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	return j, err
}

func (d *DB) ListJobs(ctx context.Context, serviceID, kind string, limit int) ([]Job, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT ` + jobCols + ` FROM jobs WHERE 1=1`
	var args []any
	if serviceID != "" {
		q += ` AND service_id = ?`
		args = append(args, serviceID)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	q += ` ORDER BY created_at DESC, id ASC LIMIT ?`
	args = append(args, limit)
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

func (d *DB) UpdateJob(ctx context.Context, j *Job) error {
	res, err := d.sql.ExecContext(ctx, `
		UPDATE jobs SET status = ?, commit_sha = ?, image_tag = ?, artifact_key = ?,
		       size_bytes = ?, sha256 = ?, exit_code = ?, started_at = ?, finished_at = ?
		WHERE id = ?`,
		j.Status, nullString(j.CommitSHA), nullString(j.ImageTag), nullString(j.ArtifactKey),
		j.SizeBytes, nullString(j.SHA256), nullInt64(j.ExitCode), nullString(j.StartedAt), nullString(j.FinishedAt), j.ID,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update job")
}

func (d *DB) UpdateJobStatus(ctx context.Context, id, status string, exitCode *int64, finishedAt string) error {
	res, err := d.sql.ExecContext(ctx, `
		UPDATE jobs SET status = ?, exit_code = COALESCE(?, exit_code), finished_at = CASE WHEN ? != '' THEN ? ELSE finished_at END WHERE id = ?`,
		status, nullInt64(exitCode), finishedAt, finishedAt, id,
	)
	if err != nil {
		return err
	}
	return checkAffected(res, "update job status")
}

func (d *DB) FailStaleJobs(ctx context.Context) (int64, error) {
	res, err := d.sql.ExecContext(ctx, `UPDATE jobs SET status = ?, exit_code = -1, finished_at = ? WHERE status IN (?, ?)`,
		JobFailed, NowUTC(), JobQueued, JobRunning,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ReconcileJobsOnRestart fails interrupted running jobs (all kinds) and non-deploy queued jobs,
// while preserving queued deploy/rollback jobs so the persistent FIFO queue worker can resume them.
func (d *DB) ReconcileJobsOnRestart(ctx context.Context) (int64, error) {
	now := NowUTC()
	res, err := d.sql.ExecContext(ctx, `
		UPDATE jobs
		SET status = ?, exit_code = -1, finished_at = ?
		WHERE status = ? OR (status = ? AND kind NOT IN ('deploy', 'rollback'))`,
		JobFailed, now, JobRunning, JobQueued,
	)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

// ListQueuedDeployJobs returns all queued deploy/rollback jobs in strict FIFO order.
func (d *DB) ListQueuedDeployJobs(ctx context.Context) ([]Job, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT `+jobCols+` FROM jobs
		WHERE status = ? AND kind IN ('deploy', 'rollback')
		ORDER BY created_at ASC, rowid ASC`, JobQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// QueuePositions returns 1-based FIFO positions for all queued deploy/rollback jobs.
func (d *DB) QueuePositions(ctx context.Context) (map[string]int, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT id FROM jobs
		WHERE status = ? AND kind IN ('deploy', 'rollback')
		ORDER BY created_at ASC, rowid ASC`, JobQueued)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]int)
	pos := 1
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = pos
		pos++
	}
	return out, rows.Err()
}

func (d *DB) DeleteJob(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM jobs WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete job")
}

func (d *DB) ListServiceImages(ctx context.Context, serviceID string) ([]Job, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT `+jobCols+` FROM jobs
		WHERE service_id = ? AND kind IN ('deploy','rollback') AND status = ? AND image_tag IS NOT NULL AND image_tag != ''
		ORDER BY created_at DESC, id ASC`, serviceID, JobSucceeded)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}
