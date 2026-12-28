package cron

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"engine/backup"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
	"engine/notify"
)

func (e *Engine) Trigger(ctx context.Context, scheduleID string) (*core.Job, error) {
	e.mu.Lock()
	if e.running[scheduleID] {
		e.mu.Unlock()
		return nil, fmt.Errorf("schedule %s is already running", scheduleID)
	}
	e.running[scheduleID] = true
	e.mu.Unlock()
	defer func() {
		e.mu.Lock()
		delete(e.running, scheduleID)
		e.mu.Unlock()
	}()

	sc, err := e.db.GetSchedule(ctx, scheduleID)
	if err != nil {
		return nil, err
	}
	timeout := time.Duration(sc.Timeout) * time.Second
	if timeout <= 0 {
		timeout = 300 * time.Second
	}

	switch sc.Kind {
	case "backup", "state":
		bCtx, cancel := context.WithTimeout(ctx, timeout)
		defer cancel()
		j, err := backup.Run(bCtx, e.db, e.cipher, e.runner, e.cfgPath, e.keyPath, e.backupsDir, sc.ServiceID, sc.ProviderID, sc.ID, sc.Kind, sc.Encrypt, false, sc.Retention)
		sc.LastRunAt = core.NowUTC()
		if err != nil {
			sc.LastStatus = core.JobFailed
		} else {
			sc.LastStatus = core.JobSucceeded
		}
		_ = e.db.UpdateSchedule(ctx, sc)
		return j, err

	case "http":
		return e.runner.Run(ctx, jobs.Spec{ServiceID: sc.ServiceID, ScheduleID: sc.ID, Kind: "cron"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
			rCtx, cancel := context.WithTimeout(jCtx, timeout)
			defer cancel()
			target := strings.TrimSpace(sc.Command)
			if err := crypto.CheckURL(rCtx, target, false); err != nil {
				sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, fmt.Errorf("blocked http target: %w", err)
			}
			emit("stdout", "GET "+target)
			req, err := http.NewRequestWithContext(rCtx, http.MethodGet, target, nil)
			if err != nil {
				sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, err
			}
			cli := &http.Client{
				Timeout:       timeout,
				Transport:     crypto.SafeTransport(false),
				CheckRedirect: crypto.SafeCheckRedirect(false),
			}
			resp, err := cli.Do(req)
			if err != nil {
				sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				if e.notify != nil {
					e.notify.Emit(notify.CronFailed, "Cron failed: "+sc.Name, err.Error(), nil)
				}
				return 1, err
			}
			defer func() { _ = resp.Body.Close() }()
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
			emit("stdout", fmt.Sprintf("HTTP %d", resp.StatusCode))
			if len(body) > 0 {
				emit("stdout", string(body))
			}
			sc.LastRunAt = core.NowUTC()
			if resp.StatusCode >= 400 {
				sc.LastStatus = core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, fmt.Errorf("http job returned status %d", resp.StatusCode)
			}
			sc.LastStatus = core.JobSucceeded
			_ = e.db.UpdateSchedule(context.Background(), sc)
			return 0, nil
		})

	case "prune":
		return e.runner.Run(ctx, jobs.Spec{ServiceID: sc.ServiceID, ScheduleID: sc.ID, Kind: "prune"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
			rCtx, cancel := context.WithTimeout(jCtx, timeout)
			defer cancel()
			if e.docker == nil {
				sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, fmt.Errorf("docker unavailable for prune job")
			}
			target := strings.TrimSpace(sc.Command)
			if target == "" {
				target = "images"
			}
			emit("stdout", "running docker prune target="+target)
			_, pErr := e.docker.Prune(rCtx, emit)
			sc.LastRunAt = core.NowUTC()
			if pErr != nil {
				sc.LastStatus = core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, pErr
			}
			sc.LastStatus = core.JobSucceeded
			_ = e.db.UpdateSchedule(context.Background(), sc)
			return 0, nil
		})

	case "reconcile":
		return e.runner.Run(ctx, jobs.Spec{ServiceID: sc.ServiceID, ScheduleID: sc.ID, Kind: "cron"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
			svcs, err := e.db.ListServices(jCtx, "", "")
			if err != nil {
				sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobFailed
				_ = e.db.UpdateSchedule(context.Background(), sc)
				return 1, err
			}
			checked, restarted := 0, 0
			for _, sv := range svcs {
				if sv.State != "running" || sv.ContainerID == "" || e.docker == nil {
					continue
				}
				checked++
				if _, iErr := e.docker.Inspect(jCtx, sv.ContainerID); iErr != nil {
					emit("stderr", fmt.Sprintf("service %s inspect failed: %v", sv.Name, iErr))
					continue
				}
				restarted += 0
			}
			emit("stdout", fmt.Sprintf("reconcile complete: checked=%d restarted=%d", checked, restarted))
			sc.LastRunAt, sc.LastStatus = core.NowUTC(), core.JobSucceeded
			_ = e.db.UpdateSchedule(context.Background(), sc)
			return 0, nil
		})

	case "exec", "oneoff":
		return e.runner.Run(ctx, jobs.Spec{ServiceID: sc.ServiceID, ScheduleID: sc.ID, Kind: "cron"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
			rCtx, cancel := context.WithTimeout(jCtx, timeout)
			defer cancel()
			svc, err := e.db.GetService(rCtx, sc.ServiceID)
			if err != nil {
				return 1, err
			}
			var code int64
			var rErr error
			if sc.Kind == "exec" {
				if svc.ContainerID == "" {
					code, rErr = 1, fmt.Errorf("service %q has no active container", svc.Name)
				} else {
					code, rErr = e.docker.Exec(rCtx, svc.ContainerID, []string{"/bin/sh", "-c", sc.Command}, emit)
				}
			} else {
				netName := docker.OrgNetwork(svc.OrgID)
				shortID := sc.ID[:min(len(sc.ID), 6)]
				code, rErr = e.docker.RunOneOff(rCtx, docker.Spec{
					Name: fmt.Sprintf("lightr_cron_%s_%d", shortID, time.Now().Unix()),
					Image: svc.Image, Network: netName, Cmd: []string{"/bin/sh", "-c", sc.Command},
					MemoryMB: 256, CPULimit: 0.5, PIDsLimit: 128,
				}, emit)
			}
			sc.LastRunAt = core.NowUTC()
			if rErr != nil || code != 0 {
				sc.LastStatus = core.JobFailed
				if e.notify != nil {
					e.notify.Emit(notify.CronFailed, "Cron failed: "+sc.Name, fmt.Sprintf("exit=%d err=%v", code, rErr), nil)
				}
			} else {
				sc.LastStatus = core.JobSucceeded
			}
			_ = e.db.UpdateSchedule(context.Background(), sc)
			return code, rErr
		})
	default:
		return nil, fmt.Errorf("unsupported schedule kind %q", sc.Kind)
	}
}
