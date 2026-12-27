package api

import (
	"context"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"engine/core"
	"engine/email"
	"engine/migrate"
	"engine/shield"
)

type migrateState struct {
	mu      sync.Mutex
	active  bool
	status  string
	lastErr string
	updated string
}

func (m *migrateState) set(active bool, status, lastErr string) {
	m.mu.Lock()
	m.active = active
	m.status = status
	m.lastErr = lastErr
	m.updated = core.NowUTC()
	m.mu.Unlock()
}

func (m *migrateState) snapshot() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return map[string]any{
		"active":     m.active,
		"status":     m.status,
		"last_error": m.lastErr,
		"updated_at": m.updated,
	}
}

func freeDiskBytes(dir string) int64 {
	if strings.TrimSpace(dir) == "" {
		return 0
	}
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0
	}
	return int64(st.Bavail) * int64(st.Bsize)
}

func (s *Server) migrateStatus(w http.ResponseWriter, r *http.Request) {
	fresh := migrate.CheckFresh(r.Context(), s.d.DB) == nil
	st := s.mig.snapshot()
	st["can_migrate"] = fresh
	st["arch"] = runtime.GOARCH
	st["version"] = s.d.Version
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) migrateReceive(w http.ResponseWriter, r *http.Request) {
	srcIP := clientIP(r)
	if s.guard != nil {
		if blocked, retry := s.guard.Check(shield.SurfaceMigration, srcIP, ""); blocked {
			writeThrottled(w, retry)
			return
		}
	}
	if err := migrate.CheckFresh(r.Context(), s.d.DB); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfaceMigration, srcIP, ""); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusBadRequest, "migration key is required")
		return
	}
	if _, err := migrate.DecodeKey(req.Key); err != nil {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfaceMigration, srcIP, ""); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.d.Config == nil {
		writeErr(w, http.StatusInternalServerError, "runtime configuration unavailable")
		return
	}

	s.mig.set(true, "transferring", "")
	tmp, err := os.CreateTemp("", "mig-recv-*")
	if err != nil {
		s.mig.set(false, "failed", err.Error())
		safeErr(w, http.StatusInternalServerError, "failed to prepare staging", err)
		return
	}
	bundlePath := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(bundlePath)

	pullCtx, cancel := context.WithTimeout(r.Context(), 15*time.Minute)
	defer cancel()
	free := freeDiskBytes(s.d.Config.DataDir)
	meta, err := migrate.Pull(pullCtx, req.Key, runtime.GOARCH, free, bundlePath)
	if err != nil {
		s.mig.set(false, "failed", err.Error())
		s.queueAlertEmails(r.Context(), "", email.EventMigrationStatus, "Live migration failed", email.TemplateData{
			Title:   "Live migration failed",
			Summary: "Transferring data from the source server failed.",
			Details: []email.DetailRow{{Label: "Error", Value: err.Error()}},
		}, s.recipientEmailsForOrg(r.Context(), "", "owner"))
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfaceMigration, srcIP, ""); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}

	s.mig.set(true, "restoring", "")
	restored, err := migrate.RestoreBundle(bundlePath, s.d.Config.DataDir, s.d.Config.DBPath(), s.d.Config.KeyPath, s.d.ConfigPath)
	if err != nil {
		s.mig.set(false, "failed", err.Error())
		s.queueAlertEmails(r.Context(), "", email.EventMigrationStatus, "Live migration restore failed", email.TemplateData{
			Title:   "Live migration restore failed",
			Summary: "Restoring the migrated bundle failed.",
			Details: []email.DetailRow{{Label: "Error", Value: err.Error()}},
		}, s.recipientEmailsForOrg(r.Context(), "", "owner"))
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err := migrate.Ack(pullCtx, req.Key); err != nil {
		s.mig.set(false, "completed_ack_pending", err.Error())
	} else {
		s.mig.set(false, "completed", "")
	}

	// Refresh local node heartbeat metadata after activation when the local row is present.
	if node, nErr := s.d.DB.GetNode(r.Context(), core.LocalNodeID); nErr == nil {
		node.Status = "online"
		node.Version = s.d.Version
		node.LastSeenAt = core.NowUTC()
		_ = s.d.DB.UpdateNode(r.Context(), node)
	}

	domains := restored.Domains
	if len(domains) == 0 {
		domains = meta.Domains
	}
	s.queueAlertEmails(r.Context(), "", email.EventMigrationStatus, "Live migration completed", email.TemplateData{
		Title:   "Live migration completed",
		Summary: "Server migration finished successfully. Repoint domains if needed and verify running services.",
		Details: []email.DetailRow{
			{Label: "Source version", Value: restored.Version},
			{Label: "Architecture", Value: restored.Arch},
		},
		ActionLabel: "Open panel",
		ActionURL:   s.uiOrigin(r.Context()),
	}, s.recipientEmailsForOrg(r.Context(), "", "owner"))
	writeJSON(w, http.StatusOK, map[string]any{
		"migrated":           true,
		"source_version":     restored.Version,
		"arch":               restored.Arch,
		"domains_to_repoint": domains,
		"restart_recommended": true,
	})
}

func (s *Server) migrateResume(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "container runtime unavailable")
		return
	}
	svcs, err := s.d.DB.ListServices(r.Context(), "", "")
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list services", err)
		return
	}
	resumed := 0
	for _, sv := range svcs {
		if sv.State != "running" || sv.ContainerID == "" {
			continue
		}
		if err := s.d.Docker.Start(r.Context(), sv.ContainerID); err == nil {
			resumed++
		}
	}
	s.mig.set(false, "resumed", "")
	writeJSON(w, http.StatusOK, map[string]any{"resumed": resumed})
}
