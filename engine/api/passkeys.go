package api

import (
	"net/http"
	"strings"

	"engine/auth"
	"engine/core"
	"engine/crypto"
	"engine/email"
)

func (s *Server) listPasskeys(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	list, err := s.d.DB.ListPasskeys(r.Context(), p.userID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": list})
}

func (s *Server) passkeyRegisterOptions(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	rpID, origin, err := auth.DeriveRP(s.uiOrigin(r.Context()))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ch, err := s.challenges.Issue(u.ID, "create")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"challenge": ch,
		"rp":        map[string]string{"id": rpID, "name": "lightr"},
		"origin":    origin,
		"user":      map[string]string{"id": u.ID, "name": u.Email, "displayName": u.Name},
	})
}

func (s *Server) passkeyRegisterVerify(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		Name           string `json:"name"`
		Challenge      string `json:"challenge"`
		CredentialID   string `json:"credential_id"`
		PublicKey      string `json:"public_key"` // base64url SPKI DER
		Alg            string `json:"alg"`
		ClientDataJSON string `json:"client_data_json"`
		AuthData       string `json:"auth_data"`
		Transports     string `json:"transports"`
	}
	if err := readJSON(w, r, &req); err != nil || req.CredentialID == "" || req.PublicKey == "" || req.Challenge == "" {
		writeErr(w, http.StatusBadRequest, "challenge, credential_id, and public_key are required")
		return
	}
	uid, ok := s.challenges.Consume(req.Challenge, "create")
	if !ok || uid != p.userID {
		writeErr(w, http.StatusUnauthorized, "invalid or expired challenge")
		return
	}
	cnt, alg, err := auth.VerifyPasskeyCreate(req.ClientDataJSON, req.AuthData, req.CredentialID, req.PublicKey, req.Challenge, s.uiOrigin(r.Context()))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = "Passkey"
	}
	id, _ := crypto.NewID()
	pk := &core.Passkey{
		ID: id, UserID: p.userID, Name: name, CredentialID: req.CredentialID,
		PublicKey: req.PublicKey, Alg: alg, SignCount: cnt, Transports: req.Transports,
	}
	if err := s.d.DB.CreatePasskey(r.Context(), pk); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if u, uErr := s.d.DB.GetUser(r.Context(), p.userID); uErr == nil && u != nil && u.Email != "" {
		s.queueAlertEmails(r.Context(), p.orgID, email.EventAuthMFAChanged, "Passkey added to your account", email.TemplateData{
			Title:       "Passkey registered",
			Summary:     "A new passkey was added to your lightr account.",
			Details:     []email.DetailRow{{Label: "Passkey", Value: name}, {Label: "Account", Value: u.Email}},
			ActionLabel: "Review security",
			ActionURL:   s.uiOrigin(r.Context()),
		}, []string{u.Email})
	}
	writeJSON(w, http.StatusCreated, pk)
}

func (s *Server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	pk, err := s.d.DB.GetPasskey(r.Context(), r.PathValue("id"))
	if err != nil || pk.UserID != p.userID {
		writeErr(w, http.StatusNotFound, "passkey not found")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	// Anti-lockout guardrail: block deleting the last remaining login method.
	if !u.PasswordEnabled && s.countAltMethods(r.Context(), u.ID) <= 1 {
		writeErr(w, http.StatusConflict, "cannot delete last remaining login method")
		return
	}
	dErr := s.d.DB.DeletePasskey(r.Context(), pk.ID)
	if dErr == nil && u.Email != "" {
		s.queueAlertEmails(r.Context(), p.orgID, email.EventAuthMFAChanged, "Passkey removed from your account", email.TemplateData{
			Title:       "Passkey removed",
			Summary:     "A passkey was removed from your lightr account.",
			Details:     []email.DetailRow{{Label: "Passkey", Value: pk.Name}, {Label: "Account", Value: u.Email}},
			ActionLabel: "Review security",
			ActionURL:   s.uiOrigin(r.Context()),
		}, []string{u.Email})
	}
	delResp(w, dErr)
}

func (s *Server) passkeyLoginOptions(w http.ResponseWriter, r *http.Request) {
	rpID, origin, err := auth.DeriveRP(s.uiOrigin(r.Context()))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ch, err := s.challenges.Issue("", "get")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"challenge": ch, "rpId": rpID, "origin": origin})
}

func (s *Server) passkeyLoginVerify(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Challenge      string `json:"challenge"`
		CredentialID   string `json:"credential_id"`
		ClientDataJSON string `json:"client_data_json"`
		AuthData       string `json:"auth_data"`
		Signature      string `json:"signature"`
	}
	if err := readJSON(w, r, &req); err != nil || req.CredentialID == "" || req.Challenge == "" {
		writeErr(w, http.StatusBadRequest, "challenge and credential_id are required")
		return
	}
	if _, ok := s.challenges.Consume(req.Challenge, "get"); !ok {
		writeErr(w, http.StatusUnauthorized, "invalid or expired challenge")
		return
	}
	pk, err := s.d.DB.GetPasskeyByCredID(r.Context(), req.CredentialID)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, "unknown passkey")
		return
	}
	newCount, err := auth.VerifyPasskeyAssertion(req.ClientDataJSON, req.AuthData, req.Signature, pk.PublicKey, req.Challenge, s.uiOrigin(r.Context()), pk.SignCount)
	if err != nil {
		writeErr(w, http.StatusUnauthorized, err.Error())
		return
	}
	if err := s.d.DB.TouchPasskey(r.Context(), pk.ID, newCount); err != nil {
		writeErr(w, http.StatusUnauthorized, auth.ErrSignCountReplay.Error())
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), pk.UserID)
	if err != nil || u.Disabled {
		writeErr(w, http.StatusUnauthorized, "user unavailable")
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
