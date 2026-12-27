package api

import (
	"context"
	"net/http"

	"engine/core"
	"engine/jobs"
)

func (s *Server) dockerOverview(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	du, err := s.d.Docker.DiskUsage(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, du)
}

func (s *Server) dockerContainers(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	res, err := s.d.Docker.List(r.Context(), r.URL.Query().Get("all") != "false")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"containers": res.Items})
}

func (s *Server) dockerImages(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	res, err := s.d.Docker.Images(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"images": res.Items})
}

func (s *Server) dockerVolumes(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	res, err := s.d.Docker.Volumes(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"volumes": res.Items})
}

func (s *Server) dockerNetworks(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	res, err := s.d.Docker.Networks(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"networks": res.Items})
}

func (s *Server) dockerPrune(w http.ResponseWriter, r *http.Request) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	var req struct {
		Target string `json:"target"` // containers, images, volumes, networks, buildcache, all
	}
	_ = readJSON(w, r, &req)
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "prune"}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		if _, err := s.d.Docker.PruneTarget(ctx, req.Target, emit); err != nil {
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
