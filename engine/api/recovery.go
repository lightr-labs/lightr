package api

import (
	"context"
	"encoding/hex"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"engine/backup"
	"engine/core"
	"engine/crypto"
	"engine/jobs"
	"engine/migrate"
	"engine/notify"
	"engine/shield"
)

const (
	sysPassAAD             = "settings:system_backup_policy:passphrase"
	maxRecoveryUploadBytes = 4 << 30
)

func (s *Server) systemBackupsDir() string {
	if s.d.Config == nil {
		return ""
	}
	return s.d.Config.BackupsDir()
}

func (s *Server) decryptSystemPass(pol backup.SystemPolicy) string {
	if pol.PassphraseEnc == "" || s.d.Cipher == nil {
		return ""
	}
	pt, err := s.d.Cipher.Decrypt(pol.PassphraseEnc, sysPassAAD)
	if err != nil {
		return ""
	}
	return pt
}

func (s *Server) emitSystemBackupEvent(ctx context.Context, eventType, status, msg string, meta map[string]any) {
	s.publishShieldEvent(ctx, eventType, status, msg, meta)
	if s.d.Notify != nil {
		if status == "failed" {
			s.d.Notify.Emit(notify.BackupFailed, "Full-system backup failed", msg, meta)
		} else if status == "succeeded" {
			s.d.Notify.Emit(notify.BackupSuccess, "Full-system backup completed", msg, meta)
		}
	}
}

func (s *Server) getSystemBackupPolicy(w http.ResponseWriter, r *http.Request) {
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	nextRun := ""
	if s.d.Cron != nil {
		nextRun = s.d.Cron.SystemNextRun()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"policy":      pol,
		"next_run_at": nextRun,
	})
}

func (s *Server) putSystemBackupPolicy(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled        bool   `json:"enabled"`
		Cron           string `json:"cron"`
		Timezone       string `json:"timezone"`
		Target         string `json:"target"`
		ProviderID     string `json:"provider_id"`
		VerifyAfter    *bool  `json:"verify_after"`
		RetentionCount int    `json:"retention_count"`
		MaxAgeDays     int    `json:"max_age_days"`
		Passphrase     string `json:"passphrase"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	prev := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	pol := backup.SystemPolicy{
		Enabled:        req.Enabled,
		Cron:           strings.TrimSpace(req.Cron),
		Timezone:       strings.TrimSpace(req.Timezone),
		Target:         strings.ToLower(strings.TrimSpace(req.Target)),
		ProviderID:     strings.TrimSpace(req.ProviderID),
		VerifyAfter:    prev.VerifyAfter,
		RetentionCount: req.RetentionCount,
		MaxAgeDays:     req.MaxAgeDays,
		PassphraseEnc:  prev.PassphraseEnc,
	}
	if req.VerifyAfter != nil {
		pol.VerifyAfter = *req.VerifyAfter
	}
	if strings.TrimSpace(req.Passphrase) != "" {
		if s.d.Cipher == nil {
			writeErr(w, http.StatusInternalServerError, "cipher unavailable")
			return
		}
		enc, err := s.d.Cipher.Encrypt(req.Passphrase, sysPassAAD)
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to protect passphrase", err)
			return
		}
		pol.PassphraseEnc = enc
	}
	if pol.Enabled && (pol.Target == "remote" || pol.Target == "both") && pol.PassphraseEnc == "" {
		writeErr(w, http.StatusBadRequest, "recovery passphrase is required for remote full-system backups")
		return
	}
	saved, err := backup.SaveSystemPolicy(r.Context(), s.d.DB, pol)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.d.Cron != nil {
		if err := s.d.Cron.RegisterSystem(saved.Enabled, saved.Cron, saved.Timezone, func(ctx context.Context) {
			p := backup.LoadSystemPolicy(ctx, s.d.DB)
			_, _ = s.runSystemBackupJob(ctx, "cron", s.decryptSystemPass(p), p.Target, p.ProviderID, p.VerifyAfter, false)
		}); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	nextRun := ""
	if s.d.Cron != nil {
		nextRun = s.d.Cron.SystemNextRun()
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": saved, "next_run_at": nextRun})
}

func (s *Server) listSystemBackups(w http.ResponseWriter, r *http.Request) {
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	entries := backup.LoadSystemIndex(r.Context(), s.d.DB)
	nextRun := ""
	if s.d.Cron != nil {
		nextRun = s.d.Cron.SystemNextRun()
	}
	writeJSON(w, http.StatusOK, backup.BuildSystemTimeline(entries, pol, nextRun))
}

func (s *Server) runSystemBackupJob(ctx context.Context, trigger, passphrase, target, providerID string, verifyAfter, allowKeyPlain bool) (*core.Job, error) {
	pol := backup.LoadSystemPolicy(ctx, s.d.DB)
	if target == "" {
		target = pol.Target
	}
	if providerID == "" {
		providerID = pol.ProviderID
	}
	if passphrase == "" {
		passphrase = s.decryptSystemPass(pol)
	}
	var cfgPath, keyPath, dataDir string
	if s.d.Config != nil {
		cfgPath = s.d.ConfigPath
		keyPath = s.d.Config.KeyPath
		dataDir = s.d.Config.DataDir
	}
	return s.d.Runner.Run(ctx, jobs.Spec{Kind: "system_backup", ProviderID: providerID}, func(jCtx context.Context, emit jobs.Emit, job *core.Job) (int64, error) {
		ent, err := backup.CreateSystemBackup(jCtx, backup.CreateSystemOpts{
			ID:            job.ID,
			DB:            s.d.DB,
			Cipher:        s.d.Cipher,
			DataDir:       dataDir,
			KeyPath:       keyPath,
			ConfigPath:    cfgPath,
			OutDir:        s.systemBackupsDir(),
			EngineVersion: s.d.Version,
			Passphrase:    passphrase,
			Trigger:       trigger,
			Target:        target,
			ProviderID:    providerID,
			VerifyAfter:   verifyAfter,
			AllowKeyPlain: allowKeyPlain,
		}, emit)
		if err != nil {
			s.emitSystemBackupEvent(jCtx, "system.backup", "failed", err.Error(), map[string]any{"job_id": job.ID})
			return 1, err
		}
		entries := backup.LoadSystemIndex(jCtx, s.d.DB)
		entries = append(entries, *ent)
		if err := backup.SaveSystemIndex(jCtx, s.d.DB, entries); err != nil {
			return 1, err
		}
		job.ArtifactKey = ent.Key
		job.SHA256 = ent.SHA256
		job.SizeBytes = ent.SizeBytes
		if _, pruned, pErr := backup.ApplySystemRetention(jCtx, s.d.DB, s.d.Cipher, s.systemBackupsDir(), pol, ent.Verified); pErr != nil {
			emit("stderr", "[stage:retention] partial prune warning: "+pErr.Error())
		} else if len(pruned) > 0 {
			emit("stdout", "[stage:retention] pruned oldest unpinned backup entries")
		}
		s.emitSystemBackupEvent(jCtx, "system.backup", "succeeded", "full-system backup completed", map[string]any{
			"backup_id": ent.ID,
			"verified":  ent.Verified,
		})
		return 0, nil
	})
}

func (s *Server) triggerSystemBackup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Passphrase    string `json:"passphrase"`
		Target        string `json:"target"`
		ProviderID    string `json:"provider_id"`
		VerifyAfter   *bool  `json:"verify_after"`
		AllowKeyPlain bool   `json:"allow_key_only"`
	}
	_ = readJSON(w, r, &req)
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	verify := pol.VerifyAfter
	if req.VerifyAfter != nil {
		verify = *req.VerifyAfter
	}
	pass := strings.TrimSpace(req.Passphrase)
	if pass == "" {
		pass = s.decryptSystemPass(pol)
	}
	target := strings.ToLower(strings.TrimSpace(req.Target))
	if target == "" {
		target = pol.Target
	}
	if pass == "" && (target == "remote" || target == "both" || !req.AllowKeyPlain) {
		writeErr(w, http.StatusBadRequest, backup.ErrPassphraseRequired.Error())
		return
	}
	j, err := s.runSystemBackupJob(r.Context(), "manual", pass, target, req.ProviderID, verify, req.AllowKeyPlain)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to start system backup", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) findSystemEntry(ctx context.Context, id string) (int, []backup.SystemEntry, bool) {
	entries := backup.LoadSystemIndex(ctx, s.d.DB)
	for i := range entries {
		if entries[i].ID == id {
			return i, entries, true
		}
	}
	return -1, entries, false
}

func (s *Server) pinSystemBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Pinned bool `json:"pinned"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	idx, entries, ok := s.findSystemEntry(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	entries[idx].Pinned = req.Pinned
	if err := backup.SaveSystemIndex(r.Context(), s.d.DB, entries); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to update pin state", err)
		return
	}
	writeJSON(w, http.StatusOK, entries[idx])
}

func (s *Server) verifySystemBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = readJSON(w, r, &req)
	idx, entries, ok := s.findSystemEntry(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	pass := strings.TrimSpace(req.Passphrase)
	if pass == "" {
		pass = s.decryptSystemPass(pol)
	}
	localPath := filepath.Join(s.systemBackupsDir(), entries[idx].Key)
	if _, err := os.Stat(localPath); err != nil && entries[idx].RemoteKey != "" && entries[idx].ProviderID != "" {
		tmp, tErr := os.CreateTemp("", "sysver-*")
		if tErr != nil {
			safeErr(w, http.StatusInternalServerError, "failed staging verification", tErr)
			return
		}
		localPath = tmp.Name()
		_ = tmp.Close()
		defer os.Remove(localPath)
		if err := backup.Download(r.Context(), s.d.DB, s.d.Cipher, entries[idx].ProviderID, entries[idx].RemoteKey, localPath); err != nil {
			safeErr(w, http.StatusBadGateway, "failed downloading remote backup", err)
			return
		}
	}
	var mk []byte
	if s.d.Config != nil && s.d.Config.KeyPath != "" {
		mk, _ = os.ReadFile(s.d.Config.KeyPath)
	}
	if _, err := backup.VerifySystemArchive(localPath, pass, mk); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	entries[idx].Verified = true
	_ = backup.SaveSystemIndex(r.Context(), s.d.DB, entries)
	writeJSON(w, http.StatusOK, map[string]any{"verified": true, "entry": entries[idx]})
}

func (s *Server) deleteSystemBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	force := r.URL.Query().Get("force") == "true"
	idx, entries, ok := s.findSystemEntry(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	if !force && entries[idx].Pinned {
		writeErr(w, http.StatusConflict, "cannot delete a pinned backup without force=true")
		return
	}
	verifiedCount := 0
	for _, e := range entries {
		if e.Verified {
			verifiedCount++
		}
	}
	if !force && entries[idx].Verified && verifiedCount <= 1 {
		writeErr(w, http.StatusConflict, "cannot delete the last remaining verified backup without force=true")
		return
	}
	// Never remove metadata if remote deletion fails.
	if entries[idx].RemoteKey != "" && entries[idx].ProviderID != "" {
		if err := backup.Delete(r.Context(), s.d.DB, s.d.Cipher, entries[idx].ProviderID, entries[idx].RemoteKey); err != nil {
			safeErr(w, http.StatusBadGateway, "failed deleting remote backup object", err)
			return
		}
	}
	if entries[idx].Key != "" && s.systemBackupsDir() != "" {
		lp := filepath.Join(s.systemBackupsDir(), entries[idx].Key)
		_ = os.Remove(lp)
		_ = os.Remove(lp + ".manifest.json")
	}
	out := append(entries[:idx], entries[idx+1:]...)
	if err := backup.SaveSystemIndex(r.Context(), s.d.DB, out); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed updating backup index", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) analyzeSystemBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Passphrase string `json:"passphrase"`
	}
	_ = readJSON(w, r, &req)
	idx, entries, ok := s.findSystemEntry(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	pass := strings.TrimSpace(req.Passphrase)
	if pass == "" {
		pass = s.decryptSystemPass(pol)
	}
	lp := filepath.Join(s.systemBackupsDir(), entries[idx].Key)
	var mk []byte
	if s.d.Config != nil && s.d.Config.KeyPath != "" {
		mk, _ = os.ReadFile(s.d.Config.KeyPath)
	}
	rep := backup.AnalyzeSystemRestore(lp, pass, mk, freeDiskBytes(s.systemBackupsDir()))
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) restoreSystemBackup(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	var req struct {
		Passphrase      string `json:"passphrase"`
		ConfirmWarnings bool   `json:"confirm_warnings"`
	}
	_ = readJSON(w, r, &req)
	idx, entries, ok := s.findSystemEntry(r.Context(), id)
	if !ok {
		writeErr(w, http.StatusNotFound, "backup not found")
		return
	}
	pol := backup.LoadSystemPolicy(r.Context(), s.d.DB)
	pass := strings.TrimSpace(req.Passphrase)
	if pass == "" {
		pass = s.decryptSystemPass(pol)
	}
	lp := filepath.Join(s.systemBackupsDir(), entries[idx].Key)
	var mk []byte
	if s.d.Config != nil && s.d.Config.KeyPath != "" {
		mk, _ = os.ReadFile(s.d.Config.KeyPath)
	}
	rep := backup.AnalyzeSystemRestore(lp, pass, mk, freeDiskBytes(s.systemBackupsDir()))
	if !rep.Allowed || (len(rep.Warnings) > 0 && !req.ConfirmWarnings) {
		writeJSON(w, http.StatusConflict, rep)
		return
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "system_restore"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		_, rErr := backup.RestoreSystemArchive(jCtx, backup.RestoreSystemOpts{
			ArchivePath: lp,
			Passphrase:  pass,
			MasterKey:   mk,
			DataDir:     s.d.Config.DataDir,
			DBPath:      s.d.Config.DBPath(),
			KeyPath:     s.d.Config.KeyPath,
			ConfigPath:  s.d.ConfigPath,
			SafetyDir:   filepath.Join(s.systemBackupsDir(), "safety"),
			FreeBytes:   freeDiskBytes(s.systemBackupsDir()),
			PostSyncHook: func(c context.Context, _ *backup.SystemManifest, _ jobs.Emit) error {
				if s.d.Caddy != nil {
					_ = s.d.Caddy.Sync(c)
				}
				return nil
			},
		}, emit)
		if rErr != nil {
			s.emitSystemBackupEvent(jCtx, "system.restore", "failed", rErr.Error(), map[string]any{"backup_id": id})
			return 1, rErr
		}
		s.emitSystemBackupEvent(jCtx, "system.restore", "succeeded", "full-system restore completed", map[string]any{"backup_id": id})
		return 0, nil
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed starting system restore", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

// Fresh-server disaster recovery handlers (strictly gated on zero users & zero workloads).

func (s *Server) recoveryStatus(w http.ResponseWriter, r *http.Request) {
	fresh := migrate.CheckFresh(r.Context(), s.d.DB) == nil
	writeJSON(w, http.StatusOK, map[string]any{
		"can_recover": fresh,
		"arch":        runtime.GOARCH,
		"version":     s.d.Version,
	})
}

func (s *Server) recoveryDiscover(w http.ResponseWriter, r *http.Request) {
	if err := migrate.CheckFresh(r.Context(), s.d.DB); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	var cfg backup.StorageConfig
	if err := readJSON(w, r, &cfg); err != nil || strings.TrimSpace(cfg.Bucket) == "" {
		writeErr(w, http.StatusBadRequest, "bucket and storage credentials are required")
		return
	}
	list, err := backup.DiscoverRemoteDirect(r.Context(), cfg)
	if err != nil {
		safeErr(w, http.StatusBadGateway, "failed discovering remote backups", err)
		return
	}
	if list == nil {
		list = []backup.CatalogEntry{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": list, "total": len(list)})
}

func (s *Server) recoveryUpload(w http.ResponseWriter, r *http.Request) {
	if err := migrate.CheckFresh(r.Context(), s.d.DB); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	pass := strings.TrimSpace(r.Header.Get("X-Lightr-Recovery-Passphrase"))
	var masterKey []byte
	if rawKey := strings.TrimSpace(r.Header.Get("X-Lightr-Master-Key")); rawKey != "" {
		if b, err := hex.DecodeString(rawKey); err == nil && len(b) == crypto.KeySize {
			masterKey = b
		}
	}
	if pass == "" && len(masterKey) == 0 {
		writeErr(w, http.StatusBadRequest, backup.ErrPassphraseRequired.Error())
		return
	}
	tmp, err := os.CreateTemp("", "rec-up-*")
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed staging upload", err)
		return
	}
	tp := tmp.Name()
	defer os.Remove(tp)
	_, cErr := io.Copy(tmp, http.MaxBytesReader(w, r.Body, maxRecoveryUploadBytes))
	_ = tmp.Close()
	if cErr != nil {
		writeErr(w, http.StatusRequestEntityTooLarge, "archive upload failed or exceeded size limit")
		return
	}
	res, err := backup.RestoreSystemArchive(r.Context(), backup.RestoreSystemOpts{
		ArchivePath: tp,
		Passphrase:  pass,
		MasterKey:   masterKey,
		DataDir:     s.d.Config.DataDir,
		DBPath:      s.d.Config.DBPath(),
		KeyPath:     s.d.Config.KeyPath,
		ConfigPath:  s.d.ConfigPath,
		FreeBytes:   freeDiskBytes(s.d.Config.DataDir),
		SkipSafety:  true,
		PostSyncHook: func(c context.Context, _ *backup.SystemManifest, _ jobs.Emit) error {
			if s.d.Caddy != nil {
				_ = s.d.Caddy.Sync(c)
			}
			if s.d.DB != nil {
				if node, nErr := s.d.DB.GetNode(c, core.LocalNodeID); nErr == nil {
					node.Status = "online"
					node.Version = s.d.Version
					node.LastSeenAt = core.NowUTC()
					_ = s.d.DB.UpdateNode(c, node)
				}
			}
			return nil
		},
	}, nil)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	_ = shield.LoadPolicy(r.Context(), s.d.DB)
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) recoveryRemoteRestore(w http.ResponseWriter, r *http.Request) {
	if err := migrate.CheckFresh(r.Context(), s.d.DB); err != nil {
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	var req struct {
		Storage    backup.StorageConfig `json:"storage"`
		ObjectKey  string               `json:"object_key"`
		Passphrase string               `json:"passphrase"`
		MasterKey  string               `json:"master_key"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.ObjectKey) == "" || strings.TrimSpace(req.Storage.Bucket) == "" {
		writeErr(w, http.StatusBadRequest, "storage credentials and object_key are required")
		return
	}
	var mk []byte
	if strings.TrimSpace(req.MasterKey) != "" {
		if b, err := hex.DecodeString(strings.TrimSpace(req.MasterKey)); err == nil && len(b) == crypto.KeySize {
			mk = b
		}
	}
	if strings.TrimSpace(req.Passphrase) == "" && len(mk) == 0 {
		writeErr(w, http.StatusBadRequest, backup.ErrPassphraseRequired.Error())
		return
	}
	tmp, err := os.CreateTemp("", "rec-rem-*")
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed staging download", err)
		return
	}
	tp := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(tp)
	if err := backup.DownloadRemoteDirect(r.Context(), req.Storage, req.ObjectKey, tp); err != nil {
		safeErr(w, http.StatusBadGateway, "failed downloading remote recovery archive", err)
		return
	}
	res, err := backup.RestoreSystemArchive(r.Context(), backup.RestoreSystemOpts{
		ArchivePath: tp,
		Passphrase:  strings.TrimSpace(req.Passphrase),
		MasterKey:   mk,
		DataDir:     s.d.Config.DataDir,
		DBPath:      s.d.Config.DBPath(),
		KeyPath:     s.d.Config.KeyPath,
		ConfigPath:  s.d.ConfigPath,
		FreeBytes:   freeDiskBytes(s.d.Config.DataDir),
		SkipSafety:  true,
		PostSyncHook: func(c context.Context, _ *backup.SystemManifest, _ jobs.Emit) error {
			if s.d.Caddy != nil {
				_ = s.d.Caddy.Sync(c)
			}
			if s.d.DB != nil {
				if node, nErr := s.d.DB.GetNode(c, core.LocalNodeID); nErr == nil {
					node.Status = "online"
					node.Version = s.d.Version
					node.LastSeenAt = core.NowUTC()
					_ = s.d.DB.UpdateNode(c, node)
				}
			}
			return nil
		},
	}, nil)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
