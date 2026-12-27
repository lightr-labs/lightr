package api

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/load"
	"github.com/shirou/gopsutil/v4/mem"

	"engine/build"
	"engine/core"
	"engine/jobs"
	"engine/system"
)

func (s *Server) healthz(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) systemInfo(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version":    s.d.Version,
		"hostname":   s.d.Config.Hostname,
		"uptime_sec": max(int64(time.Since(s.started).Seconds()), 0),
		"go_version": runtime.Version(),
	})
}

func (s *Server) systemMetrics(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	resp := map[string]any{}
	if p, err := cpu.PercentWithContext(ctx, 100*time.Millisecond, false); err == nil && len(p) > 0 {
		resp["cpu_percent"] = p[0]
	}
	if vm, err := mem.VirtualMemoryWithContext(ctx); err == nil && vm != nil {
		resp["memory"] = map[string]any{"used": vm.Used, "total": vm.Total, "pct": vm.UsedPercent}
	}
	if du, err := disk.UsageWithContext(ctx, "/"); err == nil && du != nil {
		resp["disk"] = map[string]any{"used": du.Used, "total": du.Total, "pct": du.UsedPercent}
	}
	if av, err := load.AvgWithContext(ctx); err == nil && av != nil {
		resp["load"] = map[string]any{"load1": av.Load1, "load5": av.Load5, "load15": av.Load15}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) metricsHistory(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.Metrics.History(r.Context(), r.URL.Query().Get("service_id"), r.URL.Query().Get("range"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"metrics": list})
}

func (s *Server) systemStream(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if roleRank(p.role) >= roleRank("admin") && (p.keyID == "" || p.orgID == "") {
		var extra func() map[string]any
		if s.d.Monitor != nil {
			extra = s.d.Monitor.Snapshot
		}
		_ = system.StreamTelemetry(r.Context(), s.d.DB, s.d.Docker, w, extra)
		return
	}
	// Non-admin callers receive a strictly org-scoped telemetry stream (zero host/cross-org leakage).
	allowedOrgs := map[string]bool{}
	if p.userID != "" {
		if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil {
			for _, o := range orgs {
				allowedOrgs[o.ID] = true
			}
		}
	} else if p.orgID != "" {
		allowedOrgs[p.orgID] = true
	}
	if len(allowedOrgs) == 0 {
		writeErr(w, http.StatusForbidden, "no authorized organizations")
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ctrl := http.NewResponseController(w)
	emit := func() error {
		allowedSvc := map[string]bool{}
		svcList := []ServiceDTO{}
		for oid := range allowedOrgs {
			if projs, err := s.d.DB.ListOrgProjects(r.Context(), oid); err == nil {
				for _, pr := range projs {
					if svcs, err := s.d.DB.ListServices(r.Context(), pr.ID, ""); err == nil {
						for _, sv := range svcs {
							allowedSvc[sv.ID] = true
							svcList = append(svcList, toServiceDTO(sv))
						}
					}
				}
			}
		}
		snap := map[string]any{"event": "telemetry", "ts": core.NowUTC(), "services": svcList}
		if s.d.Monitor != nil {
			ms := s.d.Monitor.Snapshot()
			if raw, ok := ms["services"]; ok {
				snap["probes"] = raw
			}
		}
		if js, err := s.d.DB.ListJobs(r.Context(), "", "", 50); err == nil {
			active := []JobDTO{}
			for _, j := range js {
				if allowedSvc[j.ServiceID] && (j.Status == core.JobRunning || j.Status == core.JobQueued) {
					active = append(active, toJobDTO(j))
				}
			}
			snap["active_jobs"] = active
		}
		b, _ := json.Marshal(snap)
		if _, err := w.Write(append(b, '\n')); err != nil {
			return err
		}
		_ = ctrl.Flush()
		return nil
	}
	if err := emit(); err != nil {
		return
	}
	tk := time.NewTicker(2 * time.Second)
	defer tk.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-tk.C:
			if err := emit(); err != nil {
				return
			}
		}
	}
}

func (s *Server) systemLogs(w http.ResponseWriter, r *http.Request) {
	svc := r.URL.Query().Get("service")
	if _, err := system.ValidateUnit(svc); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	lines, _ := strconv.Atoi(r.URL.Query().Get("lines"))
	_ = system.StreamJournal(r.Context(), svc, lines, r.URL.Query().Get("follow") == "true", w)
}

func (s *Server) systemPrune(w http.ResponseWriter, r *http.Request) {
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "prune"}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		if _, err := s.d.Docker.Prune(ctx, emit); err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		return 0, nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, j)
}

func (s *Server) systemUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL       string `json:"url"`
		Channel   string `json:"channel"`
		Version   string `json:"version"`
		SHA256    string `json:"sha256"`
		Signature string `json:"signature"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	var pub []byte
	if system.ReleasePublicKeyHex != "" {
		var err error
		pub, err = hex.DecodeString(strings.TrimSpace(system.ReleasePublicKeyHex))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "invalid pinned release public key")
			return
		}
	}
	if err := system.UpdateWithOptions(r.Context(), system.UpdateOptions{
		URL:            req.URL,
		Channel:        req.Channel,
		Version:        req.Version,
		CurrentVersion: s.d.Version,
		ExpectedSHA:    req.SHA256,
		Signature:      req.Signature,
		PublicKey:      pub,
		AllowedOrigins: system.AllowedUpdateOrigins,
		TargetPath:     "/usr/local/bin/lightr",
		Restart:        true,
	}); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"updated": true})
}

func (s *Server) systemExport(w http.ResponseWriter, r *http.Request) {
	snap, err := system.Export(r.Context(), s.d.DB)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, snap)
}

func (s *Server) systemImport(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 10<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body failed")
		return
	}
	dryRun := r.URL.Query().Get("dry_run") == "true"
	sum, err := system.Import(r.Context(), s.d.DB, s.d.Cipher, body, dryRun)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "summary": sum})
		return
	}
	if !dryRun && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	writeJSON(w, http.StatusOK, sum)
}

func (s *Server) getCleanup(w http.ResponseWriter, r *http.Request) {
	pol := system.LoadCachePolicy(r.Context(), s.d.DB)
	var usage system.UsageReport
	if s.d.Janitor != nil {
		usage = s.d.Janitor.InspectUsage(r.Context())
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": pol, "usage": usage})
}

func (s *Server) putCleanup(w http.ResponseWriter, r *http.Request) {
	var pol system.CachePolicy
	if err := readJSON(w, r, &pol); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	saved, err := system.SaveCachePolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save cleanup policy", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) systemJanitor(w http.ResponseWriter, r *http.Request) {
	if s.d.Janitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "janitor unavailable")
		return
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "prune"}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		rep, err := s.d.Janitor.Run(ctx)
		if err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		b, _ := json.Marshal(rep)
		emit("stdout", string(b))
		return 0, nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, j)
}

func (s *Server) systemDoctor(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, system.Doctor(r.Context(), s.d.Config, s.d.DB, s.d.Docker, s.d.Caddy))
}

func (s *Server) buildersStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"builders": build.Status(r.Context())})
}

func (s *Server) buildersInstall(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Builder string `json:"builder"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	cmd, err := build.InstallCmd(req.Builder)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.d.Runner.RunCommand(r.Context(), jobs.Spec{Kind: "install"}, "sh", "-c", cmd)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, j)
}

func (s *Server) caddyStatus(w http.ResponseWriter, r *http.Request) {
	ok, msg := s.d.Caddy.Status(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "message": msg, "rate_limit_module": s.d.Caddy.HasRateLimit(r.Context())})
}

func (s *Server) caddyConfig(w http.ResponseWriter, r *http.Request) {
	raw, err := s.d.Caddy.GetConfig(r.Context())
	if err != nil {
		comp, cErr := s.d.Caddy.Compile(r.Context())
		if cErr != nil {
			safeErr(w, http.StatusBadGateway, "caddy config unavailable", err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"live": false, "desired": RedactCaddyConfig(comp)})
		return
	}
	var parsed any
	if json.Unmarshal(raw, &parsed) == nil {
		writeJSON(w, http.StatusOK, map[string]any{"live": true, "config": RedactCaddyConfig(parsed)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"live": true, "config": map[string]any{}})
}

func (s *Server) caddySync(w http.ResponseWriter, r *http.Request) {
	if err := s.d.Caddy.Sync(r.Context()); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"synced": true})
}
