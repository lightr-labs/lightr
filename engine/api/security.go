package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"engine/audit"
	"engine/core"
	"engine/crypto"
	"engine/jobs"
	"engine/notify"
)

func (s *Server) getAIConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := audit.LoadConfig(r.Context(), s.d.DB, s.d.Cipher)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load AI config", err)
		return
	}
	writeJSON(w, http.StatusOK, cfg.View())
}

func (s *Server) putAIConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled    bool   `json:"enabled"`
		Provider   string `json:"provider"`
		Endpoint   string `json:"endpoint"`
		Model      string `json:"model"`
		AllowLocal bool   `json:"allow_local"`
		APIKey     string `json:"api_key"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	view, err := audit.SaveConfig(r.Context(), s.d.DB, s.d.Cipher, audit.Config{
		Enabled:    req.Enabled,
		Provider:   req.Provider,
		Endpoint:   req.Endpoint,
		Model:      req.Model,
		AllowLocal: req.AllowLocal,
		APIKey:     req.APIKey,
	}, req.APIKey != "")
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) testAIConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := audit.LoadConfig(r.Context(), s.d.DB, s.d.Cipher)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load AI config", err)
		return
	}
	cli := audit.NewClient(cfg)
	if s.d.AIRoundTrip != nil {
		cli.SetTransport(s.d.AIRoundTrip)
	}
	if err := cli.Test(r.Context()); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deleteAIConfig(w http.ResponseWriter, r *http.Request) {
	_ = audit.DeleteConfig(r.Context(), s.d.DB)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) triggerSecurityScan(w http.ResponseWriter, r *http.Request) {
	var req struct {
		UseAI *bool `json:"use_ai"`
	}
	_ = readJSON(w, r, &req)
	scanID, err := crypto.NewID()
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to allocate scan id", err)
		return
	}
	sc := &core.Scan{ID: scanID, Mode: "local", Status: "running"}
	if err := s.d.DB.CreateScan(r.Context(), sc); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to create scan", err)
		return
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "cron"}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		red := crypto.NewRedactor()
		emit("stdout", "[stage:scan] running deterministic local security & version scanner")
		localFindings, payload, err := audit.ScanLocal(ctx, s.d.DB, red)
		if err != nil {
			sc.Status, sc.Error, sc.FinishedAt = "failed", err.Error(), core.NowUTC()
			_ = s.d.DB.UpdateScan(ctx, sc)
			emit("stderr", err.Error())
			return 1, err
		}
		all := make([]audit.Finding, 0, len(localFindings))
		all = append(all, localFindings...)
		aiSummary := ""
		cfg, cfgErr := audit.LoadConfig(ctx, s.d.DB, s.d.Cipher)
		wantAI := cfgErr == nil && cfg.Enabled && (req.UseAI == nil || *req.UseAI)
		if wantAI {
			sc.Mode, sc.Provider, sc.Model = "ai", cfg.Provider, cfg.Model
			sanitized, sErr := audit.SanitizeJSON(payload, red)
			if sErr == nil {
				emit("stdout", "[stage:ai] sending strictly sanitized findings summary to "+cfg.Provider)
				cli := audit.NewClient(cfg)
				if s.d.AIRoundTrip != nil {
					cli.SetTransport(s.d.AIRoundTrip)
				}
				rep, aErr := cli.Analyze(ctx, sanitized)
				if aErr != nil {
					emit("stderr", "[stage:ai] AI analysis failed (local findings preserved): "+aErr.Error())
				} else {
					aiSummary = rep.Summary
					all = append(all, rep.Warnings...)
				}
			}
		}

		var crit, high, med, low int
		for _, f := range all {
			wid, _ := crypto.NewID()
			src := "local"
			if f.Category == "ai_review" {
				src = "ai"
			}
			switch f.Severity {
			case "critical":
				crit++
			case "high":
				high++
			case "medium":
				med++
			default:
				low++
			}
			_ = s.d.DB.CreateWarning(ctx, &core.Warning{
				ID: wid, ScanID: sc.ID, ServiceID: f.ServiceID,
				Severity: f.Severity, Category: f.Category, Title: f.Title,
				Impact: f.Impact, Remediation: f.Remediation, Fingerprint: f.Fingerprint,
				Source: src, Status: "active",
			})
			if f.Severity == "critical" || f.Severity == "high" {
				if s.bus != nil {
					ev := BusEvent{Type: "security.warning", Resource: "warnings", ResourceID: wid, Status: f.Severity, Message: f.Title}
					if f.ServiceID != "" {
						if oid := s.orgIDForService(ctx, f.ServiceID); oid != "" {
							ev.OrgID = oid
							s.bus.Publish(ev)
						}
					} else {
						s.bus.PublishAll(ev)
					}
				}
				if s.d.Notify != nil {
					s.d.Notify.Emit(notify.DiskHigh, "Security warning ["+strings.ToUpper(f.Severity)+"]: "+f.Title, f.Remediation, nil)
				}
			}
		}
		if aiSummary == "" {
			aiSummary = fmt.Sprintf("%d findings (%d critical, %d high, %d medium, %d low)", len(all), crit, high, med, low)
		}
		sc.Status = "completed"
		sc.Summary = aiSummary
		sc.FindingCount = len(all)
		sc.CriticalCount, sc.HighCount, sc.MediumCount, sc.LowCount = crit, high, med, low
		sc.FinishedAt = core.NowUTC()
		_ = s.d.DB.UpdateScan(ctx, sc)
		b, _ := json.Marshal(sc)
		emit("stdout", "[stage:done] "+string(b))
		return 0, nil
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to launch security scan", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"scan": sc, "job": toJobDTO(*j)})
}

func (s *Server) listSecurityScans(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.DB.ListScans(r.Context(), 200)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list scans", err)
		return
	}
	pp := ParsePage(r, 50, map[string]bool{"created_at": true, "finding_count": true}, "created_at")
	win, meta := SlicePage(list, pp)
	writeJSON(w, http.StatusOK, map[string]any{"scans": win, "pagination": meta})
}

func (s *Server) listSecurityWarnings(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	list, err := s.d.DB.ListWarnings(r.Context(), q.Get("status"), q.Get("severity"), 500)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list warnings", err)
		return
	}
	pp := ParsePage(r, 50, map[string]bool{"severity": true, "created_at": true}, "severity")
	if pp.Query != "" {
		f := make([]core.Warning, 0, len(list))
		for _, it := range list {
			if strings.Contains(strings.ToLower(it.Title), pp.Query) || strings.Contains(strings.ToLower(it.Category), pp.Query) {
				f = append(f, it)
			}
		}
		list = f
	}
	win, meta := SlicePage(list, pp)
	writeJSON(w, http.StatusOK, map[string]any{"warnings": win, "pagination": meta})
}

func (s *Server) updateSecurityWarning(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Status string `json:"status"` // active | acknowledged | dismissed
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	id := r.PathValue("id")
	if err := s.d.DB.UpdateWarningStatus(r.Context(), id, strings.ToLower(strings.TrimSpace(req.Status))); err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeErr(w, http.StatusNotFound, "warning not found")
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	wn, err := s.d.DB.GetWarning(r.Context(), id)
	if err != nil {
		delResp(w, err)
		return
	}
	writeJSON(w, http.StatusOK, wn)
}
