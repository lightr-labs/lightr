package api

import (
	"net/http"

	"engine/core"
	"engine/monitor"
)

func (s *Server) monitorOverview(w http.ResponseWriter, r *http.Request) {
	if s.d.Monitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "monitor unavailable")
		return
	}
	out, err := s.d.Monitor.Overview(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) getThresholds(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, monitor.LoadThresholds(r.Context(), s.d.DB))
}

func (s *Server) putThresholds(w http.ResponseWriter, r *http.Request) {
	var th core.Thresholds
	if err := readJSON(w, r, &th); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	saved, err := monitor.SaveThresholds(r.Context(), s.d.DB, th)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) monitorUptime(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	if s.d.Monitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "monitor unavailable")
		return
	}
	out, err := s.d.Monitor.Uptime(r.Context(), sv.ID, r.URL.Query().Get("range"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) monitorAlerts(w http.ResponseWriter, _ *http.Request) {
	if s.d.Monitor == nil {
		writeErr(w, http.StatusServiceUnavailable, "monitor unavailable")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"active":      s.d.Monitor.Tracker().Active(),
		"transitions": s.d.Monitor.Tracker().Transitions(),
	})
}
