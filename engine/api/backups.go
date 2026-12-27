package api

import (
	"context"
	"net/http"
	"path/filepath"
	"strings"

	"engine/backup"
	"engine/core"
)

func (s *Server) knownEntityIDs(ctx context.Context) map[string]bool {
	known := map[string]bool{}
	if svcs, err := s.d.DB.ListServices(ctx, "", ""); err == nil {
		for _, sv := range svcs {
			known[sv.ID] = true
		}
	}
	if projs, err := s.d.DB.ListProjects(ctx); err == nil {
		for _, pr := range projs {
			known[pr.ID] = true
		}
	}
	if orgs, err := s.d.DB.ListOrgs(ctx); err == nil {
		for _, o := range orgs {
			known[o.ID] = true
		}
	}
	return known
}

func (s *Server) backupCatalog(w http.ResponseWriter, r *http.Request) {
	known := s.knownEntityIDs(r.Context())
	var entries []backup.CatalogEntry
	if s.d.Config != nil {
		entries = append(entries, backup.ScanLocal(s.d.Config.BackupsDir(), known)...)
	}
	providerID := strings.TrimSpace(r.URL.Query().Get("provider_id"))
	if providerID != "" {
		prov, err := s.d.DB.GetProvider(r.Context(), providerID)
		if err != nil {
			delResp(w, err)
			return
		}
		p, _ := currentPrincipal(r.Context())
		if prov.OrgID != "" && !s.hasOrgAccess(r.Context(), p, prov.OrgID, "admin") {
			writeErr(w, http.StatusForbidden, "access denied for storage provider")
			return
		}
		rem, err := backup.ScanRemote(r.Context(), s.d.DB, s.d.Cipher, providerID, known)
		if err != nil {
			safeErr(w, http.StatusBadGateway, "failed to scan remote backup storage", err)
			return
		}
		entries = append(entries, rem...)
	}
	if entries == nil {
		entries = []backup.CatalogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries, "total": len(entries)})
}

func (s *Server) backupAnalyze(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Location      string `json:"location"`
		Key           string `json:"key"`
		ServiceID     string `json:"service_id"`
		TargetEngine  string `json:"target_engine"`
		TargetVersion string `json:"target_version"`
		JobID         string `json:"job_id"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	var entry backup.CatalogEntry
	var archiveSHA string
	targetEngine := strings.TrimSpace(req.TargetEngine)
	targetVersion := strings.TrimSpace(req.TargetVersion)

	if strings.TrimSpace(req.JobID) != "" {
		orig, ok := s.requireJobAccess(w, r, strings.TrimSpace(req.JobID), "admin")
		if !ok {
			return
		}
		entry, archiveSHA = s.entryFromJob(r.Context(), orig)
		if targetEngine == "" && orig.ServiceID != "" {
			if sv, err := s.d.DB.GetService(r.Context(), orig.ServiceID); err == nil {
				targetEngine = sv.Engine
			}
		}
	} else {
		if err := backup.ValidateSafeKey(req.Key); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Location == "" || req.Location == "local" {
			if s.d.Config == nil {
				writeErr(w, http.StatusInternalServerError, "storage unavailable")
				return
			}
			full := filepath.Join(s.d.Config.BackupsDir(), req.Key)
			rel, err := filepath.Rel(s.d.Config.BackupsDir(), full)
			if err != nil || strings.HasPrefix(rel, "..") {
				writeErr(w, http.StatusBadRequest, "invalid archive key")
				return
			}
			known := s.knownEntityIDs(r.Context())
			for _, it := range backup.ScanLocal(s.d.Config.BackupsDir(), known) {
				if it.Key == strings.TrimPrefix(filepath.ToSlash(rel), "/") {
					entry = it
					break
				}
			}
			if entry.Key == "" {
				writeErr(w, http.StatusNotFound, "archive not found")
				return
			}
			if sha, _, err := backup.FileSHA256(full); err == nil {
				archiveSHA = sha
			}
		} else {
			sc, en, eg, ts, enc, ok := backup.ParseStructuredName(req.Key)
			entry = backup.CatalogEntry{Location: "remote", Key: req.Key, Encrypted: enc, SizeBytes: 1}
			if ok {
				entry.Scope, entry.EntityID, entry.Engine, entry.Timestamp = sc, en, eg, ts
			} else {
				entry.Flags = append(entry.Flags, "malformed")
			}
			if !enc {
				entry.Flags = append(entry.Flags, "unencrypted")
			}
		}
		if targetEngine == "" && strings.TrimSpace(req.ServiceID) != "" {
			sv, ok := s.requireServiceAccess(w, r, strings.TrimSpace(req.ServiceID), "admin")
			if !ok {
				return
			}
			targetEngine = sv.Engine
		}
	}

	var free int64
	if s.d.Config != nil {
		free = freeDiskBytes(s.d.Config.BackupsDir())
	}
	rep := backup.AnalyzeRestore(entry, archiveSHA, targetEngine, targetVersion, s.d.Cipher != nil, free)
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) entryFromJob(ctx context.Context, j *core.Job) (backup.CatalogEntry, string) {
	entry := backup.CatalogEntry{
		Location:  "local",
		Key:       j.ArtifactKey,
		SizeBytes: j.SizeBytes,
		Encrypted: strings.HasSuffix(strings.ToLower(j.ArtifactKey), ".enc"),
	}
	if j.ProviderID != "" {
		entry.Location = "remote"
	}
	if sc, en, eg, ts, enc, ok := backup.ParseStructuredName(j.ArtifactKey); ok {
		entry.Scope, entry.EntityID, entry.Engine, entry.Timestamp = sc, en, eg, ts
		if enc {
			entry.Encrypted = true
		}
	} else {
		entry.Flags = append(entry.Flags, "malformed")
	}
	if !entry.Encrypted {
		entry.Flags = append(entry.Flags, "unencrypted")
	}
	var actualSHA string
	if entry.Location == "local" && j.ArtifactKey != "" {
		if m, err := backup.ReadManifest(j.ArtifactKey); err == nil {
			entry.Manifest = m
		}
		if sha, sz, err := backup.FileSHA256(j.ArtifactKey); err == nil {
			actualSHA = sha
			entry.SizeBytes = sz
		}
	} else if j.SHA256 != "" {
		entry.Manifest = &backup.Manifest{SHA256: j.SHA256, Encrypted: entry.Encrypted, SizeBytes: j.SizeBytes}
		actualSHA = j.SHA256
	}
	if j.ServiceID != "" {
		if _, err := s.d.DB.GetService(ctx, j.ServiceID); err != nil {
			entry.Flags = append(entry.Flags, "orphaned")
		}
	}
	return entry, actualSHA
}

func (s *Server) backupRestoreSafe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		JobID              string `json:"job_id"`
		ConfirmWarnings    bool   `json:"confirm_warnings"`
		SkipSafetySnapshot bool   `json:"skip_safety_snapshot"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.JobID) == "" {
		writeErr(w, http.StatusBadRequest, "job_id is required")
		return
	}
	orig, ok := s.requireJobAccess(w, r, strings.TrimSpace(req.JobID), "admin")
	if !ok {
		return
	}
	entry, sha := s.entryFromJob(r.Context(), orig)
	var targetEngine string
	if orig.ServiceID != "" {
		if sv, err := s.d.DB.GetService(r.Context(), orig.ServiceID); err == nil {
			targetEngine = sv.Engine
		}
	}
	var free int64
	if s.d.Config != nil {
		free = freeDiskBytes(s.d.Config.BackupsDir())
	}
	rep := backup.AnalyzeRestore(entry, sha, targetEngine, "", s.d.Cipher != nil, free)
	if !rep.Allowed {
		writeJSON(w, http.StatusConflict, rep)
		return
	}
	if len(rep.Warnings) > 0 && !req.ConfirmWarnings {
		writeJSON(w, http.StatusConflict, rep)
		return
	}
	j, err := backup.Restore(r.Context(), s.d.DB, s.d.Cipher, s.d.Runner, orig.ID, req.SkipSafetySnapshot)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": toJobDTO(*j), "report": rep})
}
