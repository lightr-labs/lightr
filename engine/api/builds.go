package api

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"engine/core"
)

// BuildPolicy controls automatic pruning and pinned build retention per service.
type BuildPolicy struct {
	AutoPrune      bool     `json:"auto_prune"`
	ImageRetention int      `json:"image_retention"`
	PinnedJobIDs   []string `json:"pinned_job_ids"`
}

func buildPolicyKey(serviceID string) string {
	return "build_policy:" + serviceID
}

func (s *Server) loadBuildPolicy(ctx context.Context, serviceID string, fallbackRetention int) BuildPolicy {
	ret := fallbackRetention
	if ret <= 0 {
		ret = 3
	}
	pol := BuildPolicy{AutoPrune: true, ImageRetention: ret, PinnedJobIDs: []string{}}
	if s.d.DB == nil || serviceID == "" {
		return pol
	}
	if st, err := s.d.DB.GetSetting(ctx, buildPolicyKey(serviceID)); err == nil && st.Value != "" {
		var saved BuildPolicy
		if json.Unmarshal([]byte(st.Value), &saved) == nil {
			pol.AutoPrune = saved.AutoPrune
			if saved.ImageRetention > 0 {
				pol.ImageRetention = saved.ImageRetention
			}
			if saved.PinnedJobIDs != nil {
				pol.PinnedJobIDs = saved.PinnedJobIDs
			}
		}
	}
	return pol
}

func (s *Server) saveBuildPolicy(ctx context.Context, serviceID string, pol BuildPolicy) error {
	if pol.ImageRetention <= 0 {
		pol.ImageRetention = 3
	}
	if pol.PinnedJobIDs == nil {
		pol.PinnedJobIDs = []string{}
	}
	b, err := json.Marshal(pol)
	if err != nil {
		return err
	}
	_, err = s.d.DB.SetSetting(ctx, buildPolicyKey(serviceID), string(b))
	return err
}

// BuildRecord presents a single retained or active build entry inside a service history list.
type BuildRecord struct {
	JobID      string `json:"job_id"`
	Kind       string `json:"kind"`
	Status     string `json:"status"`
	ImageTag   string `json:"image_tag,omitempty"`
	CommitSHA  string `json:"commit_sha,omitempty"`
	Active     bool   `json:"active"`
	Pinned     bool   `json:"pinned"`
	CreatedAt  string `json:"created_at"`
	FinishedAt string `json:"finished_at,omitempty"`
}

func (s *Server) listServiceBuilds(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	pol := s.loadBuildPolicy(r.Context(), sv.ID, sp.ImageRetention)

	hist, err := s.d.DB.ListServiceImages(r.Context(), sv.ID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load build history", err)
		return
	}
	out := make([]BuildRecord, 0, len(hist))
	for _, j := range hist {
		out = append(out, BuildRecord{
			JobID:      j.ID,
			Kind:       j.Kind,
			Status:     j.Status,
			ImageTag:   j.ImageTag,
			CommitSHA:  j.CommitSHA,
			Active:     sv.Image != "" && j.ImageTag == sv.Image,
			Pinned:     slices.Contains(pol.PinnedJobIDs, j.ID),
			CreatedAt:  j.CreatedAt,
			FinishedAt: j.FinishedAt,
		})
	}
	pp := ParsePage(r, 50, map[string]bool{"created_at": true}, "created_at")
	win, meta := SlicePage(out, pp)
	writeJSON(w, http.StatusOK, map[string]any{
		"builds":     win,
		"policy":     pol,
		"pagination": meta,
	})
}

func (s *Server) activateServiceBuild(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	targetJob, err := s.d.DB.GetJob(r.Context(), r.PathValue("job"))
	if err != nil || targetJob.ServiceID != sv.ID || targetJob.ImageTag == "" {
		writeErr(w, http.StatusBadRequest, "build does not belong to this service or has no image artifact")
		return
	}
	j, err := s.launchDeployOpt(r.Context(), sv, deployOpt{
		ReuseImage: targetJob.ImageTag,
		CommitSHA:  targetJob.CommitSHA,
		Prefetch:   []string{"[stage:activate] activating retained build " + targetJob.ID},
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to activate build", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) pinServiceBuild(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	jobID := r.PathValue("job")
	targetJob, err := s.d.DB.GetJob(r.Context(), jobID)
	if err != nil || targetJob.ServiceID != sv.ID {
		writeErr(w, http.StatusNotFound, "build not found for this service")
		return
	}
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	pol := s.loadBuildPolicy(r.Context(), sv.ID, sp.ImageRetention)
	if req.Pinned {
		if !slices.Contains(pol.PinnedJobIDs, jobID) {
			pol.PinnedJobIDs = append(pol.PinnedJobIDs, jobID)
		}
	} else {
		next := make([]string, 0, len(pol.PinnedJobIDs))
		for _, id := range pol.PinnedJobIDs {
			if id != jobID {
				next = append(next, id)
			}
		}
		pol.PinnedJobIDs = next
	}
	if err := s.saveBuildPolicy(r.Context(), sv.ID, pol); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save build policy", err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}

func (s *Server) updateBuildRetention(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		AutoPrune      *bool `json:"auto_prune"`
		ImageRetention *int  `json:"image_retention"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	pol := s.loadBuildPolicy(r.Context(), sv.ID, sp.ImageRetention)
	if req.AutoPrune != nil {
		pol.AutoPrune = *req.AutoPrune
	}
	if req.ImageRetention != nil {
		if *req.ImageRetention <= 0 {
			writeErr(w, http.StatusBadRequest, "image_retention must be positive")
			return
		}
		pol.ImageRetention = *req.ImageRetention
	}
	if err := s.saveBuildPolicy(r.Context(), sv.ID, pol); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save build retention", err)
		return
	}
	writeJSON(w, http.StatusOK, pol)
}
