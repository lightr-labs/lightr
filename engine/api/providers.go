package api

import (
	"crypto/subtle"
	"encoding/json"
	"net/http"
	"strings"

	"engine/backup"
	"engine/core"
	"engine/crypto"
	"engine/git"
	"engine/notify"
)

type providerView struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Driver     string `json:"driver"`
	Name       string `json:"name"`
	Config     string `json:"config"`
	Encrypted  bool   `json:"encrypted"`
	EventsJSON string `json:"events_json"`
	Enabled    bool   `json:"enabled"`
}

func toProviderView(p core.Provider) providerView {
	c := p.ConfigPlain
	if p.Encrypted {
		c = "••••••••"
	}
	return providerView{ID: p.ID, Kind: p.Kind, Driver: p.Driver, Name: p.Name, Config: c, Encrypted: p.Encrypted, EventsJSON: p.EventsJSON, Enabled: p.Enabled}
}

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	pr, _ := currentPrincipal(r.Context())
	orgID := r.URL.Query().Get("org_id")
	if pr.orgID != "" && orgID == "" {
		orgID = pr.orgID
	}
	if orgID == "" {
		if !s.isPlatformOwner(pr) {
			writeErr(w, http.StatusForbidden, "org_id is required")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), pr, orgID, "viewer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	list, err := s.d.DB.ListOrgProviders(r.Context(), orgID, r.URL.Query().Get("kind"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]providerView, 0, len(list))
	for _, it := range list {
		out = append(out, toProviderView(it))
	}
	pp := ParsePage(r, 50, map[string]bool{"name": true, "kind": true, "driver": true}, "name")
	if pp.Query != "" {
		f := make([]providerView, 0, len(out))
		for _, it := range out {
			if strings.Contains(strings.ToLower(it.Name), pp.Query) || strings.Contains(strings.ToLower(it.Driver), pp.Query) {
				f = append(f, it)
			}
		}
		out = f
	}
	sortSlice(out, pp.Order, func(a, b providerView) bool {
		switch pp.Sort {
		case "kind":
			return a.Kind < b.Kind
		case "driver":
			return a.Driver < b.Driver
		default:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	})
	win, meta := SlicePage(out, pp)
	writeJSON(w, http.StatusOK, map[string]any{"providers": win, "pagination": meta})
}

func (s *Server) getProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, toProviderView(*p))
}

func (s *Server) updateProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		Name      string `json:"name"`
		Config    string `json:"config"`
		Encrypted *bool  `json:"encrypted"`
		Events    string `json:"events_json"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		p.Name = strings.TrimSpace(req.Name)
	}
	if req.Events != "" {
		p.EventsJSON = req.Events
	}
	if req.Enabled != nil {
		p.Enabled = *req.Enabled
	}
	if req.Encrypted != nil {
		p.Encrypted = *req.Encrypted
	}
	if req.Config != "" {
		if p.Encrypted {
			ct, err := s.d.Cipher.Encrypt(req.Config, crypto.AAD("providers", "config_enc", p.ID))
			if err != nil {
				safeErr(w, http.StatusInternalServerError, "encrypt provider failed", err)
				return
			}
			p.ConfigEnc, p.ConfigPlain = ct, ""
		} else {
			p.ConfigPlain, p.ConfigEnc = req.Config, ""
		}
	}
	if err := s.d.DB.UpdateProvider(r.Context(), p); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toProviderView(*p))
}

func (s *Server) createProvider(w http.ResponseWriter, r *http.Request) {
	pr, _ := currentPrincipal(r.Context())
	var req struct {
		OrgID     string `json:"org_id"`
		Kind      string `json:"kind"`
		Driver    string `json:"driver"`
		Name      string `json:"name"`
		Config    string `json:"config"`
		Encrypted *bool  `json:"encrypted"`
		Events    string `json:"events_json"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := readJSON(w, r, &req); err != nil || req.Kind == "" || req.Driver == "" || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "kind, driver, and name are required")
		return
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		orgID = pr.orgID
	}
	if orgID == "" {
		if !s.isPlatformOwner(pr) {
			writeErr(w, http.StatusForbidden, "org_id is required")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), pr, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required in organization")
		return
	}
	id, _ := crypto.NewID()
	enc := true
	if req.Encrypted != nil {
		enc = *req.Encrypted
	}
	en := true
	if req.Enabled != nil {
		en = *req.Enabled
	}
	cfgStr := req.Config
	var sshPub string
	if req.Kind == "git" && req.Driver == "ssh" {
		pub, priv, err := git.GenerateSSHKey()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		sshPub = pub
		var gc git.ProviderConfig
		_ = json.Unmarshal([]byte(cfgStr), &gc)
		gc.SSHPublicKey, gc.SSHPrivateKey = pub, priv
		b, _ := json.Marshal(gc)
		cfgStr = string(b)
	}
	p := &core.Provider{ID: id, OrgID: orgID, Kind: req.Kind, Driver: req.Driver, Name: strings.TrimSpace(req.Name), Encrypted: enc, EventsJSON: req.Events, Enabled: en}
	if enc {
		ct, err := s.d.Cipher.Encrypt(cfgStr, crypto.AAD("providers", "config_enc", id))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		p.ConfigEnc = ct
	} else {
		p.ConfigPlain = cfgStr
	}
	if err := s.d.DB.CreateProvider(r.Context(), p); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"provider": toProviderView(*p), "ssh_public_key": sshPub})
}

func (s *Server) revealProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var err error
	raw := p.ConfigPlain
	if p.Encrypted && p.ConfigEnc != "" {
		raw, err = s.d.Cipher.Decrypt(p.ConfigEnc, crypto.AAD("providers", "config_enc", p.ID))
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "decrypt provider failed", err)
			return
		}
	}
	s.writeRevealAudit(r.Context(), r, p.OrgID, "providers", p.ID)
	writeJSON(w, http.StatusOK, map[string]string{"id": p.ID, "config": raw})
}

func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	delResp(w, s.d.DB.DeleteProvider(r.Context(), p.ID))
}

func (s *Server) testProvider(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var err error
	switch p.Kind {
	case "storage":
		err = backup.TestStorage(r.Context(), s.d.DB, s.d.Cipher, p.ID)
	case "notify":
		err = s.d.Notify.Send(r.Context(), *p, notify.Event{Type: notify.SystemBoot, Title: "lightr test", Message: "test notification", TS: core.NowUTC()})
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) providerRepos(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	repos, err := git.ListRepos(r.Context(), s.d.DB, s.d.Cipher, p.ID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	q := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("q")))
	if q != "" {
		filtered := make([]git.Repo, 0, len(repos))
		for _, repo := range repos {
			if strings.Contains(strings.ToLower(repo.FullName), q) {
				filtered = append(filtered, repo)
			}
		}
		repos = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"repos": repos})
}

func (s *Server) providerBranches(w http.ResponseWriter, r *http.Request) {
	p, ok := s.requireProviderAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	br, err := git.ListBranches(r.Context(), s.d.DB, s.d.Cipher, p.ID, r.URL.Query().Get("repo"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"branches": br})
}

func (s *Server) githubManifest(w http.ResponseWriter, r *http.Request) {
	pr, _ := currentPrincipal(r.Context())
	var req struct {
		Name  string `json:"name"`
		Org   string `json:"org"`
		OrgID string `json:"org_id"`
	}
	_ = readJSON(w, r, &req)
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		orgID = pr.orgID
	}
	if orgID == "" {
		if !s.isPlatformOwner(pr) {
			writeErr(w, http.StatusForbidden, "org_id is required")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), pr, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required in organization")
		return
	}
	id, m, err := git.BuildManifest(r.Context(), s.d.DB, s.d.Cipher, s.d.Config.Hostname, req.Name, req.Org)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if orgID != "" {
		_, _ = s.d.DB.SQL().ExecContext(r.Context(), `UPDATE providers SET org_id = ? WHERE id = ?`, orgID, id)
	}
	stTok, err := crypto.NewToken()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if _, err := s.d.DB.SetSetting(r.Context(), "gh_manifest_state:"+id, crypto.HashToken(stTok)); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"provider_id": id, "state": stTok, "manifest": m})
}

func (s *Server) githubCallback(w http.ResponseWriter, r *http.Request) {
	pid := strings.TrimSpace(r.URL.Query().Get("provider_id"))
	state := strings.TrimSpace(r.URL.Query().Get("state"))
	if pid == "" || state == "" {
		writeErr(w, http.StatusForbidden, "missing provider_id or state")
		return
	}
	stKey := "gh_manifest_state:" + pid
	st, err := s.d.DB.GetSetting(r.Context(), stKey)
	if err != nil {
		writeErr(w, http.StatusForbidden, "invalid or expired manifest state")
		return
	}
	gotHash := crypto.HashToken(state)
	if len(st.Value) != len(gotHash) || subtle.ConstantTimeCompare([]byte(st.Value), []byte(gotHash)) != 1 {
		writeErr(w, http.StatusForbidden, "invalid manifest state")
		return
	}
	if err := s.d.DB.DeleteSetting(r.Context(), stKey); err != nil {
		writeErr(w, http.StatusForbidden, "manifest state already used")
		return
	}
	p, err := git.CompleteCallback(r.Context(), s.d.DB, s.d.Cipher, pid, r.URL.Query().Get("code"))
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, toProviderView(*p))
}
