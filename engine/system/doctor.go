package system

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"

	"engine/caddy"
	"engine/config"
	"engine/core"
	"engine/docker"
)

// Check represents a single structured self-diagnostic check.
type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"` // pass | warn | fail
	Detail string `json:"detail"`
}

// DoctorReport aggregates all host and runtime health checks.
type DoctorReport struct {
	Healthy bool    `json:"healthy"`
	Checks  []Check `json:"checks"`
}

func Doctor(ctx context.Context, cfg *config.Config, db *core.DB, dkr *docker.Client, cad *caddy.Client) DoctorReport {
	var rep DoctorReport
	add := func(name, status, detail string) {
		rep.Checks = append(rep.Checks, Check{Name: name, Status: status, Detail: detail})
	}

	// 1. Docker & Buildx.
	if dkr == nil {
		add("docker", "warn", "docker client not initialized")
	} else if err := dkr.Ping(ctx); err != nil {
		add("docker", "fail", err.Error())
	} else {
		add("docker", "pass", "connected")
	}
	if out, err := exec.CommandContext(ctx, "docker", "buildx", "version").CombinedOutput(); err != nil {
		add("buildx", "warn", "docker buildx unavailable")
	} else {
		add("buildx", "pass", string(out[:min(len(out), 64)]))
	}

	// 2. Caddy Admin API.
	if cad == nil {
		add("caddy", "warn", "caddy client not initialized")
	} else if ok, msg := cad.Status(ctx); ok {
		add("caddy", "pass", "admin api reachable")
	} else {
		add("caddy", "warn", msg)
	}

	// 3. SQLite integrity_check + WAL size.
	if db != nil {
		var res string
		if err := db.SQL().QueryRowContext(ctx, `PRAGMA integrity_check;`).Scan(&res); err != nil {
			add("sqlite_integrity", "fail", err.Error())
		} else if res != "ok" {
			add("sqlite_integrity", "fail", res)
		} else {
			add("sqlite_integrity", "pass", "ok")
		}
		walPath := cfg.DBPath() + "-wal"
		if st, err := os.Stat(walPath); err == nil {
			mb := float64(st.Size()) / (1 << 20)
			if mb > 128 {
				add("sqlite_wal", "warn", fmt.Sprintf("%.1f MiB", mb))
			} else {
				add("sqlite_wal", "pass", fmt.Sprintf("%.2f MiB", mb))
			}
		} else {
			add("sqlite_wal", "pass", "0 MiB")
		}
	}

	// 4. Master key permissions (strict 0600).
	if st, err := os.Stat(cfg.KeyPath); err != nil {
		add("master_key", "fail", err.Error())
	} else if perm := st.Mode().Perm(); perm&0o077 != 0 {
		add("master_key", "fail", fmt.Sprintf("insecure mode %04o (expected 0600)", perm))
	} else {
		add("master_key", "pass", "mode 0600")
	}

	// 5. Disk & inode usage.
	if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
		st := "pass"
		if du.UsedPercent > 90 || du.InodesUsedPercent > 90 {
			st = "fail"
		} else if du.UsedPercent > 80 || du.InodesUsedPercent > 80 {
			st = "warn"
		}
		add("disk", st, fmt.Sprintf("%.1f%% used, %.1f%% inodes", du.UsedPercent, du.InodesUsedPercent))
	}

	// 6. RAM & swap check (warn if RAM < 4 GB and swap == 0).
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		swTotal := uint64(0)
		if sw, err := mem.SwapMemoryWithContext(ctx); err == nil && sw != nil {
			swTotal = sw.Total
		}
		ramGB := float64(vm.Total) / (1 << 30)
		st := "pass"
		if ramGB < 4 && swTotal == 0 {
			st = "warn"
		}
		add("memory", st, fmt.Sprintf("%.2f GiB RAM, %.2f GiB swap", ramGB, float64(swTotal)/(1<<30)))
	}

	// 7. Ports 80/443 listener probe.
	for _, p := range []int{80, 443} {
		c, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", p), 500*time.Millisecond)
		if err == nil {
			_ = c.Close()
			add(fmt.Sprintf("port_%d", p), "pass", "listening")
		} else {
			add(fmt.Sprintf("port_%d", p), "warn", "not listening on loopback")
		}
	}

	// 8. Temp build dir count.
	if ents, err := os.ReadDir(filepath.Join(cfg.DataDir, "builds")); err == nil && len(ents) > 0 {
		add("build_dirs", "warn", fmt.Sprintf("%d leftover dir(s)", len(ents)))
	} else {
		add("build_dirs", "pass", "clean")
	}

	rep.Healthy = true
	for _, c := range rep.Checks {
		if c.Status == "fail" {
			rep.Healthy = false
			break
		}
	}
	return rep
}
