package api

import (
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

func (s *Server) listProjects(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.URL.Query().Get("org_id")
	if p.orgID != "" && orgID == "" {
		orgID = p.orgID
	}
	if orgID != "" && !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	list, err := s.d.DB.ListOrgProjects(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if orgID == "" && p.userID != "" {
		allowed := map[string]bool{}
		if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil {
			for _, o := range orgs {
				allowed[o.ID] = true
			}
		}
		filtered := make([]core.Project, 0, len(list))
		for _, pr := range list {
			if pr.OrgID == "" || allowed[pr.OrgID] {
				filtered = append(filtered, pr)
			}
		}
		list = filtered
	}
	pp := ParsePage(r, 50, map[string]bool{"name": true, "created_at": true, "updated_at": true}, "name")
	if pp.Query != "" {
		f := make([]core.Project, 0, len(list))
		for _, pr := range list {
			if strings.Contains(strings.ToLower(pr.Name), pp.Query) {
				f = append(f, pr)
			}
		}
		list = f
	}
	sortSlice(list, pp.Order, func(a, b core.Project) bool {
		switch pp.Sort {
		case "created_at":
			return a.CreatedAt < b.CreatedAt
		case "updated_at":
			return a.UpdatedAt < b.UpdatedAt
		default:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	})
	win, meta := SlicePage(list, pp)
	writeJSON(w, http.StatusOK, map[string]any{"projects": win, "pagination": meta})
}

func (s *Server) getProject(w http.ResponseWriter, r *http.Request) {
	proj, ok := s.requireProjectAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

func (s *Server) updateProject(w http.ResponseWriter, r *http.Request) {
	proj, ok := s.requireProjectAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		Name string `json:"name"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	proj.Name = strings.TrimSpace(req.Name)
	if err := s.d.DB.UpdateProject(r.Context(), proj); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusConflict, "project name already exists")
			return
		}
		safeErr(w, http.StatusInternalServerError, "failed to update project", err)
		return
	}
	writeJSON(w, http.StatusOK, proj)
}

func (s *Server) createProject(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		OrgID   string `json:"org_id"`
		Name    string `json:"name"`
		Network string `json:"network"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	orgID := strings.TrimSpace(req.OrgID)
	if orgID == "" {
		orgID = p.orgID
	}
	if orgID == "" {
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "org_id is required")
			return
		}
	} else {
		if _, err := s.d.DB.GetOrg(r.Context(), orgID); err != nil {
			writeErr(w, http.StatusBadRequest, "valid org_id is required")
			return
		}
		if !s.hasOrgAccess(r.Context(), p, orgID, "developer") {
			writeErr(w, http.StatusForbidden, "developer or higher role required in organization")
			return
		}
	}
	id, _ := crypto.NewID()
	netName := strings.TrimSpace(req.Network)
	if netName == "" {
		netName = docker.ProjectNetwork(id)
	}
	proj := &core.Project{ID: id, OrgID: orgID, Name: strings.TrimSpace(req.Name), Network: netName}
	if err := s.d.DB.CreateProject(r.Context(), proj); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			writeErr(w, http.StatusConflict, "project name or network already exists")
			return
		}
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, proj)
}

func (s *Server) deleteProject(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	proj, ok := s.requireProjectAccess(w, r, id, "admin")
	if !ok {
		return
	}
	if cnt, _ := s.d.DB.CountProjectServices(r.Context(), id); cnt > 0 && r.URL.Query().Get("force") != "true" {
		writeErr(w, http.StatusConflict, "cannot delete project with attached services")
		return
	}
	// Clean up Docker containers belonging to this project before cascading in SQLite.
	if s.d.Docker != nil {
		if svcs, err := s.d.DB.ListServices(r.Context(), id, ""); err == nil {
			for _, sv := range svcs {
				if sv.ContainerID != "" {
					_ = s.d.Docker.Remove(r.Context(), sv.ContainerID)
				}
			}
		}
		_ = s.d.Docker.RemoveNetwork(r.Context(), proj.Network)
	}
	err := s.d.DB.DeleteProject(r.Context(), id)
	if err == nil && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	delResp(w, err)
}
