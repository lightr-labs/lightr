package api

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/jobs"
	"engine/system"
)

const (
	settingGateMode         = "release_gate_mode"
	settingGateAllowed      = "release_allowed_versions"
	settingGateMin          = "release_min_version"
	settingPairedFrontend   = "release_paired_frontend"
	settingPrevFrontend     = "release_prev_frontend"
	settingPrevBackend      = "release_prev_backend"
	settingSyncState        = "release_sync_state"
	settingTransitionUntil  = "release_transition_until"
	settingLastSyncAt       = "release_last_sync_at"
	settingLastHookStatus   = "release_last_hook_status"
	settingTargetManifest   = "release_target_manifest"
	settingDeployHookEnc    = "release_deploy_hook_enc"
	deployHookAAD           = "settings:release_deploy_hook:url"
	headerFrontendVer       = "X-Lightr-Frontend-Version"
	defaultTransitionWindow = 5 * time.Minute
)

// ReleaseGate holds backend-enforced frontend compatibility and release permission rules.
type ReleaseGate struct {
	Mode              string   `json:"mode"`
	AllowedVersions   []string `json:"allowed_versions"`
	MinVersion        string   `json:"min_version,omitempty"`
	BackendVersion    string   `json:"backend_version"`
	CapabilityVersion string   `json:"capability_version"`
	PairedFrontend    string   `json:"paired_frontend,omitempty"`
	SyncStatus        string          `json:"sync_status"`
	TransitionActive  bool            `json:"transition_active"`
	ManualOnly        bool            `json:"manual_only"`
	Edition           string          `json:"edition,omitempty"`
	Features          map[string]bool `json:"features,omitempty"`
}

// HandshakeResult reports whether a target frontend release is permitted by the backend.
type HandshakeResult struct {
	Allowed           bool     `json:"allowed"`
	LockState         string   `json:"lock_state,omitempty"`
	Reason            string   `json:"reason,omitempty"`
	RequestedVersion  string   `json:"requested_version,omitempty"`
	BackendVersion    string   `json:"backend_version"`
	CapabilityVersion string   `json:"capability_version"`
	GateMode          string   `json:"gate_mode"`
	AllowedVersions   []string `json:"allowed_versions"`
	MinVersion        string   `json:"min_version,omitempty"`
	PairedFrontend    string   `json:"paired_frontend,omitempty"`
	SyncStatus        string          `json:"sync_status"`
	TransitionActive  bool            `json:"transition_active"`
	ManualOnly        bool            `json:"manual_only"`
	Edition           string          `json:"edition,omitempty"`
	Features          map[string]bool `json:"features,omitempty"`
}

func (s *Server) settingVal(ctx context.Context, key string) string {
	if s.d.DB == nil {
		return ""
	}
	if st, err := s.d.DB.GetSetting(ctx, key); err == nil {
		return strings.TrimSpace(st.Value)
	}
	return ""
}

func (s *Server) releasePubKey() (ed25519.PublicKey, error) {
	if len(s.d.ReleasePubKey) == ed25519.PublicKeySize {
		return s.d.ReleasePubKey, nil
	}
	raw := strings.TrimSpace(system.ReleasePublicKeyHex)
	if raw == "" {
		return nil, errors.New("release verification key not configured")
	}
	b, err := hex.DecodeString(raw)
	if err != nil || len(b) != ed25519.PublicKeySize {
		return nil, errors.New("invalid release verification key")
	}
	return ed25519.PublicKey(b), nil
}

func (s *Server) releaseOrigins() []string {
	if len(s.d.ReleaseOrigins) > 0 {
		return s.d.ReleaseOrigins
	}
	return system.AllowedUpdateOrigins
}

func (s *Server) transitionActive(ctx context.Context) bool {
	raw := s.settingVal(ctx, settingTransitionUntil)
	if raw == "" {
		return false
	}
	t, err := time.Parse(time.RFC3339, raw)
	return err == nil && time.Now().UTC().Before(t)
}

func (s *Server) loadTargetManifest(ctx context.Context) *system.PairedManifest {
	raw := s.settingVal(ctx, settingTargetManifest)
	if raw == "" {
		return nil
	}
	var m system.PairedManifest
	if json.Unmarshal([]byte(raw), &m) != nil {
		return nil
	}
	return &m
}

func (s *Server) loadReleaseGate(ctx context.Context) ReleaseGate {
	g := ReleaseGate{
		Mode:              "allowlist",
		AllowedVersions:   []string{},
		BackendVersion:    s.d.Version,
		CapabilityVersion: s.d.Version,
		ManualOnly:        true,
	}
	if s.d.DB == nil {
		g.SyncStatus = system.SyncSynced
		return g
	}
	if m := strings.ToLower(s.settingVal(ctx, settingGateMode)); m == "allowlist" || m == "strict" || m == "open" {
		g.Mode = m
	}
	if raw := s.settingVal(ctx, settingGateAllowed); raw != "" {
		seen := map[string]bool{}
		for _, part := range strings.Split(raw, ",") {
			v := strings.TrimSpace(part)
			if v != "" && !seen[v] {
				seen[v] = true
				g.AllowedVersions = append(g.AllowedVersions, v)
			}
		}
	}
	g.MinVersion = s.settingVal(ctx, settingGateMin)
	g.PairedFrontend = s.settingVal(ctx, settingPairedFrontend)
	g.TransitionActive = s.transitionActive(ctx)
	target := s.loadTargetManifest(ctx)
	var tb, tf string
	if target != nil {
		tb, tf = target.BackendVersion, target.FrontendRelease
	}
	g.SyncStatus = system.EvaluateSyncStatus(s.d.Version, g.PairedFrontend, tb, tf, g.TransitionActive)
	if st := s.settingVal(ctx, settingSyncState); st == system.SyncMismatched && !g.TransitionActive {
		g.SyncStatus = system.SyncMismatched
	}
	return g
}

func (s *Server) saveReleaseGate(ctx context.Context, g ReleaseGate) (ReleaseGate, error) {
	mode := strings.ToLower(strings.TrimSpace(g.Mode))
	if mode == "" {
		mode = "allowlist"
	}
	if mode != "allowlist" && mode != "strict" && mode != "open" {
		return g, errBadInput("gate mode must be allowlist, strict, or open")
	}
	seen := map[string]bool{}
	clean := make([]string, 0, len(g.AllowedVersions))
	for _, raw := range g.AllowedVersions {
		v := strings.TrimSpace(raw)
		if v != "" && !seen[v] {
			seen[v] = true
			clean = append(clean, v)
		}
	}
	minVer := strings.TrimSpace(g.MinVersion)
	if _, err := s.d.DB.SetSetting(ctx, settingGateMode, mode); err != nil {
		return g, err
	}
	if _, err := s.d.DB.SetSetting(ctx, settingGateAllowed, strings.Join(clean, ",")); err != nil {
		return g, err
	}
	if _, err := s.d.DB.SetSetting(ctx, settingGateMin, minVer); err != nil {
		return g, err
	}
	return s.loadReleaseGate(ctx), nil
}

// EvaluateRelease denies unapproved or newer-than-backend frontend releases by default.
func (s *Server) EvaluateRelease(ctx context.Context, requested string) HandshakeResult {
	g := s.loadReleaseGate(ctx)
	req := strings.TrimSpace(requested)
	res := HandshakeResult{
		RequestedVersion:  req,
		BackendVersion:    g.BackendVersion,
		CapabilityVersion: g.CapabilityVersion,
		GateMode:          g.Mode,
		AllowedVersions:   g.AllowedVersions,
		MinVersion:        g.MinVersion,
		PairedFrontend:    g.PairedFrontend,
		SyncStatus:        g.SyncStatus,
		TransitionActive:  g.TransitionActive,
		ManualOnly:        true,
	}
	if s.license != nil {
		res.Edition, res.Features = s.license.Features(ctx)
	}
	if req == "" {
		res.LockState = "release_version_required"
		res.Reason = "frontend release identifier is required"
		return res
	}
	if slices.Contains(g.AllowedVersions, req) {
		res.Allowed = true
		return res
	}
	// Preserve active sessions gracefully during an active lockstep transition window.
	if g.TransitionActive && g.PairedFrontend != "" {
		prev := s.settingVal(ctx, settingPrevFrontend)
		if prev != "" && req == prev {
			res.Allowed = true
			res.LockState = system.SyncSyncing
			res.Reason = "paired frontend deployment is completing"
			return res
		}
	}
	if cmp, ok := system.CompareVersions(req, g.BackendVersion); ok && cmp > 0 {
		res.LockState = "backend_upgrade_required"
		res.Reason = "frontend release is newer than backend; upgrade backend and permit release first"
		return res
	}
	if g.MinVersion != "" {
		if cmp, ok := system.CompareVersions(req, g.MinVersion); ok && cmp < 0 {
			res.LockState = "frontend_upgrade_required"
			res.Reason = "frontend release is below minimum compatible revision"
			return res
		}
	}
	if g.Mode == "open" {
		res.Allowed = true
		return res
	}
	res.LockState = "release_not_permitted"
	res.Reason = "frontend release is not explicitly permitted by backend"
	return res
}

type errBadInput string

func (e errBadInput) Error() string { return string(e) }

// releaseGate blocks normal data operations when a caller declares an unpermitted or mismatched frontend release.
func (s *Server) releaseGate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ver := strings.TrimSpace(r.Header.Get(headerFrontendVer))
		if ver == "" {
			next.ServeHTTP(w, r)
			return
		}
		p := r.URL.Path
		if p == "/healthz" ||
			p == "/v1/openapi.json" ||
			p == "/v1/auth/status" ||
			p == "/v1/auth/capabilities" ||
			p == "/v1/auth/login" ||
			p == "/v1/auth/logout" ||
			p == "/v1/auth/setup" ||
			p == "/v1/auth/bridge/redeem" ||
			p == "/v1/migrate/status" ||
			p == "/v1/migrate/receive" ||
			strings.HasPrefix(p, "/v1/recovery/") ||
			p == "/v1/release/handshake" ||
			p == "/v1/release/prebuild" ||
			p == "/v1/release/status" ||
			p == "/v1/release/gate" ||
			strings.HasPrefix(p, "/v1/release/approve") ||
			strings.HasPrefix(p, "/v1/system/update") {
			next.ServeHTTP(w, r)
			return
		}
		res := s.EvaluateRelease(r.Context(), ver)
		if !res.Allowed {
			writeJSON(w, http.StatusUpgradeRequired, res)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) releaseHandshake(w http.ResponseWriter, r *http.Request) {
	ver := strings.TrimSpace(r.URL.Query().Get("frontend_version"))
	if ver == "" {
		ver = strings.TrimSpace(r.Header.Get(headerFrontendVer))
	}
	writeJSON(w, http.StatusOK, s.EvaluateRelease(r.Context(), ver))
}

// releasePrebuild enforces zero-auto-deploy builds authenticated by the pairing secret.
func (s *Server) releasePrebuild(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Candidate string `json:"candidate"`
	}
	if r.Method == http.MethodPost {
		_ = readJSON(w, r, &req)
	}
	cand := strings.TrimSpace(req.Candidate)
	if cand == "" {
		cand = strings.TrimSpace(r.URL.Query().Get("candidate"))
	}
	paired := s.settingVal(r.Context(), settingPairedFrontend)
	if cand == "" || paired == "" || cand != paired {
		writeJSON(w, http.StatusOK, map[string]any{
			"build":           false,
			"decision":        "skip",
			"candidate":       cand,
			"paired_frontend": paired,
			"reason":          "candidate does not match the backend-approved paired release",
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"build":           true,
		"decision":        "approve",
		"candidate":       cand,
		"paired_frontend": paired,
	})
}

func (s *Server) getReleaseStatus(w http.ResponseWriter, r *http.Request) {
	g := s.loadReleaseGate(r.Context())
	target := s.loadTargetManifest(r.Context())
	var targetBackend, targetFrontend, protocolRev string
	var notes *system.ReleaseNotes
	if target != nil {
		targetBackend = target.BackendVersion
		targetFrontend = target.FrontendRelease
		protocolRev = target.ProtocolRevision
		notes = target.Notes
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"backend_version":      s.d.Version,
		"frontend_version":     g.PairedFrontend,
		"target_backend":       targetBackend,
		"target_frontend":      targetFrontend,
		"protocol_revision":    protocolRev,
		"sync_status":          g.SyncStatus,
		"transition_active":    g.TransitionActive,
		"last_sync_at":         s.settingVal(r.Context(), settingLastSyncAt),
		"last_hook_status":     s.settingVal(r.Context(), settingLastHookStatus),
		"deploy_hook_set":      s.settingVal(r.Context(), settingDeployHookEnc) != "",
		"manual_only":          true,
		"auto_update_disabled": true,
		"notes":                notes,
	})
}

func (s *Server) getReleaseGate(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.loadReleaseGate(r.Context()))
}

func (s *Server) putReleaseGate(w http.ResponseWriter, r *http.Request) {
	var req ReleaseGate
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	saved, err := s.saveReleaseGate(r.Context(), req)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) approveRelease(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Version string `json:"version"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Version) == "" {
		writeErr(w, http.StatusBadRequest, "version is required")
		return
	}
	ver := strings.TrimSpace(req.Version)
	g := s.loadReleaseGate(r.Context())
	g.AllowedVersions = append(g.AllowedVersions, ver)
	saved, err := s.saveReleaseGate(r.Context(), g)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to approve release", err)
		return
	}
	_, _ = s.d.DB.SetSetting(r.Context(), settingPairedFrontend, ver)
	writeJSON(w, http.StatusOK, saved)
}

func (s *Server) revokeRelease(w http.ResponseWriter, r *http.Request) {
	target := strings.TrimSpace(r.PathValue("version"))
	g := s.loadReleaseGate(r.Context())
	out := make([]string, 0, len(g.AllowedVersions))
	for _, v := range g.AllowedVersions {
		if v != target {
			out = append(out, v)
		}
	}
	g.AllowedVersions = out
	saved, err := s.saveReleaseGate(r.Context(), g)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to revoke release", err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func maskHookURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "configured"
	}
	return u.Scheme + "://" + u.Host + "/***"
}

func (s *Server) getDeployHook(w http.ResponseWriter, r *http.Request) {
	enc := s.settingVal(r.Context(), settingDeployHookEnc)
	if enc == "" {
		writeJSON(w, http.StatusOK, map[string]any{"configured": false})
		return
	}
	masked := "configured"
	if s.d.Cipher != nil {
		if pt, err := s.d.Cipher.Decrypt(enc, deployHookAAD); err == nil {
			masked = maskHookURL(pt)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"configured": true, "masked_url": masked})
}

func (s *Server) putDeployHook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.URL) == "" {
		writeErr(w, http.StatusBadRequest, "url is required")
		return
	}
	raw := strings.TrimSpace(req.URL)
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil {
		writeErr(w, http.StatusBadRequest, "invalid deploy hook url")
		return
	}
	if !strings.EqualFold(u.Scheme, "https") && !(s.d.AllowLoopbackRelease && strings.EqualFold(u.Scheme, "http")) {
		writeErr(w, http.StatusBadRequest, "deploy hook must use https")
		return
	}
	if err := crypto.CheckURL(r.Context(), raw, s.d.AllowLoopbackRelease); err != nil {
		writeErr(w, http.StatusBadRequest, "deploy hook blocked by outbound guard")
		return
	}
	if s.d.Cipher == nil {
		writeErr(w, http.StatusInternalServerError, "cipher unavailable")
		return
	}
	enc, err := s.d.Cipher.Encrypt(raw, deployHookAAD)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed encrypting deploy hook", err)
		return
	}
	if _, err := s.d.DB.SQL().ExecContext(r.Context(), `
		INSERT INTO settings (key, value, secret, updated_at) VALUES (?, ?, 1, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value, secret = 1, updated_at = excluded.updated_at`,
		settingDeployHookEnc, enc, core.NowUTC()); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed saving deploy hook", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"configured": true, "masked_url": maskHookURL(raw)})
}

func (s *Server) deleteDeployHook(w http.ResponseWriter, r *http.Request) {
	if s.d.DB != nil {
		_, _ = s.d.DB.SQL().ExecContext(r.Context(), `DELETE FROM settings WHERE key = ?`, settingDeployHookEnc)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) checkPairedRelease(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ManifestURL string                 `json:"manifest_url"`
		Manifest    *system.PairedManifest `json:"manifest"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pub, err := s.releasePubKey()
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	var m system.PairedManifest
	if req.Manifest != nil {
		m = *req.Manifest
	} else if strings.TrimSpace(req.ManifestURL) != "" {
		if err := crypto.CheckURL(r.Context(), req.ManifestURL, s.d.AllowLoopbackRelease); err != nil {
			writeErr(w, http.StatusBadRequest, "manifest source blocked by outbound guard")
			return
		}
		rt := s.d.ReleaseTransport
		if rt == nil {
			rt = crypto.SafeTransport(s.d.AllowLoopbackRelease)
		}
		cli := &http.Client{Transport: rt, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		resp, dErr := cli.Get(strings.TrimSpace(req.ManifestURL))
		if dErr != nil || resp.StatusCode >= 300 {
			if resp != nil {
				_ = resp.Body.Close()
			}
			writeErr(w, http.StatusBadGateway, "failed fetching paired release manifest")
			return
		}
		dErr = json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&m)
		_ = resp.Body.Close()
		if dErr != nil {
			writeErr(w, http.StatusBadRequest, "invalid manifest payload")
			return
		}
	} else {
		writeErr(w, http.StatusBadRequest, "manifest or manifest_url is required")
		return
	}
	if err := system.VerifyManifest(pub, m); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	mb, _ := json.Marshal(m)
	_, _ = s.d.DB.SetSetting(r.Context(), settingTargetManifest, string(mb))
	st := system.EvaluateSyncStatus(s.d.Version, s.settingVal(r.Context(), settingPairedFrontend), m.BackendVersion, m.FrontendRelease, s.transitionActive(r.Context()))
	_, _ = s.d.DB.SetSetting(r.Context(), settingSyncState, st)
	writeJSON(w, http.StatusOK, map[string]any{
		"verified":          true,
		"channel":           m.Channel,
		"backend_version":   m.BackendVersion,
		"commit":            m.Commit,
		"frontend_release":  m.FrontendRelease,
		"protocol_revision": m.ProtocolRevision,
		"published_at":      m.PublishedAt,
		"sync_status":       st,
		"notes":             m.Notes,
	})
}

func (s *Server) fireDeployHook(ctx context.Context, hookURL string, m system.PairedManifest) error {
	if err := crypto.CheckURL(ctx, hookURL, s.d.AllowLoopbackRelease); err != nil {
		return err
	}
	rt := s.d.ReleaseTransport
	if rt == nil {
		rt = crypto.SafeTransport(s.d.AllowLoopbackRelease)
	}
	cli := &http.Client{Transport: rt, Timeout: 20 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	body, _ := json.Marshal(map[string]string{
		"backend_version":  m.BackendVersion,
		"frontend_release": m.FrontendRelease,
		"protocol":         m.ProtocolRevision,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, hookURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	if resp.StatusCode >= 300 {
		return errors.New("deploy hook returned non-success status")
	}
	return nil
}

func (s *Server) runLockstepUpdate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Manifest      system.PairedManifest `json:"manifest"`
		TransitionSec int                   `json:"transition_sec"`
		FailAfterStep string                `json:"fail_after_step"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pub, err := s.releasePubKey()
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if err := system.VerifyManifest(pub, req.Manifest); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	trans := time.Duration(req.TransitionSec) * time.Second
	if trans <= 0 {
		trans = defaultTransitionWindow
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "install"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		prevFrontend := s.settingVal(jCtx, settingPairedFrontend)
		prevBackend := s.d.Version
		revertGate := func() {
			if prevFrontend != "" {
				_, _ = s.d.DB.SetSetting(jCtx, settingPairedFrontend, prevFrontend)
				g := s.loadReleaseGate(jCtx)
				g.AllowedVersions = []string{prevFrontend}
				_, _ = s.saveReleaseGate(jCtx, g)
			}
			_, _ = s.d.DB.SetSetting(jCtx, settingTransitionUntil, "")
			_, _ = s.d.DB.SetSetting(jCtx, settingSyncState, system.SyncSynced)
		}

		emit("stdout", "[stage:verify] signed paired release manifest verified")
		s.publishShieldEvent(jCtx, "release.lockstep", "started", "lockstep update started", map[string]any{"target_backend": req.Manifest.BackendVersion, "target_frontend": req.Manifest.FrontendRelease})

		emit("stdout", "[stage:snapshot] creating mandatory pre-update safety snapshot")
		if s.d.Config != nil && s.d.DB != nil {
			_ = os.MkdirAll(s.d.Config.BackupsDir(), 0o700)
			snapPath := filepath.Join(s.d.Config.BackupsDir(), "pre-update-state.db")
			_ = s.d.DB.Checkpoint(jCtx)
			_ = os.Remove(snapPath)
			_, _ = s.d.DB.SQL().ExecContext(jCtx, "VACUUM INTO ?", snapPath)
		}

		emit("stdout", "[stage:upgrade] applying signed backend upgrade")
		if err := system.UpdateWithOptions(jCtx, system.UpdateOptions{
			URL:            req.Manifest.ArtifactURL,
			Channel:        req.Manifest.Channel,
			Version:        req.Manifest.BackendVersion,
			CurrentVersion: s.d.Version,
			ExpectedSHA:    req.Manifest.ArtifactSHA256,
			Signature:      req.Manifest.ArtifactSignature,
			PublicKey:      pub,
			AllowedOrigins: s.releaseOrigins(),
			TargetPath:     s.d.UpdateTarget,
			Restart:        false,
			Transport:      s.d.ReleaseTransport,
			AllowLoopback:  s.d.AllowLoopbackRelease,
		}); err != nil {
			revertGate()
			s.publishShieldEvent(jCtx, "release.failed", "failed", err.Error(), nil)
			return 1, err
		}

		emit("stdout", "[stage:health] running post-update integrity and health verification")
		var integ string
		if req.FailAfterStep == "health" || s.d.DB.SQL().QueryRowContext(jCtx, "PRAGMA integrity_check;").Scan(&integ) != nil || strings.ToLower(integ) != "ok" {
			emit("stdout", "[stage:rollback] health verification failed; reverting backend and gate")
			_ = system.Rollback(s.d.UpdateTarget, false)
			revertGate()
			s.publishShieldEvent(jCtx, "release.rollback", "reverted", "post-update verification failed", nil)
			return 1, errors.New("post-update health verification failed")
		}

		emit("stdout", "[stage:unlock] unlocking exact paired frontend release identifier")
		_, _ = s.d.DB.SetSetting(jCtx, settingPrevFrontend, prevFrontend)
		_, _ = s.d.DB.SetSetting(jCtx, settingPrevBackend, prevBackend)
		_, _ = s.d.DB.SetSetting(jCtx, settingPairedFrontend, req.Manifest.FrontendRelease)
		g := s.loadReleaseGate(jCtx)
		g.AllowedVersions = []string{req.Manifest.FrontendRelease}
		_, _ = s.saveReleaseGate(jCtx, g)
		mb, _ := json.Marshal(req.Manifest)
		_, _ = s.d.DB.SetSetting(jCtx, settingTargetManifest, string(mb))
		_, _ = s.d.DB.SetSetting(jCtx, settingTransitionUntil, time.Now().UTC().Add(trans).Format(time.RFC3339))
		_, _ = s.d.DB.SetSetting(jCtx, settingSyncState, system.SyncSyncing)

		hookEnc := s.settingVal(jCtx, settingDeployHookEnc)
		if hookEnc != "" && s.d.Cipher != nil {
			emit("stdout", "[stage:hook] triggering encrypted frontend deployment hook")
			hookURL, dErr := s.d.Cipher.Decrypt(hookEnc, deployHookAAD)
			if dErr != nil || s.fireDeployHook(jCtx, hookURL, req.Manifest) != nil {
				_, _ = s.d.DB.SetSetting(jCtx, settingLastHookStatus, "failed")
				emit("stderr", "[stage:hook] frontend deployment hook trigger failed")
			} else {
				_, _ = s.d.DB.SetSetting(jCtx, settingLastHookStatus, "triggered")
				_, _ = s.d.DB.SetSetting(jCtx, settingLastSyncAt, core.NowUTC())
				emit("stdout", "[stage:hook] frontend deployment hook triggered cleanly")
			}
		} else {
			_, _ = s.d.DB.SetSetting(jCtx, settingLastHookStatus, "manual_ready")
			_, _ = s.d.DB.SetSetting(jCtx, settingLastSyncAt, core.NowUTC())
			emit("stdout", "[stage:hook] no deployment hook configured; paired release ready for manual redeploy")
		}
		s.publishShieldEvent(jCtx, "release.synced", "succeeded", "lockstep release pair activated", map[string]any{"frontend_release": req.Manifest.FrontendRelease})
		emit("stdout", "[stage:done] lockstep update orchestration completed")
		return 0, nil
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed starting lockstep update", err)
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) rollbackPairedRelease(w http.ResponseWriter, r *http.Request) {
	prevFront := s.settingVal(r.Context(), settingPrevFrontend)
	prevBack := s.settingVal(r.Context(), settingPrevBackend)
	if s.d.UpdateTarget != "" {
		_ = system.Rollback(s.d.UpdateTarget, false)
	}
	if prevFront != "" {
		_, _ = s.d.DB.SetSetting(r.Context(), settingPairedFrontend, prevFront)
		g := s.loadReleaseGate(r.Context())
		g.AllowedVersions = []string{prevFront}
		_, _ = s.saveReleaseGate(r.Context(), g)
	}
	_, _ = s.d.DB.SetSetting(r.Context(), settingTransitionUntil, "")
	_, _ = s.d.DB.SetSetting(r.Context(), settingSyncState, system.SyncSynced)
	s.publishShieldEvent(r.Context(), "release.rollback", "reverted", "paired release reverted", map[string]any{"frontend_release": prevFront, "backend_version": prevBack})
	writeJSON(w, http.StatusOK, map[string]any{
		"rolled_back":      true,
		"backend_version":  prevBack,
		"frontend_release": prevFront,
		"sync_status":      system.SyncSynced,
	})
}

func (s *Server) updateStatus(w http.ResponseWriter, r *http.Request) {
	st := system.InspectUpdate(s.d.UpdateTarget, s.d.Version)
	target := s.loadTargetManifest(r.Context())
	resp := map[string]any{
		"current_version":      st.CurrentVersion,
		"manual_only":          st.ManualOnly,
		"auto_update_disabled": st.AutoUpdateDisabled,
		"rollback_available":   st.RollbackAvailable,
		"signed_key_ready":     st.SignedKeyReady,
	}
	if target != nil {
		resp["target_backend"] = target.BackendVersion
		resp["target_frontend"] = target.FrontendRelease
		resp["protocol_revision"] = target.ProtocolRevision
		resp["notes"] = target.Notes
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) updateRollback(w http.ResponseWriter, _ *http.Request) {
	if err := system.Rollback(s.d.UpdateTarget, s.d.UpdateTarget == ""); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"rolled_back": true})
}
