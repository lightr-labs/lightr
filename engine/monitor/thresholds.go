package monitor

import (
	"context"
	"encoding/json"
	"strconv"

	"engine/core"
)

// DefaultThresholds returns the baseline alert policy.
func DefaultThresholds() core.Thresholds {
	return core.Thresholds{
		CPUWarnPct:       85,
		RAMWarnPct:       85,
		DiskWarnPct:      85,
		PIDsWarnPct:      85,
		BreachWindow:     3,
		CooldownSec:      1800,
		RestartLoopLimit: 5,
		DownThreshold:    3,
	}
}

func LoadThresholds(ctx context.Context, db *core.DB) core.Thresholds {
	th := DefaultThresholds()
	getF := func(k string, dst *float64) {
		if s, err := db.GetSetting(ctx, k); err == nil {
			if v, err := strconv.ParseFloat(s.Value, 64); err == nil && v > 0 {
				*dst = v
			}
		}
	}
	getI := func(k string, dst *int) {
		if s, err := db.GetSetting(ctx, k); err == nil {
			if v, err := strconv.Atoi(s.Value); err == nil && v > 0 {
				*dst = v
			}
		}
	}
	getF("cpu_warn_pct", &th.CPUWarnPct)
	getF("ram_warn_pct", &th.RAMWarnPct)
	getF("disk_warn_pct", &th.DiskWarnPct)
	getF("pids_warn_pct", &th.PIDsWarnPct)
	getI("breach_window", &th.BreachWindow)
	getI("cooldown_sec", &th.CooldownSec)
	getI("restart_loop_limit", &th.RestartLoopLimit)
	getI("down_threshold", &th.DownThreshold)
	return th
}

func SaveThresholds(ctx context.Context, db *core.DB, th core.Thresholds) (core.Thresholds, error) {
	def := DefaultThresholds()
	if th.CPUWarnPct <= 0 || th.CPUWarnPct > 100 {
		th.CPUWarnPct = def.CPUWarnPct
	}
	if th.RAMWarnPct <= 0 || th.RAMWarnPct > 100 {
		th.RAMWarnPct = def.RAMWarnPct
	}
	if th.DiskWarnPct <= 0 || th.DiskWarnPct > 100 {
		th.DiskWarnPct = def.DiskWarnPct
	}
	if th.PIDsWarnPct <= 0 || th.PIDsWarnPct > 100 {
		th.PIDsWarnPct = def.PIDsWarnPct
	}
	if th.BreachWindow <= 0 {
		th.BreachWindow = def.BreachWindow
	}
	if th.BreachWindow > 100 {
		th.BreachWindow = 100
	}
	if th.CooldownSec <= 0 {
		th.CooldownSec = def.CooldownSec
	}
	if th.CooldownSec > 86400 {
		th.CooldownSec = 86400
	}
	if th.RestartLoopLimit <= 0 {
		th.RestartLoopLimit = def.RestartLoopLimit
	}
	if th.DownThreshold <= 0 {
		th.DownThreshold = def.DownThreshold
	}
	pairs := map[string]string{
		"cpu_warn_pct":       strconv.FormatFloat(th.CPUWarnPct, 'f', 1, 64),
		"ram_warn_pct":       strconv.FormatFloat(th.RAMWarnPct, 'f', 1, 64),
		"disk_warn_pct":      strconv.FormatFloat(th.DiskWarnPct, 'f', 1, 64),
		"pids_warn_pct":      strconv.FormatFloat(th.PIDsWarnPct, 'f', 1, 64),
		"breach_window":      strconv.Itoa(th.BreachWindow),
		"cooldown_sec":       strconv.Itoa(th.CooldownSec),
		"restart_loop_limit": strconv.Itoa(th.RestartLoopLimit),
		"down_threshold":     strconv.Itoa(th.DownThreshold),
	}
	for k, v := range pairs {
		if _, err := db.SetSetting(ctx, k, v); err != nil {
			return th, err
		}
	}
	return th, nil
}

// MergeThresholds applies optional per-service overrides on top of global thresholds.
func MergeThresholds(global core.Thresholds, sv core.Service) core.Thresholds {
	var ov *core.Thresholds
	switch sv.Kind {
	case "database":
		var sp core.DBSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		ov = sp.Thresholds
	default:
		var sp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		ov = sp.Thresholds
	}
	if ov == nil {
		return global
	}
	out := global
	if ov.CPUWarnPct > 0 {
		out.CPUWarnPct = ov.CPUWarnPct
	}
	if ov.RAMWarnPct > 0 {
		out.RAMWarnPct = ov.RAMWarnPct
	}
	if ov.DiskWarnPct > 0 {
		out.DiskWarnPct = ov.DiskWarnPct
	}
	if ov.PIDsWarnPct > 0 {
		out.PIDsWarnPct = ov.PIDsWarnPct
	}
	if ov.BreachWindow > 0 {
		out.BreachWindow = ov.BreachWindow
	}
	if ov.CooldownSec > 0 {
		out.CooldownSec = ov.CooldownSec
	}
	if ov.RestartLoopLimit > 0 {
		out.RestartLoopLimit = ov.RestartLoopLimit
	}
	if ov.DownThreshold > 0 {
		out.DownThreshold = ov.DownThreshold
	}
	return out
}
