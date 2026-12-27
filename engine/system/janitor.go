package system

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-co-op/gocron/v2"
	"github.com/shirou/gopsutil/v4/disk"

	"engine/core"
	"engine/docker"
)

// CachePolicy configures automated build cache, image, log, and disk-watermark cleanup.
type CachePolicy struct {
	BuildCacheMaxMB      int `json:"build_cache_max_mb"`
	BuildCacheMaxAgeHrs  int `json:"build_cache_max_age_hours"`
	BuildImageRetention  int `json:"build_image_retention"`
	BuildDirMaxAgeHrs    int `json:"build_dir_max_age_hours"`
	DiskWatermarkPct     int `json:"disk_watermark_pct"`
	QuarantineHours      int `json:"quarantine_hours"`
	LogRetentionDays     int `json:"log_retention_days"`
	LogMaxMB             int `json:"log_max_mb"`
}

func DefaultCachePolicy() CachePolicy {
	return CachePolicy{
		BuildCacheMaxMB:     4096,
		BuildCacheMaxAgeHrs: 168,
		BuildImageRetention: 3,
		BuildDirMaxAgeHrs:   1,
		DiskWatermarkPct:    85,
		QuarantineHours:     24,
		LogRetentionDays:    14,
		LogMaxMB:            512,
	}
}

func LoadCachePolicy(ctx context.Context, db *core.DB) CachePolicy {
	p := DefaultCachePolicy()
	if db == nil {
		return p
	}
	getI := func(k string, dst *int) {
		if s, err := db.GetSetting(ctx, k); err == nil {
			if v, err := strconv.Atoi(strings.TrimSpace(s.Value)); err == nil && v > 0 {
				*dst = v
			}
		}
	}
	getI("build_cache_max_mb", &p.BuildCacheMaxMB)
	getI("build_cache_max_age_hours", &p.BuildCacheMaxAgeHrs)
	getI("build_image_retention", &p.BuildImageRetention)
	getI("build_dir_max_age_hours", &p.BuildDirMaxAgeHrs)
	getI("disk_watermark_pct", &p.DiskWatermarkPct)
	getI("quarantine_hours", &p.QuarantineHours)
	getI("log_retention_days", &p.LogRetentionDays)
	getI("log_max_mb", &p.LogMaxMB)
	if p.DiskWatermarkPct > 99 {
		p.DiskWatermarkPct = 99
	}
	return p
}

func SaveCachePolicy(ctx context.Context, db *core.DB, p CachePolicy) (CachePolicy, error) {
	def := DefaultCachePolicy()
	if p.BuildCacheMaxMB <= 0 {
		p.BuildCacheMaxMB = def.BuildCacheMaxMB
	}
	if p.BuildCacheMaxAgeHrs <= 0 {
		p.BuildCacheMaxAgeHrs = def.BuildCacheMaxAgeHrs
	}
	if p.BuildImageRetention <= 0 {
		p.BuildImageRetention = def.BuildImageRetention
	}
	if p.BuildDirMaxAgeHrs <= 0 {
		p.BuildDirMaxAgeHrs = def.BuildDirMaxAgeHrs
	}
	if p.DiskWatermarkPct <= 0 || p.DiskWatermarkPct > 99 {
		p.DiskWatermarkPct = def.DiskWatermarkPct
	}
	if p.QuarantineHours <= 0 {
		p.QuarantineHours = def.QuarantineHours
	}
	if p.LogRetentionDays <= 0 {
		p.LogRetentionDays = def.LogRetentionDays
	}
	if p.LogMaxMB <= 0 {
		p.LogMaxMB = def.LogMaxMB
	}
	pairs := map[string]int{
		"build_cache_max_mb":        p.BuildCacheMaxMB,
		"build_cache_max_age_hours": p.BuildCacheMaxAgeHrs,
		"build_image_retention":     p.BuildImageRetention,
		"build_dir_max_age_hours":   p.BuildDirMaxAgeHrs,
		"disk_watermark_pct":        p.DiskWatermarkPct,
		"quarantine_hours":          p.QuarantineHours,
		"log_retention_days":        p.LogRetentionDays,
		"log_max_mb":                p.LogMaxMB,
	}
	for k, v := range pairs {
		if _, err := db.SetSetting(ctx, k, strconv.Itoa(v)); err != nil {
			return p, err
		}
	}
	return p, nil
}

// UsageReport summarizes reclaimable build cache, image, log, and disk usage.
type UsageReport struct {
	BuildCacheBytes    int64   `json:"build_cache_bytes"`
	ImagesBytes        int64   `json:"images_bytes"`
	ContainersBytes    int64   `json:"containers_bytes"`
	VolumesBytes       int64   `json:"volumes_bytes"`
	LogsBytes          int64   `json:"logs_bytes"`
	BuildDirsBytes     int64   `json:"build_dirs_bytes"`
	DiskUsedPct        float64 `json:"disk_used_pct"`
	DiskTotalBytes     uint64  `json:"disk_total_bytes"`
	QuarantinedVolumes int     `json:"quarantined_volumes"`
}

// QuarantinedVolume tracks a retired database volume awaiting delayed cleanup.
type QuarantinedVolume struct {
	Name  string `json:"name"`
	Until string `json:"until"` // RFC3339
}

// JanitorReport summarizes cleanup work performed by a janitor pass.
type JanitorReport struct {
	OrphanBuildDirs    int    `json:"orphan_build_dirs"`
	PrunedLogs         int    `json:"pruned_logs"`
	PrunedContainers   int    `json:"pruned_containers"`
	PrunedCacheBytes   uint64 `json:"pruned_cache_bytes"`
	PrunedQuarantined  int    `json:"pruned_quarantined"`
	SkippedActiveBuild bool   `json:"skipped_active_build,omitempty"`
	WatermarkTriggered bool   `json:"watermark_triggered,omitempty"`
	BytesFreed         int64  `json:"bytes_freed"`
	Checkpointed       bool   `json:"checkpointed"`
}

// Janitor removes orphaned build dirs, expired job logs, dangling stopped lightr containers,
// stale BuildKit cache (respecting active build locks), quarantined DB volumes, and truncates WAL.
type Janitor struct {
	db          *core.DB
	docker      *docker.Client
	dataDir     string
	buildActive func() bool
	sched       gocron.Scheduler
}

func NewJanitor(db *core.DB, dkr *docker.Client, dataDir string) (*Janitor, error) {
	s, err := gocron.NewScheduler()
	if err != nil {
		return nil, err
	}
	return &Janitor{db: db, docker: dkr, dataDir: dataDir, sched: s}, nil
}

// SetBuildActive registers a lock check so cleanup never disrupts active concurrent builds.
func (j *Janitor) SetBuildActive(fn func() bool) {
	j.buildActive = fn
}

// InspectUsage reports reclaimable build cache, image, log, and disk usage.
func (j *Janitor) InspectUsage(ctx context.Context) UsageReport {
	var rep UsageReport
	if j.dataDir != "" {
		rep.LogsBytes = dirSize(filepath.Join(j.dataDir, "logs"))
		rep.BuildDirsBytes = dirSize(filepath.Join(j.dataDir, "builds"))
		if du, err := disk.UsageWithContext(ctx, j.dataDir); err == nil && du != nil {
			rep.DiskUsedPct = du.UsedPercent
			rep.DiskTotalBytes = du.Total
		}
	}
	if j.docker != nil {
		if du, err := j.docker.DiskUsage(ctx); err == nil {
			rep.ImagesBytes = du.Images.TotalSize
			rep.ContainersBytes = du.Containers.TotalSize
			rep.VolumesBytes = du.Volumes.TotalSize
			rep.BuildCacheBytes = du.BuildCache.TotalSize
		}
	}
	if j.db != nil {
		if st, err := j.db.GetSetting(ctx, "quarantined_volumes"); err == nil && st.Value != "" {
			var qv []QuarantinedVolume
			if json.Unmarshal([]byte(st.Value), &qv) == nil {
				rep.QuarantinedVolumes = len(qv)
			}
		}
	}
	return rep
}

func (j *Janitor) Start(ctx context.Context) {
	go func() { _, _ = j.Run(ctx) }()
	_, _ = j.sched.NewJob(gocron.DurationJob(6*time.Hour), gocron.NewTask(func() { _, _ = j.Run(ctx) }))
	j.sched.Start()
}

func (j *Janitor) Stop() {
	if j.sched != nil {
		_ = j.sched.Shutdown()
	}
}

func (j *Janitor) settingInt(ctx context.Context, key string, def int) int {
	if j.db == nil {
		return def
	}
	if s, err := j.db.GetSetting(ctx, key); err == nil {
		if v, err := strconv.Atoi(strings.TrimSpace(s.Value)); err == nil && v > 0 {
			return v
		}
	}
	return def
}

func (j *Janitor) Run(ctx context.Context) (JanitorReport, error) {
	var rep JanitorReport
	pol := LoadCachePolicy(ctx, j.db)
	buildsRunning := j.buildActive != nil && j.buildActive()
	if j.dataDir != "" {
		if du, err := disk.UsageWithContext(ctx, j.dataDir); err == nil && du != nil && du.UsedPercent >= float64(pol.DiskWatermarkPct) {
			rep.WatermarkTriggered = true
		}
	}

	activeJobs := make(map[string]bool)
	if j.db != nil {
		rows, err := j.db.SQL().QueryContext(ctx, `SELECT id FROM jobs WHERE status IN ('running','queued')`)
		if err == nil {
			for rows.Next() {
				var id string
				if rows.Scan(&id) == nil && id != "" {
					activeJobs[id] = true
				}
			}
			_ = rows.Close()
		}
	}

	// 1. Orphaned build directories (respecting active build lock and grace period).
	if buildsRunning {
		rep.SkippedActiveBuild = true
	} else {
		graceCutoff := time.Now().Add(-time.Duration(pol.BuildDirMaxAgeHrs) * time.Hour)
		buildsDir := filepath.Join(j.dataDir, "builds")
		if entries, err := os.ReadDir(buildsDir); err == nil {
			for _, de := range entries {
				if activeJobs[de.Name()] {
					continue
				}
				if !rep.WatermarkTriggered {
					if info, err := de.Info(); err == nil && info.ModTime().After(graceCutoff) {
						continue
					}
				}
				full := filepath.Join(buildsDir, de.Name())
				sz := dirSize(full)
				if os.RemoveAll(full) == nil {
					rep.OrphanBuildDirs++
					rep.BytesFreed += sz
				}
			}
		}
	}

	// 2. Expired NDJSON job logs (retention days + total size cap; never delete active jobs).
	retDays := pol.LogRetentionDays
	maxBytes := int64(pol.LogMaxMB) << 20
	cutoff := time.Now().Add(-time.Duration(retDays) * 24 * time.Hour)
	logsDir := filepath.Join(j.dataDir, "logs")
	type logFile struct {
		path    string
		size    int64
		modTime time.Time
	}
	var kept []logFile
	var totalBytes int64
	if entries, err := os.ReadDir(logsDir); err == nil {
		for _, de := range entries {
			if de.IsDir() || !strings.HasSuffix(de.Name(), ".log") || de.Name() == "caddy-access.log" {
				continue
			}
			id := strings.TrimSuffix(de.Name(), ".log")
			if activeJobs[id] {
				continue
			}
			info, err := de.Info()
			if err != nil {
				continue
			}
			full := filepath.Join(logsDir, de.Name())
			if info.ModTime().Before(cutoff) {
				if os.Remove(full) == nil {
					rep.PrunedLogs++
					rep.BytesFreed += info.Size()
				}
				continue
			}
			kept = append(kept, logFile{path: full, size: info.Size(), modTime: info.ModTime()})
			totalBytes += info.Size()
		}
	}
	if totalBytes > maxBytes {
		sort.Slice(kept, func(i, j int) bool { return kept[i].modTime.Before(kept[j].modTime) })
		for _, lf := range kept {
			if totalBytes <= maxBytes {
				break
			}
			if os.Remove(lf.path) == nil {
				rep.PrunedLogs++
				rep.BytesFreed += lf.size
				totalBytes -= lf.size
			}
		}
	}

	// 3. Dangling stopped lightr-managed containers not tracked in services.
	if j.docker != nil && j.db != nil {
		tracked := make(map[string]bool)
		if svcs, err := j.db.ListServices(ctx, "", ""); err == nil {
			for _, sv := range svcs {
				if sv.ContainerID != "" {
					tracked[sv.ContainerID] = true
				}
				for _, rp := range core.ParseReplicas(sv.ReplicasJSON) {
					if rp.ID != "" {
						tracked[rp.ID] = true
					}
				}
			}
		}
		if cl, err := j.docker.List(ctx, true); err == nil {
			for _, c := range cl.Items {
				if c.Labels["lightr.managed"] == "true" && c.State != "running" && !tracked[c.ID] {
					if j.docker.Remove(ctx, c.ID) == nil {
						rep.PrunedContainers++
					}
				}
			}
		}
	}

	// 3b. Reclaim stale BuildKit cache when no build is active.
	if j.docker != nil && !buildsRunning {
		if reclaimed, err := j.docker.PruneTarget(ctx, "buildcache", nil); err == nil && reclaimed > 0 {
			rep.PrunedCacheBytes = reclaimed
			rep.BytesFreed += int64(reclaimed)
		}
		if rep.WatermarkTriggered {
			if reclaimed, err := j.docker.PruneTarget(ctx, "images", nil); err == nil {
				rep.BytesFreed += int64(reclaimed)
			}
		}
	}

	// 3c. Clean quarantined retired database volumes whose quarantine window has elapsed.
	if j.db != nil && j.dataDir != "" {
		if st, err := j.db.GetSetting(ctx, "quarantined_volumes"); err == nil && st.Value != "" {
			var qv, keep []QuarantinedVolume
			if json.Unmarshal([]byte(st.Value), &qv) == nil {
				now := time.Now().UTC()
				volRoot := filepath.Join(j.dataDir, "volumes")
				for _, item := range qv {
					exp, pErr := time.Parse(time.RFC3339, item.Until)
					if pErr == nil && now.After(exp) {
						clean := filepath.Clean(item.Name)
						if clean != "" && !strings.Contains(clean, "..") && !filepath.IsAbs(clean) {
							full := filepath.Join(volRoot, clean)
							sz := dirSize(full)
							if os.RemoveAll(full) == nil {
								rep.PrunedQuarantined++
								rep.BytesFreed += sz
								continue
							}
						}
					}
					keep = append(keep, item)
				}
				if len(keep) != len(qv) {
					b, _ := json.Marshal(keep)
					_, _ = j.db.SetSetting(ctx, "quarantined_volumes", string(b))
				}
			}
		}
	}

	// 4. SQLite WAL truncation checkpoint.
	if j.db != nil {
		if j.db.Checkpoint(ctx) == nil {
			rep.Checkpointed = true
		}
	}
	return rep, nil
}

func dirSize(path string) int64 {
	var total int64
	_ = filepath.Walk(path, func(_ string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() {
			total += info.Size()
		}
		return nil
	})
	return total
}
