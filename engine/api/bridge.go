package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"engine/auth"
	"engine/core"
	"engine/crypto"
)

const bridgeHeader = "X-Lightr-Bridge-Secret"

func isLoopbackOrigin(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return strings.Contains(low, "://127.0.0.1") || strings.Contains(low, "://localhost") || strings.Contains(low, "://[::1]")
}

func isLoopbackHostname(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	return low == "" || low == "127.0.0.1" || low == "localhost" || low == "::1"
}

func (s *Server) panelHost(ctx context.Context) string {
	if s.d.Config != nil {
		if h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(s.d.Config.Hostname)), "."); !isLoopbackHostname(h) {
			return h
		}
	}
	if st, err := s.d.DB.GetSetting(ctx, "hostname"); err == nil {
		if h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(st.Value)), "."); !isLoopbackHostname(h) {
			return h
		}
	}
	return ""
}

func (s *Server) uiOrigin(ctx context.Context) string {
	var fallback string
	if st, err := s.d.DB.GetSetting(ctx, "ui_origin"); err == nil && strings.TrimSpace(st.Value) != "" {
		v := strings.TrimRight(strings.TrimSpace(st.Value), "/")
		if !isLoopbackOrigin(v) {
			return v
		}
		fallback = v
	}
	if s.d.Config != nil && strings.TrimSpace(s.d.Config.UIOrigin) != "" {
		v := strings.TrimRight(strings.TrimSpace(s.d.Config.UIOrigin), "/")
		if !isLoopbackOrigin(v) {
			return v
		}
		if fallback == "" {
			fallback = v
		}
	}
	if host := s.panelHost(ctx); host != "" {
		return "https://" + host
	}
	return fallback
}

func (s *Server) requireBridge(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !auth.VerifyBridgeSecret(r.Context(), s.d.DB, r.Header.Get(bridgeHeader)) {
			writeErr(w, http.StatusUnauthorized, "invalid bridge secret")
			return
		}
		next.ServeHTTP(w, r)
	}
}

// countAltMethods returns total active non-password login methods (passkeys + OAuth/OIDC links).
func (s *Server) countAltMethods(ctx context.Context, userID string) int {
	pks, _ := s.d.DB.ListPasskeys(ctx, userID)
	ids, _ := s.d.DB.ListIdentities(ctx, userID)
	return len(pks) + len(ids)
}

func (s *Server) loginMethods(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	pks, _ := s.d.DB.ListPasskeys(r.Context(), u.ID)
	ids, _ := s.d.DB.ListIdentities(r.Context(), u.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"password_enabled": u.PasswordEnabled,
		"totp_enabled":     u.TOTPEnabled,
		"passkeys":         pks,
		"identities":       ids,
	})
}

func (s *Server) setPasswordMode(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Enabled bool `json:"enabled"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	// Strict anti-lockout guardrail: never allow disabling password login without an active passkey or SSO identity.
	if !req.Enabled && s.countAltMethods(r.Context(), u.ID) == 0 {
		writeErr(w, http.StatusConflict, "cannot disable password login without at least one passkey or linked SSO identity")
		return
	}
	u.PasswordEnabled = req.Enabled
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"password_enabled": u.PasswordEnabled})
}

// issueLoginURL creates an admin/owner-initiated single-use 10-minute SSO/magic login link.
func (s *Server) issueLoginURL(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email string `json:"email"`
	}
	_ = readJSON(w, r, &req)
	p, _ := currentPrincipal(r.Context())
	var uid string
	if strings.TrimSpace(req.Email) != "" {
		u, err := s.d.DB.GetUserByEmail(r.Context(), req.Email)
		if err != nil {
			writeErr(w, http.StatusNotFound, "user not found")
			return
		}
		if roleRank(u.Role) > roleRank(p.role) {
			writeErr(w, http.StatusForbidden, "cannot issue login link for higher-privileged user")
			return
		}
		uid = u.ID
	} else {
		uid = p.userID
	}
	raw, loginURL, err := auth.IssueLoginToken(r.Context(), s.d.DB, s.uiOrigin(r.Context()), uid, req.Email, p.userID, 10*time.Minute)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": raw, "login_url": loginURL, "ttl_sec": 600})
}

// bridgeRedeem atomically burns a single-use CLI/SSO login token behind the trusted Bridge Secret.
func (s *Server) bridgeRedeem(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Token) == "" {
		writeErr(w, http.StatusBadRequest, "token is required")
		return
	}
	lt, err := auth.ConsumeLoginToken(r.Context(), s.d.DB, req.Token)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	cnt, _ := s.d.DB.CountUsers(r.Context())
	if cnt == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"setup_required": true})
		return
	}
	var u *core.User
	if lt.UserID != "" {
		u, err = s.d.DB.GetUser(r.Context(), lt.UserID)
	} else if lt.Email != "" {
		u, err = s.d.DB.GetUserByEmail(r.Context(), lt.Email)
	} else {
		// No implicit owner fallback when target identity is blank.
		writeErr(w, http.StatusUnauthorized, "login token missing target user identity")
		return
	}
	if err != nil || u == nil || u.Disabled {
		writeErr(w, http.StatusUnauthorized, "user unavailable")
		return
	}
	if s.guard != nil {
		s.guard.RecordSuccess("password", clientIP(r), u.Email)
		if u.Username != "" {
			s.guard.RecordSuccess("password", clientIP(r), u.Username)
		}
	}
	var activeOrg string
	if orgs, err := s.d.DB.ListUserOrgs(r.Context(), u.ID); err == nil && len(orgs) > 0 {
		activeOrg = orgs[0].ID
	}
	tok, _, err := s.issueSession(r.Context(), w, r, u.ID, activeOrg)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	setAuditUser(r.Context(), u.ID)
	setAuditOrg(r.Context(), activeOrg)
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "active_org_id": activeOrg, "token": tok})
}

// validateRedirectEndpoint rejects untrusted redirect URLs outside the exact Frontend URL.
func (s *Server) validateRedirect(ctx context.Context, raw string) error {
	return auth.ValidateFrontendRedirect(s.uiOrigin(ctx), raw)
}

var _ = crypto.HashToken
