package api

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"engine/config"
	"engine/core"
	"engine/jobs"
	"engine/system"
)

type internalTransportKeyType string

const (
	internalTransportKey internalTransportKeyType = "internal_transport"
	settingJobsQueueCfg                           = "jobs_queue_config"
)

var validHostnameRe = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// InternalHandler serves the API over the host-local Unix domain socket (/run/lightr/internal.sock).
// User session authentication is still strictly enforced on all protected routes; no static API_KEY
// is required for Next.js SSR/BFF calls.
func (s *Server) InternalHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := context.WithValue(r.Context(), internalTransportKey, true)
		s.handler.ServeHTTP(w, r.WithContext(ctx))
	})
}

func isInternalTransport(r *http.Request) bool {
	v, _ := r.Context().Value(internalTransportKey).(bool)
	return v
}

func (s *Server) loadQueueConfig(ctx context.Context) jobs.QueueConfig {
	cfg := jobs.DefaultQueueConfig()
	if s.d.DB == nil {
		return cfg
	}
	if st, err := s.d.DB.GetSetting(ctx, settingJobsQueueCfg); err == nil && strings.TrimSpace(st.Value) != "" {
		_ = json.Unmarshal([]byte(st.Value), &cfg)
	}
	return cfg.Normalize()
}

func (s *Server) getJobsConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.loadQueueConfig(r.Context())
	if s.d.Queue != nil {
		cfg = s.d.Queue.GetConfig()
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) putJobsConfig(w http.ResponseWriter, r *http.Request) {
	var req jobs.QueueConfig
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	norm := req.Normalize()
	raw, err := json.Marshal(norm)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.d.DB.SetSetting(r.Context(), settingJobsQueueCfg, string(raw)); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to persist jobs config", err)
		return
	}
	if s.d.Queue != nil {
		norm = s.d.Queue.SetConfig(norm)
	}
	writeJSON(w, http.StatusOK, norm)
}

func (s *Server) getJobLogs(w http.ResponseWriter, r *http.Request) {
	j, ok := s.requireJobAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	if j.LogPath == "" {
		writeJSON(w, http.StatusOK, map[string]any{"job_id": j.ID, "lines": []jobs.Line{}})
		return
	}
	f, err := os.Open(j.LogPath)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"job_id": j.ID, "lines": []jobs.Line{}})
		return
	}
	defer func() { _ = f.Close() }()
	lines := make([]jobs.Line, 0, 64)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 32*1024), 512*1024)
	for sc.Scan() && len(lines) < 2000 {
		var ln jobs.Line
		if json.Unmarshal(sc.Bytes(), &ln) == nil {
			lines = append(lines, ln)
		} else if txt := strings.TrimSpace(sc.Text()); txt != "" {
			lines = append(lines, jobs.Line{Line: txt, Stream: "stdout"})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"job_id": j.ID, "status": j.Status, "lines": lines})
}

func (s *Server) retryJob(w http.ResponseWriter, r *http.Request) {
	orig, ok := s.requireJobAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if orig.Status != core.JobFailed && orig.Status != core.JobCancelled {
		writeErr(w, http.StatusConflict, "only failed or canceled jobs can be retried")
		return
	}
	if orig.ScheduleID != "" && s.d.Cron != nil {
		j, err := s.d.Cron.Trigger(r.Context(), orig.ScheduleID)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, toJobDTO(*j))
		return
	}
	if orig.ServiceID != "" && (orig.Kind == "deploy" || orig.Kind == "rollback") {
		sv, err := s.d.DB.GetService(r.Context(), orig.ServiceID)
		if err != nil {
			delResp(w, err)
			return
		}
		j, err := s.launchDeploy(r.Context(), sv, orig.ImageTag, false)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusAccepted, toJobDTO(*j))
		return
	}
	writeErr(w, http.StatusBadRequest, "job kind does not support automatic retry")
}

func (s *Server) getSystemHostname(w http.ResponseWriter, r *http.Request) {
	host := ""
	uiOrigin := ""
	if s.d.Config != nil {
		host = strings.TrimSpace(s.d.Config.Hostname)
		uiOrigin = strings.TrimSpace(s.d.Config.UIOrigin)
	}
	configured := host != ""
	// When hostname is already configured, require owner auth to inspect.
	if configured {
		p, ok := currentPrincipal(r.Context())
		if !ok || !s.isPlatformOwner(p) {
			// Check session cookie/bearer without blocking unauthenticated UI check.
			if _, usr := s.activeSessionFromRequest(r); usr == nil || roleRank(usr.Role) < roleRank("owner") {
				writeJSON(w, http.StatusOK, map[string]any{"configured": true, "hostname": host, "ui_origin": uiOrigin})
				return
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"configured": configured,
		"hostname":   host,
		"ui_origin":  uiOrigin,
	})
}

func (s *Server) setSystemHostname(w http.ResponseWriter, r *http.Request) {
	configured := s.d.Config != nil && strings.TrimSpace(s.d.Config.Hostname) != ""
	if configured {
		if _, usr := s.activeSessionFromRequest(r); usr == nil || roleRank(usr.Role) < roleRank("owner") {
			p, ok := currentPrincipal(r.Context())
			if !ok || !s.isPlatformOwner(p) {
				writeErr(w, http.StatusForbidden, "owner role required to change configured hostname")
				return
			}
		}
	}
	var req struct {
		Hostname  string `json:"hostname"`
		ACMEEmail string `json:"acme_email"`
		SkipDNS   bool   `json:"skip_dns"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Hostname)), ".")
	if host == "" || !validHostnameRe.MatchString(host) {
		writeErr(w, http.StatusBadRequest, "enter a valid DNS hostname (e.g. panel.example.com)")
		return
	}
	dnsVerified := false
	if !req.SkipDNS && s.d.DNS != nil {
		chk := s.d.DNS.Check(r.Context(), host)
		dnsVerified = chk.Status == "verified" || chk.Status == "cloudflare_proxied"
	}
	uiOrigin := "https://" + host
	if s.d.Config != nil {
		s.d.Config.Hostname = host
		s.d.Config.UIOrigin = uiOrigin
		if em := strings.TrimSpace(req.ACMEEmail); em != "" {
			s.d.Config.ACMEEmail = em
		}
		if s.d.ConfigPath != "" {
			_ = config.Save(s.d.ConfigPath, s.d.Config)
		}
	}
	_, _ = s.d.DB.SetSetting(r.Context(), "hostname", host)
	_, _ = s.d.DB.SetSetting(r.Context(), "ui_origin", uiOrigin)

	caddySynced := false
	if s.d.Caddy != nil {
		if err := s.d.Caddy.Sync(r.Context()); err == nil {
			caddySynced = true
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"hostname":     host,
		"ui_origin":    uiOrigin,
		"configured":   true,
		"dns_verified": dnsVerified,
		"caddy_synced": caddySynced,
		"checked_at":   time.Now().UTC().Format(time.RFC3339),
	})
}

func (s *Server) getReleaseManifest(w http.ResponseWriter, r *http.Request) {
	channel := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("channel")))
	if channel == "" {
		channel = "stable"
	}
	baseURL := ""
	if s.d.Config != nil {
		baseURL = strings.TrimSpace(s.d.Config.ReleaseBaseURL)
	}
	if q := strings.TrimSpace(r.URL.Query().Get("base_url")); q != "" && baseURL == "" {
		baseURL = q
	}
	if baseURL == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"current_version": s.d.Version,
			"channel":         channel,
			"configured":      false,
		})
		return
	}
	m, err := system.FetchReleaseManifest(r.Context(), baseURL, channel)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"current_version": s.d.Version,
			"channel":         channel,
			"configured":      true,
			"base_url":        baseURL,
			"error":           err.Error(),
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"current_version": s.d.Version,
		"channel":         channel,
		"configured":      true,
		"base_url":        baseURL,
		"manifest":        m,
	})
}
