package api

import (
	"net/http"
	"strings"

	"engine/core"
	"engine/cron"
	"engine/crypto"
)

func (s *Server) listSchedules(w http.ResponseWriter, r *http.Request) {
	svcID := r.URL.Query().Get("service_id")
	if svcID != "" {
		if _, ok := s.requireServiceAccess(w, r, svcID, "viewer"); !ok {
			return
		}
	} else if p, _ := currentPrincipal(r.Context()); !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "service_id is required")
		return
	}
	list, err := s.d.DB.ListSchedules(r.Context(), svcID, r.URL.Query().Get("kind"))
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list schedules", err)
		return
	}
	pp := ParsePage(r, 50, map[string]bool{"name": true, "kind": true, "last_run_at": true}, "name")
	if pp.Query != "" {
		f := make([]core.Schedule, 0, len(list))
		for _, it := range list {
			if strings.Contains(strings.ToLower(it.Name), pp.Query) {
				f = append(f, it)
			}
		}
		list = f
	}
	win, meta := SlicePage(list, pp)
	type scheduleView struct {
		core.Schedule
		NextRunAt string `json:"next_run_at,omitempty"`
	}
	out := make([]scheduleView, 0, len(win))
	for _, it := range win {
		sv := scheduleView{Schedule: it}
		if s.d.Cron != nil && it.Enabled {
			sv.NextRunAt = s.d.Cron.NextRun(it.ID)
		}
		out = append(out, sv)
	}
	writeJSON(w, http.StatusOK, map[string]any{"schedules": out, "pagination": meta})
}

func (s *Server) listBackupSchedules(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	q.Set("kind", "backup")
	r.URL.RawQuery = q.Encode()
	s.listSchedules(w, r)
}

func (s *Server) updateSchedule(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.requireScheduleAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		Name     string `json:"name"`
		Cron     string `json:"cron"`
		Timezone string `json:"timezone"`
		Command  string `json:"command"`
		Enabled  *bool  `json:"enabled"`
		Timeout  *int   `json:"timeout"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != "" {
		sc.Name = strings.TrimSpace(req.Name)
	}
	if req.Cron != "" {
		if err := cron.Validate(req.Cron); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		sc.Cron = req.Cron
	}
	if req.Timezone != "" {
		sc.Timezone = req.Timezone
	}
	if req.Command != "" {
		sc.Command = req.Command
	}
	if req.Enabled != nil {
		sc.Enabled = *req.Enabled
	}
	if req.Timeout != nil {
		sc.Timeout = *req.Timeout
	}
	if err := s.d.DB.UpdateSchedule(r.Context(), sc); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.d.Cron != nil {
		if sc.Enabled {
			_ = s.d.Cron.Register(*sc)
		} else {
			s.d.Cron.Unregister(sc.ID)
		}
	}
	writeJSON(w, http.StatusOK, sc)
}

func (s *Server) createSchedule(w http.ResponseWriter, r *http.Request) {
	var sc core.Schedule
	if err := readJSON(w, r, &sc); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if sc.ServiceID == "" {
		if p, _ := currentPrincipal(r.Context()); !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for global schedule")
			return
		}
	} else if _, ok := s.requireServiceAccess(w, r, sc.ServiceID, "admin"); !ok {
		return
	}
	if sc.ProviderID != "" {
		if _, ok := s.requireProviderAccess(w, r, sc.ProviderID, "admin"); !ok {
			return
		}
	}
	if err := cron.Validate(sc.Cron); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	id, _ := crypto.NewID()
	sc.ID = id
	if err := s.d.DB.CreateSchedule(r.Context(), &sc); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.d.Cron != nil {
		_ = s.d.Cron.Register(sc)
	}
	writeJSON(w, http.StatusCreated, sc)
}

func (s *Server) deleteSchedule(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.requireScheduleAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.d.Cron != nil {
		s.d.Cron.Unregister(sc.ID)
	}
	delResp(w, s.d.DB.DeleteSchedule(r.Context(), sc.ID))
}

func (s *Server) triggerSchedule(w http.ResponseWriter, r *http.Request) {
	sc, ok := s.requireScheduleAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	j, err := s.d.Cron.Trigger(r.Context(), sc.ID)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if orgID := s.orgIDForService(r.Context(), sc.ServiceID); orgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{
			OrgID: orgID, Type: "schedule.finished", Resource: "schedules", ResourceID: sc.ID,
			Status: "triggered", Message: "schedule triggered: " + sc.Name,
			Meta: map[string]any{"service_id": sc.ServiceID, "job_id": j.ID},
		})
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}
