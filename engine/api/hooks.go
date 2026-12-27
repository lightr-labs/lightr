package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

const defaultMaxUploadBytes = int64(2 << 30) // 2 GiB

func (s *Server) rotateHook(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if sv.Kind != "app" {
		writeErr(w, http.StatusBadRequest, "deploy hooks are supported on app services")
		return
	}
	raw, err := crypto.NewToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	sp.HookHash = crypto.HashToken(raw)
	b, err := json.Marshal(sp)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	sv.SpecJSON = string(b)
	if err := s.d.DB.UpdateService(r.Context(), sv); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"service_id": sv.ID, "token": raw})
}

func (s *Server) findServiceByHook(ctx context.Context, raw string) (*core.Service, error) {
	tok := strings.TrimSpace(raw)
	if len(tok) < 32 {
		return nil, core.ErrNotFound
	}
	want := crypto.HashToken(tok)
	svcs, err := s.d.DB.ListServices(ctx, "", "app")
	if err != nil {
		return nil, err
	}
	for i := range svcs {
		var sp core.AppSpec
		if json.Unmarshal([]byte(svcs[i].SpecJSON), &sp) != nil || sp.HookHash == "" {
			continue
		}
		if subtle.ConstantTimeCompare([]byte(sp.HookHash), []byte(want)) == 1 {
			return &svcs[i], nil
		}
	}
	return nil, core.ErrNotFound
}

func (s *Server) deployHook(w http.ResponseWriter, r *http.Request) {
	match, err := s.findServiceByHook(r.Context(), r.PathValue("token"))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid hook token")
		return
	}
	var body struct {
		Image           string `json:"image"`
		Tag             string `json:"tag"`
		CommitSHA       string `json:"commit_sha"`
		FrontendVersion string `json:"frontend_version"`
		NoCache         bool   `json:"no_cache"`
	}
	if r.Body != nil && r.ContentLength != 0 {
		if err := readJSON(w, r, &body); err != nil && !errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "invalid json body")
			return
		}
	}
	fv := strings.TrimSpace(body.FrontendVersion)
	if fv == "" {
		fv = strings.TrimSpace(r.Header.Get(headerFrontendVer))
	}
	if fv != "" {
		if gate := s.EvaluateRelease(r.Context(), fv); !gate.Allowed {
			writeJSON(w, http.StatusUpgradeRequired, gate)
			return
		}
	}
	resolved, err := docker.ResolveHookImage(match.Image, body.Image, body.Tag)
	if err != nil {
		if errors.Is(err, docker.ErrRepoMismatch) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	j, err := s.launchDeployOpt(r.Context(), match, deployOpt{
		ReuseImage:   resolved,
		CommitSHA:    strings.TrimSpace(body.CommitSHA),
		NoCache:      body.NoCache,
		PullOverride: resolved != "",
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, j)
}

func (s *Server) maxUploadBytes(ctx context.Context) int64 {
	if st, err := s.d.DB.GetSetting(ctx, "max_upload_bytes"); err == nil {
		if n, err := strconv.ParseInt(strings.TrimSpace(st.Value), 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return defaultMaxUploadBytes
}

func (s *Server) uploadHook(w http.ResponseWriter, r *http.Request) {
	match, err := s.findServiceByHook(r.Context(), r.PathValue("token"))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid hook token")
		return
	}
	loader := s.d.Loader
	if loader == nil && s.d.Docker != nil {
		loader = s.d.Docker
	}
	if loader == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}

	limit := s.maxUploadBytes(r.Context())
	body := http.MaxBytesReader(w, r.Body, limit)
	defer body.Close()

	stream, _, closer, err := docker.AutoDecompress(body)
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("upload exceeds max_upload_bytes (%d)", limit))
			return
		}
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if closer != nil {
		defer closer.Close()
	}

	var notes []string
	loadedRef, err := loader.LoadImage(r.Context(), stream, func(_, line string) {
		notes = append(notes, line)
	})
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeErr(w, http.StatusRequestEntityTooLarge, fmt.Sprintf("upload exceeds max_upload_bytes (%d)", limit))
			return
		}
		writeErr(w, http.StatusBadRequest, "image load failed: "+err.Error())
		return
	}

	jobID, err := crypto.NewID()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	targetTag := fmt.Sprintf("lightr/%s:%s", match.ID, jobID)
	if err := loader.TagImage(r.Context(), loadedRef, targetTag); err != nil {
		writeErr(w, http.StatusInternalServerError, "image retag failed: "+err.Error())
		return
	}

	j, err := s.launchDeployOpt(r.Context(), match, deployOpt{
		JobID:      jobID,
		ReuseImage: targetTag,
		CommitSHA:  strings.TrimSpace(r.Header.Get("X-Commit-SHA")),
		Prefetch:   notes,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{
		"job":       j,
		"image_tag": targetTag,
		"loaded":    loadedRef,
	})
}
