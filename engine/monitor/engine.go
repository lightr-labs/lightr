package monitor

import (
	"context"
	"encoding/json"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	psnet "github.com/shirou/gopsutil/v4/net"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

// Engine runs native zero-bloat host/service monitoring, probes, alert tracking, and 7-day rollups.
type Engine struct {
	db      *core.DB
	docker  *docker.Client
	dataDir string
	tracker *Tracker

	mu      sync.Mutex
	probes  map[string]ProbeResult
	domains map[string]DomainSSL
	restart map[string]int
	prevRx  int64
	prevTx  int64
	prevAt  time.Time

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewEngine(db *core.DB, dkr *docker.Client, emit Emitter, dataDir string) *Engine {
	return &Engine{
		db:      db,
		docker:  dkr,
		dataDir: dataDir,
		tracker: NewTracker(emit),
		probes:  make(map[string]ProbeResult),
		domains: make(map[string]DomainSSL),
		restart: make(map[string]int),
	}
}

func (e *Engine) Tracker() *Tracker { return e.tracker }

func (e *Engine) Start(parent context.Context) {
	ctx, cancel := context.WithCancel(parent)
	e.cancel = cancel
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		e.Tick(ctx)
		sTick := time.NewTicker(60 * time.Second)
		rTick := time.NewTicker(1 * time.Hour)
		defer sTick.Stop()
		defer rTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-sTick.C:
				e.Tick(ctx)
			case <-rTick.C:
				_, _, _, _ = Rollup(ctx, e.db, time.Now(), 24*time.Hour, 7*24*time.Hour, 15*time.Minute)
			}
		}
	}()
}

func (e *Engine) Stop() {
	if e.cancel != nil {
		e.cancel()
	}
	e.wg.Wait()
}

func (e *Engine) Tick(ctx context.Context) {
	now := time.Now().UTC()
	th := LoadThresholds(ctx, e.db)
	e.sampleHost(ctx, th, now)
	e.sampleServices(ctx, th, now)
	e.sampleDomains(ctx, now)
}

func (e *Engine) sampleHost(ctx context.Context, th core.Thresholds, now time.Time) {
	id, err := crypto.NewID()
	if err != nil {
		return
	}
	m := &core.Metric{ID: id, Resolution: "raw", Healthy: true, RecordedAt: FormatTime(now)}
	if p, err := cpu.PercentWithContext(ctx, 0, false); err == nil && len(p) > 0 {
		m.CPU = p[0]
		e.tracker.Observe("host:cpu", "host", "Host CPU %", p[0], th.CPUWarnPct, th.BreachWindow, th.CooldownSec, now)
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		m.MemUsed, m.MemLimit = int64(vm.Used), int64(vm.Total)
		e.tracker.Observe("host:ram", "host", "Host RAM %", vm.UsedPercent, th.RAMWarnPct, th.BreachWindow, th.CooldownSec, now)
	}
	var rootPct, dataPct float64
	if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
		m.DiskUsed, m.DiskTotal = int64(du.Used), int64(du.Total)
		rootPct = du.UsedPercent
	}
	if e.dataDir != "" {
		if du, err := disk.UsageWithContext(ctx, e.dataDir); err == nil && du != nil {
			dataPct = du.UsedPercent
		}
	}
	if maxDisk := max(rootPct, dataPct); maxDisk > 0 {
		e.tracker.Observe("host:disk", "host", "Host Disk %", maxDisk, th.DiskWarnPct, th.BreachWindow, th.CooldownSec, now)
	}
	if ios, err := psnet.IOCountersWithContext(ctx, false); err == nil && len(ios) > 0 {
		rx, tx := int64(ios[0].BytesRecv), int64(ios[0].BytesSent)
		m.NetRx, m.NetTx = rx, tx
		e.mu.Lock()
		if !e.prevAt.IsZero() {
			dt := now.Sub(e.prevAt).Seconds()
			if dt > 0 && rx >= e.prevRx && tx >= e.prevTx {
				m.NetRxRate = float64(rx-e.prevRx) / dt
				m.NetTxRate = float64(tx-e.prevTx) / dt
			}
		}
		e.prevRx, e.prevTx, e.prevAt = rx, tx, now
		e.mu.Unlock()
	}
	_ = e.db.CreateMetric(ctx, m)
}

func (e *Engine) sampleServices(ctx context.Context, global core.Thresholds, now time.Time) {
	svcs, err := e.db.ListServices(ctx, "", "")
	if err != nil {
		return
	}
	active := make(map[string]bool, len(svcs))
	for _, sv := range svcs {
		if sv.State != "running" {
			continue
		}
		active[sv.ID] = true
		th := MergeThresholds(global, sv)
		pr := ProbeService(ctx, sv)
		e.mu.Lock()
		e.probes[sv.ID] = pr
		e.mu.Unlock()
		e.tracker.ObserveProbe(sv.ID, sv.Name, pr.Healthy, th.DownThreshold, pr.Detail, now)

		id, err := crypto.NewID()
		if err != nil {
			continue
		}
		m := &core.Metric{
			ID: id, ServiceID: sv.ID, Resolution: "raw",
			LatencyMS: pr.LatencyMS, Healthy: pr.Healthy, RecordedAt: FormatTime(now),
		}
		if e.docker != nil && sv.ContainerID != "" {
			if insp, err := e.docker.Inspect(ctx, sv.ContainerID); err == nil {
				m.Restarts = insp.Container.RestartCount
				e.mu.Lock()
				e.restart[sv.ID] = insp.Container.RestartCount
				e.mu.Unlock()
				if th.RestartLoopLimit > 0 {
					e.tracker.Observe("svc:"+sv.ID+":restarts", sv.Name, "Restart loop", float64(insp.Container.RestartCount), float64(th.RestartLoopLimit), 1, th.CooldownSec, now)
				}
			}
			if raw, err := e.docker.Stats(ctx, sv.ContainerID); err == nil {
				populateContainerStats(m, raw)
				if m.MemLimit > 0 {
					e.tracker.Observe("svc:"+sv.ID+":ram", sv.Name, "Service RAM %", float64(m.MemUsed)*100/float64(m.MemLimit), th.RAMWarnPct, th.BreachWindow, th.CooldownSec, now)
				}
				e.tracker.Observe("svc:"+sv.ID+":cpu", sv.Name, "Service CPU %", m.CPU, th.CPUWarnPct, th.BreachWindow, th.CooldownSec, now)
			}
		}
		_ = e.db.CreateMetric(ctx, m)
	}
	e.mu.Lock()
	for id := range e.probes {
		if !active[id] {
			delete(e.probes, id)
		}
	}
	for id := range e.restart {
		if !active[id] {
			delete(e.restart, id)
		}
	}
	e.mu.Unlock()
}

func (e *Engine) sampleDomains(ctx context.Context, now time.Time) {
	doms, err := e.db.ListDomains(ctx, "")
	if err != nil {
		return
	}
	active := make(map[string]bool, len(doms))
	for _, d := range doms {
		if d.DNSStatus != "verified" && d.DNSStatus != "cloudflare_proxied" {
			continue
		}
		active[d.ID] = true
		ds := ProbeDomain(ctx, d)
		e.mu.Lock()
		e.domains[d.ID] = ds
		e.mu.Unlock()
		if ds.DaysLeft >= 0 {
			if ds.DaysLeft > 14 {
				e.tracker.ClearExpiredSSL(d.ID)
			} else {
				e.tracker.ObserveSSL(d.ID, d.Hostname, ds.DaysLeft, now)
			}
		}
	}
	e.mu.Lock()
	for id := range e.domains {
		if !active[id] {
			delete(e.domains, id)
		}
	}
	e.mu.Unlock()
}

func populateContainerStats(m *core.Metric, raw json.RawMessage) {
	var st struct {
		CPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
			OnlineCPUs     uint64 `json:"online_cpus"`
		} `json:"cpu_stats"`
		PreCPUStats struct {
			CPUUsage struct {
				TotalUsage uint64 `json:"total_usage"`
			} `json:"cpu_usage"`
			SystemCPUUsage uint64 `json:"system_cpu_usage"`
		} `json:"precpu_stats"`
		MemoryStats struct {
			Usage uint64 `json:"usage"`
			Limit uint64 `json:"limit"`
		} `json:"memory_stats"`
		PIDsStats struct {
			Current uint64 `json:"current"`
		} `json:"pids_stats"`
		BlkioStats struct {
			IOServiceBytesRecursive []struct {
				Op    string `json:"op"`
				Value uint64 `json:"value"`
			} `json:"io_service_bytes_recursive"`
		} `json:"blkio_stats"`
		Networks map[string]struct {
			RxBytes uint64 `json:"rx_bytes"`
			TxBytes uint64 `json:"tx_bytes"`
		} `json:"networks"`
	}
	if json.Unmarshal(raw, &st) != nil {
		return
	}
	if st.CPUStats.CPUUsage.TotalUsage >= st.PreCPUStats.CPUUsage.TotalUsage &&
		st.CPUStats.SystemCPUUsage > st.PreCPUStats.SystemCPUUsage &&
		st.CPUStats.OnlineCPUs > 0 {
		cpuDelta := float64(st.CPUStats.CPUUsage.TotalUsage - st.PreCPUStats.CPUUsage.TotalUsage)
		sysDelta := float64(st.CPUStats.SystemCPUUsage - st.PreCPUStats.SystemCPUUsage)
		m.CPU = (cpuDelta / sysDelta) * float64(st.CPUStats.OnlineCPUs) * 100.0
	}
	m.MemUsed = int64(st.MemoryStats.Usage)
	m.MemLimit = int64(st.MemoryStats.Limit)
	m.PIDs = int64(st.PIDsStats.Current)
	for _, b := range st.BlkioStats.IOServiceBytesRecursive {
		switch strings.ToLower(b.Op) {
		case "read":
			m.BlkRead += int64(b.Value)
		case "write":
			m.BlkWrite += int64(b.Value)
		}
	}
	for _, n := range st.Networks {
		m.NetRx += int64(n.RxBytes)
		m.NetTx += int64(n.TxBytes)
	}
}

func (e *Engine) Snapshot() map[string]any {
	e.mu.Lock()
	defer e.mu.Unlock()
	health := make([]ProbeResult, 0, len(e.probes))
	for _, p := range e.probes {
		health = append(health, p)
	}
	return map[string]any{
		"alerts":  e.tracker.Active(),
		"services": health,
	}
}

func (e *Engine) Overview(ctx context.Context) (map[string]any, error) {
	svcs, err := e.db.ListServices(ctx, "", "")
	if err != nil {
		return nil, err
	}
	svcViews := make([]map[string]any, 0, len(svcs))
	since24 := time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	since7d := time.Now().UTC().Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	for _, sv := range svcs {
		u24, _ := e.uptimePct(ctx, sv.ID, since24)
		u7d, _ := e.uptimePct(ctx, sv.ID, since7d)
		e.mu.Lock()
		pr := e.probes[sv.ID]
		rst := e.restart[sv.ID]
		e.mu.Unlock()
		svcViews = append(svcViews, map[string]any{
			"id": sv.ID, "name": sv.Name, "state": sv.State, "uptime_24h": u24, "uptime_7d": u7d,
			"healthy": pr.Healthy, "latency_ms": pr.LatencyMS, "restarts": rst,
		})
	}
	e.mu.Lock()
	ssls := make([]DomainSSL, 0, len(e.domains))
	for _, d := range e.domains {
		ssls = append(ssls, d)
	}
	e.mu.Unlock()
	return map[string]any{
		"thresholds": LoadThresholds(ctx, e.db),
		"alerts":     e.tracker.Active(),
		"services":   svcViews,
		"ssl":        ssls,
	}, nil
}

func (e *Engine) Uptime(ctx context.Context, serviceID, rangeStr string) (map[string]any, error) {
	dur := 24 * time.Hour
	if strings.EqualFold(strings.TrimSpace(rangeStr), "7d") {
		dur = 7 * 24 * time.Hour
	}
	since := time.Now().UTC().Add(-dur).Format("2006-01-02T15:04:05.000Z")
	rows, err := e.db.ListMetrics(ctx, serviceID, since)
	if err != nil {
		return nil, err
	}
	var healthy int
	var lats []float64
	for _, m := range rows {
		if m.Healthy {
			healthy++
		}
		if m.LatencyMS > 0 {
			lats = append(lats, m.LatencyMS)
		}
	}
	pct := 100.0
	if len(rows) > 0 {
		pct = float64(healthy) * 100.0 / float64(len(rows))
	}
	p50, p95 := percentiles(lats)
	return map[string]any{
		"service_id": serviceID,
		"range":      rangeStr,
		"uptime_pct": pct,
		"p50_ms":     p50,
		"p95_ms":     p95,
		"samples":    rows,
	}, nil
}

func (e *Engine) uptimePct(ctx context.Context, serviceID, sinceISO string) (float64, error) {
	rows, err := e.db.ListMetrics(ctx, serviceID, sinceISO)
	if err != nil || len(rows) == 0 {
		return 100.0, err
	}
	ok := 0
	for _, m := range rows {
		if m.Healthy {
			ok++
		}
	}
	return float64(ok) * 100.0 / float64(len(rows)), nil
}

func percentiles(vals []float64) (p50, p95 float64) {
	if len(vals) == 0 {
		return 0, 0
	}
	sort.Float64s(vals)
	idx := func(p float64) int {
		i := int(math.Ceil(p*float64(len(vals)))) - 1
		if i < 0 {
			return 0
		}
		if i >= len(vals) {
			return len(vals) - 1
		}
		return i
	}
	return vals[idx(0.50)], vals[idx(0.95)]
}
