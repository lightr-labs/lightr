package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"engine/core"
	"engine/git"
)

func (s *Server) gitWebhook(w http.ResponseWriter, r *http.Request) {
	provID := r.PathValue("id")
	r.Body = http.MaxBytesReader(w, r.Body, 5<<20)
	body, err := io.ReadAll(r.Body)
	if err != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "webhook payload too large")
		return
	}
	ok, err := git.VerifySignature(r.Context(), s.d.DB, s.d.Cipher, provID, body, r.Header.Get("X-Hub-Signature-256"))
	if err != nil || !ok {
		writeErr(w, http.StatusUnauthorized, "invalid webhook signature")
		return
	}
	var payload struct {
		Ref             string `json:"ref"`
		FrontendVersion string `json:"frontend_version"`
		Repository      struct {
			CloneURL string `json:"clone_url"`
			HTMLURL  string `json:"html_url"`
		} `json:"repository"`
		Commits []struct {
			Added    []string `json:"added"`
			Modified []string `json:"modified"`
			Removed  []string `json:"removed"`
		} `json:"commits"`
	}
	_ = json.Unmarshal(body, &payload)
	fv := strings.TrimSpace(payload.FrontendVersion)
	if fv == "" {
		fv = strings.TrimSpace(r.Header.Get(headerFrontendVer))
	}
	if fv != "" {
		if gate := s.EvaluateRelease(r.Context(), fv); !gate.Allowed {
			writeJSON(w, http.StatusUpgradeRequired, map[string]any{
				"status":  "blocked",
				"message": gate.Reason,
				"gate":    gate,
			})
			return
		}
	}
	branch := strings.TrimPrefix(payload.Ref, "refs/heads/")
	var changed []string
	for _, c := range payload.Commits {
		changed = append(changed, c.Added...)
		changed = append(changed, c.Modified...)
		changed = append(changed, c.Removed...)
	}

	svcs, err := s.d.DB.ListServices(r.Context(), "", "app")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var triggered, skipped []string
	for i := range svcs {
		sv := &svcs[i]
		if sv.ProviderID != provID {
			continue
		}
		var sp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		if !sp.AutoDeploy {
			continue
		}
		if payload.Repository.CloneURL != "" && sp.RepoURL != payload.Repository.CloneURL && sp.RepoURL != payload.Repository.HTMLURL {
			continue
		}
		if branch != "" && sp.Branch != "" && sp.Branch != branch {
			continue
		}
		if !git.MatchPaths(sp.WatchPaths, changed) {
			skipped = append(skipped, sv.ID)
			continue
		}
		if j, err := s.launchDeploy(r.Context(), sv, "", false); err == nil && j != nil {
			triggered = append(triggered, j.ID)
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"triggered": triggered, "skipped": skipped})
}
