package system

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/host"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/notify"
)

type Collector struct {
	db      *core.DB
	docker  *docker.Client
	notify  *notify.Dispatcher
	dataDir string
	mu      sync.Mutex
	lastMsg time.Time
	cancel  context.CancelFunc
	wg      sync.WaitGroup
}

func NewCollector(db *core.DB, dkr *docker.Client, n *notify.Dispatcher, dataDir string) *Collector {
	return &Collector{db: db, docker: dkr, notify: n, dataDir: dataDir}
}

func (c *Collector) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	c.cancel = cancel
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		c.Collect(ctx)
		sTick := time.NewTicker(60 * time.Second)
		pTick := time.NewTicker(1 * time.Hour)
		defer sTick.Stop()
		defer pTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sTick.C:
				c.Collect(ctx)
			case <-pTick.C:
				_, _ = c.Prune(ctx, 24*time.Hour)
			}
		}
	}()
}

func (c *Collector) Stop() {
	if c.cancel != nil {
		c.cancel()
	}
	c.wg.Wait()
}

func (c *Collector) Collect(ctx context.Context) {
	id, err := crypto.NewID()
	if err != nil {
		return
	}
	m := &core.Metric{ID: id, RecordedAt: core.NowUTC()}
	if p, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(p) > 0 {
		m.CPU = p[0]
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		m.MemUsed, m.MemLimit = int64(vm.Used), int64(vm.Total)
	}
	var rootPct, dataPct float64
	if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
		m.DiskUsed, m.DiskTotal = int64(du.Used), int64(du.Total)
		rootPct = du.UsedPercent
	}
	if c.dataDir != "" {
		if du, err := disk.UsageWithContext(ctx, c.dataDir); err == nil && du != nil {
			dataPct = du.UsedPercent
		}
	}
	if ios, err := psnet.IOCountersWithContext(ctx, false); err == nil && len(ios) > 0 {
		m.NetRx, m.NetTx = int64(ios[0].BytesRecv), int64(ios[0].BytesSent)
	}
	_ = c.db.CreateMetric(ctx, m)
	if high := max(rootPct, dataPct); high > 85 && c.notify != nil {
		c.mu.Lock()
		if time.Since(c.lastMsg) >= 30*time.Minute {
			c.lastMsg = time.Now()
			c.notify.Emit(notify.DiskHigh, "High disk usage", fmt.Sprintf("Usage %.1f%% (>85%%)", high), nil)
		}
		c.mu.Unlock()
	}
}

func (c *Collector) Prune(ctx context.Context, age time.Duration) (int64, error) {
	return c.db.PruneMetricsBefore(ctx, time.Now().UTC().Add(-age).Format("2006-01-02T15:04:05.000Z"))
}

func (c *Collector) History(ctx context.Context, serviceID, rangeStr string) ([]core.Metric, error) {
	dur := 24 * time.Hour
	switch strings.ToLower(strings.TrimSpace(rangeStr)) {
	case "1h":
		dur = time.Hour
	case "6h":
		dur = 6 * time.Hour
	case "12h":
		dur = 12 * time.Hour
	}
	return c.db.ListMetrics(ctx, serviceID, time.Now().UTC().Add(-dur).Format("2006-01-02T15:04:05.000Z"))
}

func StreamTelemetry(ctx context.Context, db *core.DB, dkr *docker.Client, w http.ResponseWriter, extra ...func() map[string]any) error {
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ctrl := http.NewResponseController(w)
	var prevRx, prevTx uint64
	var prevAt time.Time
	emit := func() error {
		now := time.Now().UTC()
		snap := map[string]any{"event": "telemetry", "ts": core.NowUTC()}
		for _, fn := range extra {
			if fn == nil {
				continue
			}
			for k, v := range fn() {
				snap[k] = v
			}
		}
		if p, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(p) > 0 {
			snap["cpu"] = p[0]
		}
		if ld, err := load.AvgWithContext(ctx); err == nil && ld != nil {
			snap["load"] = map[string]any{"load1": ld.Load1, "load5": ld.Load5, "load15": ld.Load15}
		}
		if up, err := host.UptimeWithContext(ctx); err == nil && up > 0 {
			snap["uptime_sec"] = up
		}
		if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
			snap["mem"] = map[string]any{"used": vm.Used, "total": vm.Total, "pct": vm.UsedPercent}
		}
		if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
			snap["disk"] = map[string]any{"used": du.Used, "total": du.Total, "pct": du.UsedPercent}
		}
		if ios, err := psnet.IOCountersWithContext(ctx, false); err == nil && len(ios) > 0 {
			rx, tx := ios[0].BytesRecv, ios[0].BytesSent
			var rxRate, txRate float64
			if !prevAt.IsZero() {
				if dt := now.Sub(prevAt).Seconds(); dt > 0 && rx >= prevRx && tx >= prevTx {
					rxRate = float64(rx-prevRx) / dt
					txRate = float64(tx-prevTx) / dt
				}
			}
			prevRx, prevTx, prevAt = rx, tx, now
			snap["net"] = map[string]any{"rx_bytes": rx, "tx_bytes": tx, "rx_rate": rxRate, "tx_rate": txRate}
		}
		if js, err := db.ListJobs(ctx, "", "", 20); err == nil {
			var active []core.Job
			for _, j := range js {
				if j.Status == core.JobRunning || j.Status == core.JobQueued {
					active = append(active, j)
				}
			}
			snap["active_jobs"] = active
		}
		if dkr != nil {
			if cl, err := dkr.List(ctx, true); err == nil {
				snap["docker_active"] = true
				states := make([]map[string]any, 0, len(cl.Items))
				for _, c := range cl.Items {
					states = append(states, map[string]any{"id": c.ID, "state": c.State, "status": c.Status})
				}
				snap["containers"] = states
			} else {
				snap["docker_active"] = false
			}
		}
		b, _ := json.Marshal(snap)
		if _, err := w.Write(append(b, '\n')); err != nil {
			return err
		}
		_ = ctrl.Flush()
		return nil
	}
	if err := emit(); err != nil {
		return nil
	}
	t := time.NewTicker(1 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
			if err := emit(); err != nil {
				return nil
			}
		}
	}
}
