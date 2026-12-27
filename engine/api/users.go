package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"engine/auth"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/email"
	"engine/shield"
)

func setSessionCookie(w http.ResponseWriter, tok string, exp time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    tok,
		Path:     "/",
		Expires:  exp,
		HttpOnly: true,
		Secure:   true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (s *Server) issueSession(ctx context.Context, w http.ResponseWriter, r *http.Request, userID, orgID string) (string, *core.Session, error) {
	sid, err := crypto.NewID()
	if err != nil {
		return "", nil, err
	}
	raw, err := crypto.NewToken()
	if err != nil {
		return "", nil, err
	}
	exp := time.Now().UTC().Add(7 * 24 * time.Hour)
	sess := &core.Session{
		ID: sid, UserID: userID, OrgID: orgID, TokenHash: crypto.HashToken(raw),
		IP: clientIP(r), UserAgent: r.UserAgent(), ExpiresAt: exp.Format(time.RFC3339),
	}
	if err := s.d.DB.CreateSession(ctx, sess); err != nil {
		return "", nil, err
	}
	setSessionCookie(w, raw, exp)
	return raw, sess, nil
}

func (s *Server) authStatus(w http.ResponseWriter, r *http.Request) {
	cnt, err := s.d.DB.CountUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	mode := "hub"
	if s.d.Config != nil && s.d.Config.Mode != "" {
		mode = s.d.Config.Mode
	}
	writeJSON(w, http.StatusOK, map[string]any{"initialized": cnt > 0, "can_migrate": cnt == 0, "can_recover": cnt == 0, "mode": mode})
}

func (s *Server) authSetup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Email       string `json:"email"`
		Username    string `json:"username"`
		Name        string `json:"name"`
		Password    string `json:"password"`
		OrgName     string `json:"org_name"`
		OrgSlug     string `json:"org_slug"`
		ProjectName string `json:"project_name"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Email) == "" || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "email, name, username, password, org_name, and project_name are required")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	username := strings.ToLower(strings.TrimSpace(req.Username))
	if username == "" {
		username = core.SanitizeCodeBase(strings.SplitN(email, "@", 2)[0])
	}
	orgName := strings.TrimSpace(req.OrgName)
	if orgName == "" {
		orgName = req.Name + "'s Org"
	}
	orgSlug := core.SanitizeCodeBase(req.OrgSlug)
	if strings.TrimSpace(req.OrgSlug) == "" {
		orgSlug = core.SanitizeCodeBase(orgName)
	}
	projName := strings.TrimSpace(req.ProjectName)
	if projName == "" {
		projName = "default"
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	uid, _ := crypto.NewID()
	oid, _ := crypto.NewID()
	mid, _ := crypto.NewID()
	pid, _ := crypto.NewID()
	sid, _ := crypto.NewID()
	rawTok, _ := crypto.NewToken()
	now := core.NowUTC()
	exp := time.Now().UTC().Add(7 * 24 * time.Hour)
	netName := docker.ProjectNetwork(pid)

	// Atomic BEGIN IMMEDIATE guarantees owner + org + member + project + session are created together ONCE.
	conn, err := s.d.DB.SQL().Conn(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer conn.Close()
	if _, err := conn.ExecContext(r.Context(), `BEGIN IMMEDIATE;`); err != nil {
		writeErr(w, http.StatusConflict, "setup already in progress")
		return
	}
	committed := false
	defer func() {
		if !committed {
			_, _ = conn.ExecContext(context.Background(), `ROLLBACK;`)
		}
	}()
	var cnt int
	if err := conn.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM users`).Scan(&cnt); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if cnt > 0 {
		writeErr(w, http.StatusForbidden, "setup already completed; public signup is permanently disabled")
		return
	}
	if _, err := conn.ExecContext(r.Context(), `
		INSERT INTO users (id, email, username, name, password_hash, role, totp_enc, totp_enabled, totp_last_step, password_enabled, disabled, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, 'owner', '', 0, 0, 1, 0, ?, ?)`,
		uid, email, username, strings.TrimSpace(req.Name), hash, now, now,
	); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if _, err := conn.ExecContext(r.Context(), `
		INSERT INTO orgs (id, name, slug, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		oid, orgName, orgSlug, now, now,
	); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if _, err := conn.ExecContext(r.Context(), `
		INSERT INTO members (id, org_id, user_id, role, created_at, updated_at) VALUES (?, ?, ?, 'owner', ?, ?)`,
		mid, oid, uid, now, now,
	); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := conn.ExecContext(r.Context(), `
		INSERT INTO projects (id, org_id, name, network, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
		pid, oid, projName, netName, now, now,
	); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if _, err := conn.ExecContext(r.Context(), `
		INSERT INTO sessions (id, user_id, org_id, token_hash, ip, user_agent, expires_at, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		sid, uid, oid, crypto.HashToken(rawTok), clientIP(r), r.UserAgent(), exp.Format(time.RFC3339), now,
	); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := conn.ExecContext(r.Context(), `COMMIT;`); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	committed = true
	setSessionCookie(w, rawTok, exp)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user":    core.User{ID: uid, Email: email, Username: username, Name: strings.TrimSpace(req.Name), Role: "owner", CreatedAt: now, UpdatedAt: now},
		"org":     core.Org{ID: oid, Name: orgName, Slug: orgSlug, Role: "owner", CreatedAt: now, UpdatedAt: now},
		"project": core.Project{ID: pid, OrgID: oid, Name: projName, Network: netName, CreatedAt: now, UpdatedAt: now},
		"token":   rawTok,
	})
}

func (s *Server) authLogin(w http.ResponseWriter, r *http.Request) {
	if st, err := s.d.DB.GetSetting(r.Context(), "passwordless_only"); err == nil && strings.EqualFold(strings.TrimSpace(st.Value), "true") {
		writeErr(w, http.StatusForbidden, "password login is disabled on this instance")
		return
	}
	var req struct {
		Login        string `json:"login"`
		Email        string `json:"email"`
		Username     string `json:"username"`
		Password     string `json:"password"`
		TOTPCode     string `json:"totp_code"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	ident := strings.TrimSpace(req.Login)
	if ident == "" {
		ident = strings.TrimSpace(req.Email)
	}
	if ident == "" {
		ident = strings.TrimSpace(req.Username)
	}
	srcIP := clientIP(r)
	if s.guard != nil {
		if blocked, retry := s.guard.Check(shield.SurfacePassword, srcIP, ident); blocked {
			writeThrottled(w, retry)
			return
		}
	}
	u, err := s.d.DB.GetUserByLogin(r.Context(), ident)
	if err != nil || u.Disabled || !u.PasswordEnabled || !auth.VerifyPassword(req.Password, u.PasswordHash) {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfacePassword, srcIP, ident); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		} else if s.jail != nil {
			s.jail.RecordFailure(srcIP, "auth")
		}
		writeErr(w, http.StatusUnauthorized, "invalid credentials")
		return
	}
	if u.TOTPEnabled {
		secret, err := s.d.Cipher.Decrypt(u.TOTPEnc, crypto.AAD("users", "totp_enc", u.ID))
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "authentication error", err)
			return
		}
		if req.TOTPCode != "" {
			if s.guard != nil {
				if blocked, retry := s.guard.Check(shield.SurfaceTOTP, srcIP, u.Email); blocked {
					writeThrottled(w, retry)
					return
				}
			}
			step, ok := auth.VerifyTOTP(secret, req.TOTPCode, time.Now())
			if !ok {
				if s.guard != nil {
					if dec := s.guard.RecordFailure(shield.SurfaceTOTP, srcIP, u.Email); dec.Blocked {
						writeThrottled(w, dec.RetryAfterSec)
						return
					}
				}
				writeErr(w, http.StatusUnauthorized, "invalid totp code")
				return
			}
			advanced, err := s.d.DB.TryAdvanceTOTPStep(r.Context(), u.ID, step)
			if err != nil || !advanced {
				if s.guard != nil {
					if dec := s.guard.RecordFailure(shield.SurfaceTOTP, srcIP, u.Email); dec.Blocked {
						writeThrottled(w, dec.RetryAfterSec)
						return
					}
				}
				writeErr(w, http.StatusUnauthorized, "totp code already used")
				return
			}
		} else if req.RecoveryCode != "" {
			if s.guard != nil {
				if blocked, retry := s.guard.Check(shield.SurfaceRecovery, srcIP, u.Email); blocked {
					writeThrottled(w, retry)
					return
				}
			}
			ok, err := s.d.DB.ConsumeRecoveryCodeHash(r.Context(), u.ID, auth.HashRecoveryCode(req.RecoveryCode))
			if err != nil || !ok {
				if s.guard != nil {
					if dec := s.guard.RecordFailure(shield.SurfaceRecovery, srcIP, u.Email); dec.Blocked {
						writeThrottled(w, dec.RetryAfterSec)
						return
					}
				}
				writeErr(w, http.StatusUnauthorized, "invalid recovery code")
				return
			}
		} else {
			writeErr(w, http.StatusUnauthorized, "totp code required")
			return
		}
	}
	if s.guard != nil {
		s.guard.RecordSuccess(shield.SurfacePassword, srcIP, ident)
		s.guard.RecordSuccess(shield.SurfacePassword, srcIP, u.Email)
		if u.Username != "" {
			s.guard.RecordSuccess(shield.SurfacePassword, srcIP, u.Username)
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
	writeJSON(w, http.StatusOK, map[string]any{"user": u, "active_org_id": activeOrg, "token": tok})
}

func (s *Server) authLogout(w http.ResponseWriter, r *http.Request) {
	if p, ok := currentPrincipal(r.Context()); ok && p.sessionID != "" {
		_ = s.d.DB.DeleteSession(r.Context(), p.sessionID)
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookieName, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) authMe(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || p.userID == "" {
		writeJSON(w, http.StatusOK, map[string]any{"role": p.role, "key_id": p.keyID})
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) listSessions(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	list, err := s.d.DB.ListSessions(r.Context(), p.userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (s *Server) deleteSession(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	id := r.PathValue("id")
	list, err := s.d.DB.ListSessions(r.Context(), p.userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	owned := false
	for _, sess := range list {
		if sess.ID == id {
			owned = true
			break
		}
	}
	if !owned && roleRank(p.role) < roleRank("owner") {
		writeErr(w, http.StatusNotFound, "session not found")
		return
	}
	delResp(w, s.d.DB.DeleteSession(r.Context(), id))
}

func (s *Server) authChangePassword(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Current string `json:"current"`
		New     string `json:"new"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !auth.VerifyPassword(req.Current, u.PasswordHash) {
		writeErr(w, http.StatusUnauthorized, "invalid current password")
		return
	}
	h, err := auth.HashPassword(req.New)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u.PasswordHash = h
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = s.d.DB.DeleteUserSessionsExcept(r.Context(), u.ID, p.sessionID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Role string `json:"role"`
	}
	_ = readJSON(w, r, &req)
	p, _ := currentPrincipal(r.Context())
	tok, inv, err := auth.CreateInvite(r.Context(), s.d.DB, req.Role, p.userID, 24*time.Hour)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"token": tok, "invite": inv})
}

func (s *Server) registerWithInvite(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token    string `json:"token"`
		Email    string `json:"email"`
		Username string `json:"username"`
		Name     string `json:"name"`
		Password string `json:"password"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	email := strings.ToLower(strings.TrimSpace(req.Email))
	srcIP := clientIP(r)
	if s.guard != nil {
		if blocked, retry := s.guard.Check(shield.SurfaceInvite, srcIP, email); blocked {
			writeThrottled(w, retry)
			return
		}
	}
	// If an existing user matches by email, require either a verified non-empty password
	// OR an already-authenticated session belonging to that exact user BEFORE consuming the invite.
	if existing, err := s.d.DB.GetUserByEmail(r.Context(), email); err == nil && existing != nil {
		uid, _ := s.currentSessionID(r)
		authedSame := uid != "" && uid == existing.ID
		pwOK := req.Password != "" && auth.VerifyPassword(req.Password, existing.PasswordHash)
		if !authedSame && !pwOK {
			if s.guard != nil {
				if dec := s.guard.RecordFailure(shield.SurfaceInvite, srcIP, email); dec.Blocked {
					writeThrottled(w, dec.RetryAfterSec)
					return
				}
			}
			writeErr(w, http.StatusUnauthorized, "existing account requires verified password or active authenticated session")
			return
		}
		inv, err := auth.RedeemInvite(r.Context(), s.d.DB, req.Token, email)
		if err != nil {
			if s.guard != nil {
				if dec := s.guard.RecordFailure(shield.SurfaceInvite, srcIP, email); dec.Blocked {
					writeThrottled(w, dec.RetryAfterSec)
					return
				}
			}
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		if s.guard != nil {
			s.guard.RecordSuccess(shield.SurfaceInvite, srcIP, email)
		}
		if inv.OrgID != "" {
			mid, _ := crypto.NewID()
			_ = s.d.DB.CreateMember(r.Context(), &core.Member{ID: mid, OrgID: inv.OrgID, UserID: existing.ID, Role: inv.Role})
		}
		tok, _, err := s.issueSession(r.Context(), w, r, existing.ID, inv.OrgID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"user": existing, "org_id": inv.OrgID, "role": inv.Role, "token": tok, "existing_account": true})
		return
	}
	if email == "" || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "token, email, name, and password are required")
		return
	}
	h, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	inv, err := auth.RedeemInvite(r.Context(), s.d.DB, req.Token, email)
	if err != nil {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfaceInvite, srcIP, email); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusForbidden, err.Error())
		return
	}
	if s.guard != nil {
		s.guard.RecordSuccess(shield.SurfaceInvite, srcIP, email)
	}
	uid, _ := crypto.NewID()
	u := &core.User{ID: uid, Email: email, Username: req.Username, Name: req.Name, PasswordHash: h, Role: "member"}
	// Only platform-wide (unscoped) invites may grant platform admin role.
	if inv.OrgID == "" && inv.Role == "admin" {
		u.Role = "admin"
	}
	if err := s.d.DB.CreateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if inv.OrgID != "" {
		mid, _ := crypto.NewID()
		_ = s.d.DB.CreateMember(r.Context(), &core.Member{ID: mid, OrgID: inv.OrgID, UserID: u.ID, Role: inv.Role})
	}
	tok, _, err := s.issueSession(r.Context(), w, r, u.ID, inv.OrgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"user": u, "org_id": inv.OrgID, "role": inv.Role, "token": tok})
}

func (s *Server) totpSetup(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	// Require re-authentication before resetting an already-active 2FA secret.
	if u.TOTPEnabled {
		var req struct {
			Password string `json:"password"`
			Code     string `json:"code"`
		}
		_ = readJSON(w, r, &req)
		pwOK := req.Password != "" && auth.VerifyPassword(req.Password, u.PasswordHash)
		codeOK := false
		if req.Code != "" {
			if curSec, dErr := s.d.Cipher.Decrypt(u.TOTPEnc, crypto.AAD("users", "totp_enc", u.ID)); dErr == nil {
				if step, ok := auth.VerifyTOTP(curSec, req.Code, time.Now()); ok {
					if adv, _ := s.d.DB.TryAdvanceTOTPStep(r.Context(), u.ID, step); adv {
						codeOK = true
					}
				}
			}
		}
		if !pwOK && !codeOK {
			writeErr(w, http.StatusUnauthorized, "password or valid current totp code required to reset active 2FA")
			return
		}
	}
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to generate totp secret", err)
		return
	}
	enc, err := s.d.Cipher.Encrypt(secret, crypto.AAD("users", "totp_enc", u.ID))
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to encrypt totp secret", err)
		return
	}
	u.TOTPEnc = enc
	u.TOTPEnabled = false
	u.TOTPLastStep = 0
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save totp secret", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"secret": secret,
		"uri":    auth.ProvisionURI("lightr", u.Email, secret),
	})
}

func (s *Server) totpEnable(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct{ Code string `json:"code"` }
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	srcIP := clientIP(r)
	if s.guard != nil {
		if blocked, retry := s.guard.Check(shield.SurfaceTOTP, srcIP, u.Email); blocked {
			writeThrottled(w, retry)
			return
		}
	}
	secret, err := s.d.Cipher.Decrypt(u.TOTPEnc, crypto.AAD("users", "totp_enc", u.ID))
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "invalid totp code")
		return
	}
	step, ok := auth.VerifyTOTP(secret, req.Code, time.Now())
	if !ok {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfaceTOTP, srcIP, u.Email); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusUnauthorized, "invalid totp code")
		return
	}
	if s.guard != nil {
		s.guard.RecordSuccess(shield.SurfaceTOTP, srcIP, u.Email)
	}
	plain, hashes, err := auth.GenerateRecoveryCodes()
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to generate recovery codes", err)
		return
	}
	u.TOTPEnabled = true
	u.TOTPLastStep = step
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to enable totp", err)
		return
	}
	if err := s.d.DB.ReplaceRecoveryCodes(r.Context(), u.ID, hashes); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to store recovery codes", err)
		return
	}
	s.queueAlertEmails(r.Context(), p.orgID, email.EventAuthMFAChanged, "Two-factor authentication enabled", email.TemplateData{
		Title:       "Two-factor authentication enabled",
		Summary:     "TOTP two-factor authentication was enabled on your lightr account.",
		Details:     []email.DetailRow{{Label: "Account", Value: u.Email}, {Label: "Action", Value: "TOTP enabled"}},
		ActionLabel: "Review security",
		ActionURL:   s.uiOrigin(r.Context()),
	}, []string{u.Email})
	writeJSON(w, http.StatusOK, map[string]any{"enabled": true, "recovery_codes": plain})
}

func (s *Server) totpDisable(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Password     string `json:"password"`
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
	}
	srcIP := clientIP(r)
	if s.guard != nil {
		if blocked, retry := s.guard.Check(shield.SurfacePassword, srcIP, u.Email); blocked {
			writeThrottled(w, retry)
			return
		}
	}
	if err := readJSON(w, r, &req); err != nil || !auth.VerifyPassword(req.Password, u.PasswordHash) {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(shield.SurfacePassword, srcIP, u.Email); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusUnauthorized, "invalid password")
		return
	}
	secret, _ := s.d.Cipher.Decrypt(u.TOTPEnc, crypto.AAD("users", "totp_enc", u.ID))
	ok := false
	surf := shield.SurfaceTOTP
	if req.Code != "" {
		if step, valid := auth.VerifyTOTP(secret, req.Code, time.Now()); valid {
			if adv, _ := s.d.DB.TryAdvanceTOTPStep(r.Context(), u.ID, step); adv {
				ok = true
			}
		}
	}
	if !ok && req.RecoveryCode != "" {
		surf = shield.SurfaceRecovery
		ok, _ = s.d.DB.ConsumeRecoveryCodeHash(r.Context(), u.ID, auth.HashRecoveryCode(req.RecoveryCode))
	}
	if !ok {
		if s.guard != nil {
			if dec := s.guard.RecordFailure(surf, srcIP, u.Email); dec.Blocked {
				writeThrottled(w, dec.RetryAfterSec)
				return
			}
		}
		writeErr(w, http.StatusUnauthorized, "invalid totp or recovery code")
		return
	}
	if s.guard != nil {
		s.guard.RecordSuccess(surf, srcIP, u.Email)
	}
	u.TOTPEnc, u.TOTPEnabled, u.TOTPLastStep = "", false, 0
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to disable totp", err)
		return
	}
	s.queueAlertEmails(r.Context(), p.orgID, email.EventAuthMFAChanged, "Two-factor authentication disabled", email.TemplateData{
		Title:       "Two-factor authentication disabled",
		Summary:     "TOTP two-factor authentication was removed from your lightr account.",
		Details:     []email.DetailRow{{Label: "Account", Value: u.Email}, {Label: "Action", Value: "TOTP disabled"}},
		ActionLabel: "Review security",
		ActionURL:   s.uiOrigin(r.Context()),
	}, []string{u.Email})
	_ = s.d.DB.ReplaceRecoveryCodes(r.Context(), u.ID, nil)
	writeJSON(w, http.StatusOK, map[string]bool{"enabled": false})
}

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.DB.ListUsers(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": list})
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.d.DB.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Role     string `json:"role"`
		Disabled *bool  `json:"disabled"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Role != "" && req.Role != u.Role {
		switch req.Role {
		case "owner", "admin", "member":
		default:
			writeErr(w, http.StatusBadRequest, "role must be owner, admin, or member")
			return
		}
		if u.Role == "owner" && s.countOwners(r.Context()) <= 1 {
			writeErr(w, http.StatusConflict, "cannot demote the sole owner")
			return
		}
		u.Role = req.Role
	}
	if req.Disabled != nil {
		if *req.Disabled && u.Role == "owner" && s.countOwners(r.Context()) <= 1 {
			writeErr(w, http.StatusConflict, "cannot disable the sole owner")
			return
		}
		u.Disabled = *req.Disabled
	}
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	u, err := s.d.DB.GetUser(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if u.Role == "owner" && s.countOwners(r.Context()) <= 1 {
		writeErr(w, http.StatusConflict, "cannot delete the sole owner")
		return
	}
	delResp(w, s.d.DB.DeleteUser(r.Context(), u.ID))
}

func (s *Server) countOwners(ctx context.Context) int {
	list, err := s.d.DB.ListUsers(ctx)
	if err != nil {
		return 0
	}
	n := 0
	for _, u := range list {
		if u.Role == "owner" {
			n++
		}
	}
	return n
}
