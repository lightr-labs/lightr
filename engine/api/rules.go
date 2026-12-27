package api

import (
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
)

type ruleView struct {
	ID        string `json:"id"`
	DomainID  string `json:"domain_id,omitempty"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Config    string `json:"config"`
	Encrypted bool   `json:"encrypted"`
	Priority  int    `json:"priority"`
	Enabled   bool   `json:"enabled"`
}

func toRuleView(r core.Rule) ruleView {
	c := r.ConfigPlain
	if r.Encrypted {
		c = "••••••••"
	}
	return ruleView{ID: r.ID, DomainID: r.DomainID, Kind: r.Kind, Name: r.Name, Config: c, Encrypted: r.Encrypted, Priority: r.Priority, Enabled: r.Enabled}
}

func (s *Server) listRules(w http.ResponseWriter, r *http.Request) {
	domID := r.URL.Query().Get("domain_id")
	if domID != "" {
		if _, ok := s.requireDomainAccess(w, r, domID, "viewer"); !ok {
			return
		}
	} else {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "domain_id is required")
			return
		}
	}
	list, err := s.d.DB.ListRules(r.Context(), domID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]ruleView, 0, len(list))
	for _, it := range list {
		out = append(out, toRuleView(it))
	}
	pp := ParsePage(r, 50, map[string]bool{"priority": true, "name": true, "kind": true}, "priority")
	if pp.Query != "" {
		f := make([]ruleView, 0, len(out))
		for _, it := range out {
			if strings.Contains(strings.ToLower(it.Name), pp.Query) || strings.Contains(strings.ToLower(it.Kind), pp.Query) {
				f = append(f, it)
			}
		}
		out = f
	}
	sortSlice(out, pp.Order, func(a, b ruleView) bool {
		switch pp.Sort {
		case "name":
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		case "kind":
			return a.Kind < b.Kind
		default:
			return a.Priority < b.Priority
		}
	})
	win, meta := SlicePage(out, pp)
	writeJSON(w, http.StatusOK, map[string]any{"rules": win, "pagination": meta})
}

func (s *Server) createRule(w http.ResponseWriter, r *http.Request) {
	var req struct {
		DomainID  string `json:"domain_id"`
		Kind      string `json:"kind"`
		Name      string `json:"name"`
		Config    string `json:"config"`
		Encrypted *bool  `json:"encrypted"`
		Priority  int    `json:"priority"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := readJSON(w, r, &req); err != nil || req.Kind == "" || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "kind and name are required")
		return
	}
	if req.DomainID != "" {
		if _, ok := s.requireDomainAccess(w, r, req.DomainID, "admin"); !ok {
			return
		}
	} else if p, _ := currentPrincipal(r.Context()); !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "owner role required for global rule")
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
	rec := &core.Rule{ID: id, DomainID: req.DomainID, Kind: req.Kind, Name: strings.TrimSpace(req.Name), Encrypted: enc, Priority: req.Priority, Enabled: en}
	if enc {
		ct, err := s.d.Cipher.Encrypt(req.Config, crypto.AAD("rules", "config_enc", id))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		rec.ConfigEnc = ct
	} else {
		rec.ConfigPlain = req.Config
	}
	if err := s.d.DB.CreateRule(r.Context(), rec); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if rec.Kind == "htaccess" && rec.DomainID != "" && s.d.Files != nil {
		if dom, err := s.d.DB.GetDomain(r.Context(), rec.DomainID); err == nil {
			_ = s.d.Files.SyncHtaccess(dom.ServiceID, req.Config)
		}
	}
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	writeJSON(w, http.StatusCreated, toRuleView(*rec))
}

func (s *Server) updateRule(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.requireRuleAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		Name      string `json:"name"`
		Config    string `json:"config"`
		Encrypted *bool  `json:"encrypted"`
		Priority  int    `json:"priority"`
		Enabled   *bool  `json:"enabled"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != "" {
		rec.Name = req.Name
	}
	if req.Priority != 0 {
		rec.Priority = req.Priority
	}
	if req.Enabled != nil {
		rec.Enabled = *req.Enabled
	}
	if req.Encrypted != nil {
		rec.Encrypted = *req.Encrypted
	}
	if req.Config != "" {
		if rec.Encrypted {
			ct, err := s.d.Cipher.Encrypt(req.Config, crypto.AAD("rules", "config_enc", rec.ID))
			if err != nil {
				writeErr(w, http.StatusInternalServerError, err.Error())
				return
			}
			rec.ConfigEnc, rec.ConfigPlain = ct, ""
		} else {
			rec.ConfigPlain, rec.ConfigEnc = req.Config, ""
		}
	}
	if err := s.d.DB.UpdateRule(r.Context(), rec); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	writeJSON(w, http.StatusOK, toRuleView(*rec))
}

func (s *Server) revealRule(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.requireRuleAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var err error
	cfg := rec.ConfigPlain
	if rec.Encrypted && rec.ConfigEnc != "" {
		cfg, err = s.d.Cipher.Decrypt(rec.ConfigEnc, crypto.AAD("rules", "config_enc", rec.ID))
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "decrypt rule failed", err)
			return
		}
	}
	var orgID string
	if rec.DomainID != "" {
		if dom, err := s.d.DB.GetDomain(r.Context(), rec.DomainID); err == nil {
			if sv, err := s.d.DB.GetService(r.Context(), dom.ServiceID); err == nil {
				if pr, err := s.d.DB.GetProject(r.Context(), sv.ProjectID); err == nil {
					orgID = pr.OrgID
				}
			}
		}
	}
	s.writeRevealAudit(r.Context(), r, orgID, "rules", rec.ID)
	writeJSON(w, http.StatusOK, map[string]string{"id": rec.ID, "config": cfg})
}

func (s *Server) deleteRule(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.requireRuleAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	err := s.d.DB.DeleteRule(r.Context(), rec.ID)
	if err == nil && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	delResp(w, err)
}
