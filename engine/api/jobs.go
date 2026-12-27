package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"engine/backup"
	"engine/core"
)

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	svcID := r.URL.Query().Get("service_id")
	orgID := r.URL.Query().Get("org_id")
	if svcID != "" {
		if _, ok := s.requireServiceAccess(w, r, svcID, "viewer"); !ok {
			return
		}
	} else if orgID != "" {
		if !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	} else if !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "service_id or org_id is required")
		return
	}
	rawLimit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	fetchLimit := max(rawLimit, 500)
	list, err := s.d.DB.ListJobs(r.Context(), svcID, r.URL.Query().Get("kind"), fetchLimit)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list jobs", err)
		return
	}
	if svcID == "" && orgID != "" {
		allowedSvc := map[string]bool{}
		if svcs, err := s.d.DB.ListServices(r.Context(), orgID, ""); err == nil {
			for _, sv := range svcs {
				allowedSvc[sv.ID] = true
			}
		}
		f := make([]core.Job, 0, len(list))
		for _, j := range list {
			if allowedSvc[j.ServiceID] {
				f = append(f, j)
			}
		}
		list = f
	}
	pp := ParsePage(r, 50, map[string]bool{"created_at": true, "status": true, "kind": true}, "created_at")
	if pp.Status != "" {
		f := make([]core.Job, 0, len(list))
		for _, j := range list {
			if strings.ToLower(j.Status) == pp.Status {
				f = append(f, j)
			}
		}
		list = f
	}
	sortSlice(list, pp.Order, func(a, b core.Job) bool {
		switch pp.Sort {
		case "status":
			return a.Status < b.Status
		case "kind":
			return a.Kind < b.Kind
		default:
			return a.CreatedAt < b.CreatedAt
		}
	})
	win, meta := SlicePage(list, pp)
	posMap := s.queuePositions(r)
	out := make([]JobDTO, 0, len(win))
	for _, it := range win {
		dto := toJobDTO(it)
		if it.Status == core.JobQueued {
			if pos := posMap[it.ID]; pos > 0 {
				dto.QueuePosition = pos
			}
		}
		out = append(out, dto)
	}
	writeJSON(w, http.StatusOK, map[string]any{"jobs": out, "pagination": meta})
}

func (s *Server) queuePositions(r *http.Request) map[string]int {
	if s.d.Queue != nil {
		if m := s.d.Queue.Positions(); len(m) > 0 {
			return m
		}
	}
	if s.d.DB != nil {
		if m, err := s.d.DB.QueuePositions(r.Context()); err == nil {
			return m
		}
	}
	return nil
}

func (s *Server) listBackupRuns(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	if q.Get("kind") == "" {
		q.Set("kind", "backup")
	}
	r.URL.RawQuery = q.Encode()
	s.listJobs(w, r)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.requireJobAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	dto := toJobDTO(*j)
	if j.Status == core.JobQueued {
		if s.d.Queue != nil {
			dto.QueuePosition = s.d.Queue.Position(j.ID)
		}
		if dto.QueuePosition == 0 {
			if posMap := s.queuePositions(r); posMap != nil {
				dto.QueuePosition = posMap[j.ID]
			}
		}
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) streamJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.requireJobAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	if j.ServiceID != "" {
		if sv, err := s.d.DB.GetService(r.Context(), j.ServiceID); err == nil {
			if s.forwardIfRemote(w, r, sv) {
				return
			}
		}
	}
	if errors.Is(s.d.Runner.Stream(r.Context(), j.ID, w), core.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "job not found")
	}
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	j, ok := s.requireJobAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if j.ServiceID != "" {
		if sv, err := s.d.DB.GetService(r.Context(), j.ServiceID); err == nil {
			if s.forwardIfRemote(w, r, sv) {
				return
			}
		}
	}
	id := j.ID
	if s.d.Queue != nil && s.d.Queue.CancelQueued(id) {
		if j.ServiceID != "" {
			if sv, sErr := s.d.DB.GetService(r.Context(), j.ServiceID); sErr == nil && sv.State == "queued" {
				if nextJobID, nextPos := s.d.Queue.PendingForService(sv.ID); nextJobID == "" || nextPos == 0 {
					if sv.ContainerID != "" {
						sv.State = "running"
					} else {
						sv.State = "stopped"
					}
					_ = s.d.DB.UpdateService(r.Context(), sv)
				}
				if sv.OrgID != "" && s.bus != nil {
					s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: "queued deploy canceled: " + sv.Name})
				}
			}
		}
		writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "status": core.JobCancelled, "cancelled": true})
		return
	}
	err := s.d.Runner.Cancel(r.Context(), id)
	if errors.Is(err, core.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "job not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"id": id, "cancelling": true})
}

func (s *Server) restoreJob(w http.ResponseWriter, r *http.Request) {
	orig, ok := s.requireJobAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		SkipSafetySnapshot bool `json:"skip_safety_snapshot"`
	}
	_ = readJSON(w, r, &req)
	j, err := backup.Restore(r.Context(), s.d.DB, s.d.Cipher, s.d.Runner, orig.ID, req.SkipSafetySnapshot)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) verifyJob(w http.ResponseWriter, r *http.Request) {
	orig, ok := s.requireJobAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	j, err := backup.Verify(r.Context(), s.d.DB, s.d.Cipher, s.d.Runner, orig.ID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) downloadBackupRun(w http.ResponseWriter, r *http.Request) {
	orig, ok := s.requireJobAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if orig.ArtifactKey == "" {
		writeErr(w, http.StatusNotFound, "backup archive not available")
		return
	}
	if orig.ProviderID != "" {
		writeErr(w, http.StatusBadRequest, "remote backup archive download is not supported directly")
		return
	}
	if s.d.Config == nil {
		writeErr(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	baseDir, err := filepath.Abs(s.d.Config.BackupsDir())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "storage unavailable")
		return
	}
	target := orig.ArtifactKey
	if !filepath.IsAbs(target) {
		target = filepath.Join(baseDir, target)
	}
	target, err = filepath.Abs(target)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "invalid archive path")
		return
	}
	rel, err := filepath.Rel(baseDir, target)
	if err != nil || strings.HasPrefix(rel, "..") || rel == "." {
		writeErr(w, http.StatusBadRequest, "invalid archive path")
		return
	}
	f, err := os.Open(target)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeErr(w, http.StatusNotFound, "archive file not found")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeErr(w, http.StatusNotFound, "archive file not found")
		return
	}
	name := filepath.Base(target)
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, f)
}
