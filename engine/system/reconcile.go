package system

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/go-co-op/gocron/v2"

	"engine/caddy"
	"engine/core"
	"engine/docker"
)

// Reconciler executes reboot-safe service recovery, refreshes shifted container bridge IPs,
// syncs Caddy with retry backoff, and watches Caddy every 30s for lost in-memory config drift.
type Reconciler struct {
	db     *core.DB
	docker *docker.Client
	caddy  *caddy.Client
	sched  gocron.Scheduler
	mu     sync.Mutex
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewReconciler(db *core.DB, dkr *docker.Client, c *caddy.Client) (*Reconciler, error) {
	s, err := gocron.NewScheduler()
	if err != nil {
		return nil, err
	}
	return &Reconciler{db: db, docker: dkr, caddy: c, sched: s}, nil
}

func (r *Reconciler) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	r.cancel = cancel
	r.wg.Add(2)
	go func() {
		defer r.wg.Done()
		sc, c := context.WithTimeout(ctx, 20*time.Second)
		defer c()
		if r.caddy != nil {
			if err := r.caddy.SyncWithRetry(sc, 5); err != nil {
				slog.Warn("initial caddy sync failed", "err", err)
			}
		}
	}()
	go func() {
		defer r.wg.Done()
		delay := 500 * time.Millisecond
		for {
			if r.docker != nil && r.docker.Ping(ctx) == nil {
				r.Once(ctx)
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(delay):
			}
			if delay < 10*time.Second {
				delay *= 2
			}
		}
	}()
	_, _ = r.sched.NewJob(gocron.DurationJob(5*time.Minute), gocron.NewTask(func() { r.Once(ctx) }))
	_, _ = r.sched.NewJob(gocron.DurationJob(30*time.Second), gocron.NewTask(func() {
		if r.caddy == nil {
			return
		}
		if resynced, err := r.caddy.DriftCheck(ctx); err != nil {
			slog.Warn("caddy drift check failed", "err", err)
		} else if resynced {
			slog.Info("caddy drift detected and re-synced automatically")
		}
	}))
	r.sched.Start()
}

func (r *Reconciler) Stop() {
	if r.cancel != nil {
		r.cancel()
	}
	if r.sched != nil {
		_ = r.sched.Shutdown()
	}
	r.wg.Wait()
}

func (r *Reconciler) Once(ctx context.Context) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.docker == nil || r.docker.Ping(ctx) != nil {
		return
	}
	if svcs, err := r.db.ListServices(ctx, "", ""); err == nil {
		if sorted, sErr := core.SortDeps(svcs); sErr == nil {
			svcs = sorted
		} else {
			slog.Warn("dependency sort failed; falling back to stored order", "err", sErr)
		}
		for i := range svcs {
			s := &svcs[i]
			if s.State != "running" {
				continue
			}
			netName := docker.OrgNetwork(s.OrgID)
			updated := false
			if s.ContainerID != "" {
				if insp, err := r.docker.Inspect(ctx, s.ContainerID); err == nil {
					if insp.Container.State != nil {
						st := insp.Container.State
						mapped, detail := docker.MapContainerState(
							st.Running, st.Restarting, st.OOMKilled,
							string(st.Status), insp.Container.RestartCount, st.ExitCode,
						)
						if mapped == "stopped" {
							_ = r.docker.Start(ctx, s.ContainerID)
						} else if mapped != s.State {
							slog.Info("updated honest container state", "service", s.Name, "old", s.State, "new", mapped, "detail", detail)
							s.State = mapped
							updated = true
						}
					}
					// Critical reboot recovery: re-read fresh bridge IP because Docker IPs can change after reboot.
					if cip, _, err := r.docker.BridgeIP(ctx, s.ContainerID, netName); err == nil && cip != "" && cip != s.ContainerIP {
						slog.Info("refreshed container bridge IP after reboot", "service", s.Name, "old_ip", s.ContainerIP, "new_ip", cip)
						s.ContainerIP = cip
						updated = true
					}
				}
			}
			// Also refresh every replica container IP in service_replicas after reboot.
			if reps := core.ParseReplicas(s.ReplicasJSON); len(reps) > 0 {
				repChanged := false
				for j := range reps {
					if reps[j].ID == "" {
						continue
					}
					if insp, err := r.docker.Inspect(ctx, reps[j].ID); err == nil {
						if insp.Container.State != nil && !insp.Container.State.Running {
							_ = r.docker.Start(ctx, reps[j].ID)
						}
						if cip, _, err := r.docker.BridgeIP(ctx, reps[j].ID, netName); err == nil && cip != "" && cip != reps[j].IP {
							reps[j].IP = cip
							repChanged = true
						}
					}
				}
				if repChanged {
					if b, err := json.Marshal(reps); err == nil {
						s.ReplicasJSON = string(b)
						updated = true
					}
				}
			}
			if updated {
				_ = r.db.UpdateService(ctx, s)
			}
		}
	}
	if assigned, err := caddy.ReconcileAutoPreviewDomains(ctx, r.db); err != nil {
		slog.Warn("auto preview domain reconcile warning", "err", err)
	} else if assigned > 0 {
		slog.Info("auto-assigned missing preview domains", "count", assigned)
	}
	if r.caddy != nil {
		if err := r.caddy.SyncWithRetry(ctx, 4); err != nil {
			slog.Warn("caddy sync after reconcile failed", "err", err)
		}
	}
}
