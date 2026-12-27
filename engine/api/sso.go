package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"engine/auth"
	"engine/core"
	"engine/crypto"
)

type authProviderView struct {
	core.AuthProvider
	ClientSecret     string `json:"client_secret"`
	CallbackURL      string `json:"callback_url"`
	AuthorizedOrigin string `json:"authorized_origin"`
}

func toAuthProviderView(a core.AuthProvider, uiOrigin string) authProviderView {
	masked := ""
	if a.HasSecret {
		masked = "••••••••"
	}
	return authProviderView{
		AuthProvider:     a,
		ClientSecret:     masked,
		CallbackURL:      auth.CallbackURL(uiOrigin, a.Kind),
		AuthorizedOrigin: auth.AuthorizedOrigin(uiOrigin),
	}
}

func isValidAuthKind(kind string) bool {
	return kind == "google" || kind == "github" || kind == "oidc"
}

// authCapabilities exposes ONLY instance-level auth availability without leaking secrets,
// client IDs, or internal provider configuration.
func (s *Server) authCapabilities(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cnt, err := s.d.DB.CountUsers(ctx)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	mode := "hub"
	if s.d.Config != nil && s.d.Config.Mode != "" {
		mode = s.d.Config.Mode
	}
	pwAllowed := true
	if st, err := s.d.DB.GetSetting(ctx, "passwordless_only"); err == nil && strings.EqualFold(strings.TrimSpace(st.Value), "true") {
		pwAllowed = false
	}
	_, _, rpErr := auth.DeriveRP(s.uiOrigin(ctx))
	list, _ := s.d.DB.ListAuths(ctx)
	type pubProv struct {
		Key   string `json:"key"`
		Label string `json:"label"`
	}
	providers := make([]pubProv, 0, len(list))
	for _, a := range list {
		if a.Enabled && strings.TrimSpace(a.ClientID) != "" && a.HasSecret {
			providers = append(providers, pubProv{Key: a.Kind, Label: a.Name})
		}
	}
	resp := map[string]any{
		"initialized":    cnt > 0,
		"mode":           mode,
		"password_login": pwAllowed,
		"passkeys":       rpErr == nil,
		"providers":      providers,
	}
	if s.license != nil {
		resp["edition"], resp["features"] = s.license.Features(ctx)
	}
	writeJSON(w, http.StatusOK, resp)
}

// affectedPasswordlessUsers returns active passwordless users who would be left with zero
// active login methods if the given external provider were disabled or deleted.
func (s *Server) affectedPasswordlessUsers(ctx context.Context, kind string) []string {
	users, err := s.d.DB.ListUsers(ctx)
	if err != nil {
		return nil
	}
	enabled := map[string]bool{}
	if auths, err := s.d.DB.ListAuths(ctx); err == nil {
		for _, a := range auths {
			if a.Enabled && a.Kind != kind && strings.TrimSpace(a.ClientID) != "" && a.HasSecret {
				enabled[a.Kind] = true
			}
		}
	}
	var affected []string
	for _, u := range users {
		if u.Disabled || u.PasswordEnabled {
			continue
		}
		pks, _ := s.d.DB.ListPasskeys(ctx, u.ID)
		if len(pks) > 0 {
			continue
		}
		ids, _ := s.d.DB.ListIdentities(ctx, u.ID)
		hasTarget := false
		hasOtherEnabled := false
		for _, it := range ids {
			if it.Provider == kind {
				hasTarget = true
			} else if enabled[it.Provider] {
				hasOtherEnabled = true
			}
		}
		if hasTarget && !hasOtherEnabled {
			affected = append(affected, u.Email)
		}
	}
	return affected
}

func (s *Server) listAuthProviders(w http.ResponseWriter, r *http.Request) {
	list, err := s.d.DB.ListAuths(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	ui := s.uiOrigin(r.Context())
	out := make([]authProviderView, 0, len(list))
	for _, a := range list {
		out = append(out, toAuthProviderView(a, ui))
	}
	writeJSON(w, http.StatusOK, map[string]any{"providers": out})
}

func (s *Server) upsertAuthProvider(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	if !isValidAuthKind(kind) {
		writeErr(w, http.StatusBadRequest, "provider kind must be google, github, or oidc")
		return
	}
	var req struct {
		Name         string `json:"name"`
		IssuerURL    string `json:"issuer_url"`
		AuthURL      string `json:"auth_url"`
		TokenURL     string `json:"token_url"`
		UserinfoURL  string `json:"userinfo_url"`
		EmailsURL    string `json:"emails_url"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
		Enabled      *bool  `json:"enabled"`
		Force        bool   `json:"force"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	existing, existErr := s.d.DB.GetAuthByKind(r.Context(), kind)
	hasExisting := existErr == nil && existing != nil

	id, _ := crypto.NewID()
	if hasExisting {
		id = existing.ID
	}
	clientID := strings.TrimSpace(req.ClientID)
	if clientID == "" && hasExisting {
		clientID = existing.ClientID
	}
	if clientID == "" {
		writeErr(w, http.StatusBadRequest, "client_id is required")
		return
	}

	// Strict BYOK default: new providers stay disabled unless explicitly enabled.
	en := false
	if req.Enabled != nil {
		en = *req.Enabled
	} else if hasExisting {
		en = existing.Enabled
	}

	name := strings.TrimSpace(req.Name)
	if name == "" && hasExisting {
		name = existing.Name
	}
	if name == "" {
		name = strings.ToUpper(kind)
	}

	issuer := strings.TrimSpace(req.IssuerURL)
	authURL := strings.TrimSpace(req.AuthURL)
	tokenURL := strings.TrimSpace(req.TokenURL)
	userinfoURL := strings.TrimSpace(req.UserinfoURL)
	emailsURL := strings.TrimSpace(req.EmailsURL)
	if hasExisting && r.Method == http.MethodPatch {
		if issuer == "" {
			issuer = existing.IssuerURL
		}
		if authURL == "" {
			authURL = existing.AuthURL
		}
		if tokenURL == "" {
			tokenURL = existing.TokenURL
		}
		if userinfoURL == "" {
			userinfoURL = existing.UserinfoURL
		}
		if emailsURL == "" {
			emailsURL = existing.EmailsURL
		}
	}

	var secEnc string
	if req.ClientSecret != "" {
		var err error
		secEnc, err = s.d.Cipher.Encrypt(req.ClientSecret, crypto.AAD("auths", "client_secret_enc", id))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	hasSecret := secEnc != "" || (hasExisting && existing.HasSecret)

	var warning string
	if hasExisting && existing.Enabled && !en {
		if affected := s.affectedPasswordlessUsers(r.Context(), kind); len(affected) > 0 {
			if !req.Force {
				writeJSON(w, http.StatusConflict, map[string]any{
					"error":          "disabling this provider would leave passwordless users with zero active login methods",
					"affected_users": affected,
					"hint":           "pass force=true to override",
				})
				return
			}
			warning = fmt.Sprintf("override applied: %d passwordless user(s) left without external/passkey login", len(affected))
		}
	}

	a := &core.AuthProvider{
		ID: id, Kind: kind, Name: name, IssuerURL: issuer, AuthURL: authURL,
		TokenURL: tokenURL, UserinfoURL: userinfoURL, EmailsURL: emailsURL,
		ClientID: clientID, ClientSecretEnc: secEnc, Enabled: en, HasSecret: hasSecret,
	}
	ui := s.uiOrigin(r.Context())
	if en {
		if _, err := s.oauth.ValidateProvider(r.Context(), a, hasSecret, ui); err != nil {
			code := http.StatusBadRequest
			if errors.Is(err, crypto.ErrSSRFBlocked) {
				code = http.StatusBadRequest
			}
			writeErr(w, code, err.Error())
			return
		}
	}

	if err := s.d.DB.UpsertAuth(r.Context(), a); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	v := toAuthProviderView(*a, ui)
	resp := map[string]any{
		"provider":          v,
		"callback_url":      v.CallbackURL,
		"authorized_origin": v.AuthorizedOrigin,
	}
	if warning != "" {
		resp["warning"] = warning
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) testAuthProvider(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	if !isValidAuthKind(kind) {
		writeErr(w, http.StatusBadRequest, "provider kind must be google, github, or oidc")
		return
	}
	var req struct {
		IssuerURL    string `json:"issuer_url"`
		AuthURL      string `json:"auth_url"`
		TokenURL     string `json:"token_url"`
		UserinfoURL  string `json:"userinfo_url"`
		EmailsURL    string `json:"emails_url"`
		ClientID     string `json:"client_id"`
		ClientSecret string `json:"client_secret"`
	}
	_ = readJSON(w, r, &req)

	cand := &core.AuthProvider{Kind: kind}
	hasSecret := req.ClientSecret != ""
	if existing, err := s.d.DB.GetAuthByKind(r.Context(), kind); err == nil {
		*cand = *existing
		if existing.HasSecret {
			hasSecret = true
		}
	}
	if strings.TrimSpace(req.ClientID) != "" {
		cand.ClientID = strings.TrimSpace(req.ClientID)
	}
	if strings.TrimSpace(req.IssuerURL) != "" {
		cand.IssuerURL = strings.TrimSpace(req.IssuerURL)
	}
	if strings.TrimSpace(req.AuthURL) != "" {
		cand.AuthURL = strings.TrimSpace(req.AuthURL)
	}
	if strings.TrimSpace(req.TokenURL) != "" {
		cand.TokenURL = strings.TrimSpace(req.TokenURL)
	}
	if strings.TrimSpace(req.UserinfoURL) != "" {
		cand.UserinfoURL = strings.TrimSpace(req.UserinfoURL)
	}
	if strings.TrimSpace(req.EmailsURL) != "" {
		cand.EmailsURL = strings.TrimSpace(req.EmailsURL)
	}
	ui := s.uiOrigin(r.Context())
	disc, err := s.oauth.ValidateProvider(r.Context(), cand, hasSecret, ui)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	resp := map[string]any{
		"ok":                true,
		"kind":              kind,
		"callback_url":      auth.CallbackURL(ui, kind),
		"authorized_origin": auth.AuthorizedOrigin(ui),
	}
	if disc != nil {
		resp["discovery"] = disc
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) deleteAuthProvider(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	force := r.URL.Query().Get("force") == "true"
	existing, err := s.d.DB.GetAuthByKind(r.Context(), kind)
	if err != nil {
		delResp(w, err)
		return
	}
	if existing.Enabled {
		if affected := s.affectedPasswordlessUsers(r.Context(), kind); len(affected) > 0 && !force {
			writeJSON(w, http.StatusConflict, map[string]any{
				"error":          "deleting this provider would leave passwordless users with zero active login methods",
				"affected_users": affected,
				"hint":           "pass force=true to override",
			})
			return
		}
	}
	delResp(w, s.d.DB.DeleteAuthByKind(r.Context(), kind))
}

func (s *Server) listIdentities(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	list, err := s.d.DB.ListIdentities(r.Context(), p.userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"identities": list})
}

func (s *Server) deleteIdentity(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	it, err := s.d.DB.GetIdentity(r.Context(), r.PathValue("id"))
	if err != nil || it.UserID != p.userID {
		writeErr(w, http.StatusNotFound, "identity not found")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	// Anti-lockout guardrail: block unlinking the last remaining login method.
	if !u.PasswordEnabled && s.countAltMethods(r.Context(), u.ID) <= 1 {
		writeErr(w, http.StatusConflict, "cannot unlink last remaining login method")
		return
	}
	delResp(w, s.d.DB.DeleteIdentity(r.Context(), it.ID))
}

func (s *Server) oauthStart(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	ap, err := s.d.DB.GetAuthByKind(r.Context(), kind)
	if err != nil || !ap.Enabled || strings.TrimSpace(ap.ClientID) == "" || !ap.HasSecret {
		writeErr(w, http.StatusNotFound, "auth provider not configured or disabled")
		return
	}
	var req struct {
		InviteToken string `json:"invite_token"`
		LinkUserID  string `json:"link_user_id"`
	}
	_ = readJSON(w, r, &req)
	// Reject any attempt to supply a target user ID on the unauthenticated start endpoint.
	if strings.TrimSpace(req.LinkUserID) != "" {
		writeErr(w, http.StatusForbidden, "identity linking requires an authenticated session via /link")
		return
	}
	authURL, state, cbURL, err := s.oauth.Start(r.Context(), ap, s.uiOrigin(r.Context()), req.InviteToken, "", "")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"auth_url": authURL, "state": state, "callback_url": cbURL})
}

// oauthLinkStart initiates identity linking strictly for the authenticated session's own user ID.
func (s *Server) oauthLinkStart(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || p.userID == "" || p.sessionID == "" {
		writeErr(w, http.StatusForbidden, "authenticated user session required for identity linking")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	ap, err := s.d.DB.GetAuthByKind(r.Context(), kind)
	if err != nil || !ap.Enabled || strings.TrimSpace(ap.ClientID) == "" || !ap.HasSecret {
		writeErr(w, http.StatusNotFound, "auth provider not configured or disabled")
		return
	}
	authURL, state, cbURL, err := s.oauth.Start(r.Context(), ap, s.uiOrigin(r.Context()), "", p.userID, p.sessionID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"auth_url": authURL, "state": state, "callback_url": cbURL})
}

func (s *Server) currentSessionID(r *http.Request) (userID, sessionID string) {
	raw := s.extractAuthToken(r)
	if raw == "" {
		return "", ""
	}
	sess, err := s.d.DB.GetSessionByHash(r.Context(), crypto.HashToken(raw))
	if err != nil {
		return "", ""
	}
	exp, err := time.Parse(time.RFC3339, sess.ExpiresAt)
	if err != nil || !time.Now().UTC().Before(exp) {
		return "", ""
	}
	u, err := s.d.DB.GetUser(r.Context(), sess.UserID)
	if err != nil || u.Disabled {
		return "", ""
	}
	return u.ID, sess.ID
}

func (s *Server) oauthCallback(w http.ResponseWriter, r *http.Request) {
	kind := strings.ToLower(strings.TrimSpace(r.PathValue("kind")))
	var req struct {
		Code  string `json:"code"`
		State string `json:"state"`
	}
	if err := readJSON(w, r, &req); err != nil || req.Code == "" || req.State == "" {
		writeErr(w, http.StatusBadRequest, "code and state are required")
		return
	}
	st, ok := s.oauth.ConsumeState(req.State, kind)
	if !ok {
		writeErr(w, http.StatusUnauthorized, "invalid or expired oauth state")
		return
	}
	// If this state is an identity-link flow, require the exact same authenticated session.
	if st.LinkUserID != "" || st.LinkSessionID != "" {
		uid, sid := s.currentSessionID(r)
		if uid == "" || sid == "" ||
			subtle.ConstantTimeCompare([]byte(uid), []byte(st.LinkUserID)) != 1 ||
			subtle.ConstantTimeCompare([]byte(sid), []byte(st.LinkSessionID)) != 1 {
			writeErr(w, http.StatusForbidden, "identity linking callback must match the initiating authenticated session")
			return
		}
	}
	ap, err := s.d.DB.GetAuthByKind(r.Context(), kind)
	if err != nil || !ap.Enabled || strings.TrimSpace(ap.ClientID) == "" || !ap.HasSecret {
		writeErr(w, http.StatusNotFound, "auth provider unavailable")
		return
	}
	sec, err := s.d.Cipher.Decrypt(ap.ClientSecretEnc, crypto.AAD("auths", "client_secret_enc", ap.ID))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "decrypt provider secret failed")
		return
	}
	ext, err := s.oauth.Exchange(r.Context(), ap, sec, req.Code, st)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}

	// Explicit identity linking flow (session-verified above).
	if st.LinkUserID != "" {
		id, err := crypto.NewID()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to generate identity id")
			return
		}
		if err := s.d.DB.CreateIdentity(r.Context(), &core.Identity{
			ID: id, UserID: st.LinkUserID, Provider: kind, ProviderID: ap.ID, Subject: ext.Subject, Email: ext.Email,
		}); err != nil {
			writeErr(w, http.StatusConflict, "failed to link identity")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"linked": true, "provider": kind, "email": ext.Email})
		return
	}

	// 1. Existing linked identity.
	var u *core.User
	if ident, err := s.d.DB.GetIdentityBySubject(r.Context(), kind, ext.Subject); err == nil {
		u, err = s.d.DB.GetUser(r.Context(), ident.UserID)
		if err != nil || u.Disabled {
			writeErr(w, http.StatusUnauthorized, "user unavailable")
			return
		}
	} else if existing, err := s.d.DB.GetUserByEmail(r.Context(), ext.Email); err == nil && existing != nil && !existing.Disabled {
		// 2. Verified email match on existing active account.
		u = existing
		id, err := crypto.NewID()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "failed to generate identity id")
			return
		}
		if err := s.d.DB.CreateIdentity(r.Context(), &core.Identity{
			ID: id, UserID: u.ID, Provider: kind, ProviderID: ap.ID, Subject: ext.Subject, Email: ext.Email,
		}); err != nil {
			writeErr(w, http.StatusConflict, "failed to link identity")
			return
		}
	} else if st.InviteToken != "" {
		// 3. Valid single-use organization invite token (strictly bound to invite email if specified).
		inv, err := auth.RedeemInvite(r.Context(), s.d.DB, st.InviteToken, ext.Email)
		if err != nil {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		uid, _ := crypto.NewID()
		pwRand, _ := crypto.NewToken()
		pwHash, _ := auth.HashPassword(pwRand)
		name := ext.Name
		if name == "" {
			name = strings.SplitN(ext.Email, "@", 2)[0]
		}
		u = &core.User{ID: uid, Email: ext.Email, Name: name, PasswordHash: pwHash, Role: "member"}
		if err := s.d.DB.CreateUser(r.Context(), u); err != nil {
			writeErr(w, http.StatusConflict, err.Error())
			return
		}
		id, _ := crypto.NewID()
		if err := s.d.DB.CreateIdentity(r.Context(), &core.Identity{
			ID: id, UserID: u.ID, Provider: kind, ProviderID: ap.ID, Subject: ext.Subject, Email: ext.Email,
		}); err != nil {
			writeErr(w, http.StatusConflict, "failed to link identity")
			return
		}
		if inv.OrgID != "" {
			mid, _ := crypto.NewID()
			if err := s.d.DB.CreateMember(r.Context(), &core.Member{ID: mid, OrgID: inv.OrgID, UserID: u.ID, Role: inv.Role}); err != nil {
				writeErr(w, http.StatusInternalServerError, "failed to attach organization membership")
				return
			}
		}
	} else {
		// Locked-signup guardrail: NEVER auto-create accounts for unknown public users!
		writeErr(w, http.StatusForbidden, "public signup is disabled; account must exist or carry a valid invite token")
		return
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
