package cron

import (
	"context"
	"fmt"
	"time"

	"engine/backup"
	"engine/core"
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
	switch sc.Kind {
	case "backup", "state":
		bCtx := ctx
		var cancel context.CancelFunc
		if sc.Timeout > 0 {
			bCtx, cancel = context.WithTimeout(ctx, time.Duration(sc.Timeout)*time.Second)
			defer cancel()
		}
		j, err := backup.Run(bCtx, e.db, e.cipher, e.runner, e.cfgPath, e.keyPath, e.backupsDir, sc.ServiceID, sc.ProviderID, sc.ID, sc.Kind, sc.Encrypt, false, sc.Retention)
		sc.LastRunAt = core.NowUTC()
		if err != nil {
			sc.LastStatus = core.JobFailed
		} else {
			sc.LastStatus = core.JobSucceeded
		}
		_ = e.db.UpdateSchedule(ctx, sc)
		return j, err
	case "exec", "oneoff":
		timeout := time.Duration(sc.Timeout) * time.Second
		if timeout <= 0 {
			timeout = 300 * time.Second
		}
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
				proj, pErr := e.db.GetProject(rCtx, svc.ProjectID)
				netName := ""
				if pErr == nil {
					netName = proj.Network
				}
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
