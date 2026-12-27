package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"engine/blueprint"
	"engine/caddy"
	"engine/core"
	"engine/crypto"
	"engine/docker"
)

func (s *Server) blueprintOptions(ctx context.Context, name, customDomain string) blueprint.Options {
	dom := strings.ToLower(strings.TrimSpace(customDomain))
	if dom == "" {
		dom = s.makeMagicDomain(ctx, name)
	}
	email := ""
	if s.d.Config != nil {
		email = s.d.Config.ACMEEmail
	}
	return blueprint.Options{Domain: dom, Email: email}
}

func (s *Server) previewBlueprint(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if roleRank(p.role) < roleRank("developer") {
		writeErr(w, http.StatusForbidden, "developer or higher role required")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body failed")
		return
	}
	bp, err := blueprint.Parse(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	plan, err := blueprint.Resolve(bp, s.blueprintOptions(r.Context(), bp.Name, r.URL.Query().Get("domain")))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) deployBlueprint(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if orgID == "" {
		orgID = p.orgID
	}
	if orgID == "" {
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "org_id is required")
			return
		}
	} else if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required in organization")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		writeErr(w, http.StatusBadRequest, "read body failed")
		return
	}
	bp, err := blueprint.Parse(body)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ctx := r.Context()
	plan, err := blueprint.Resolve(bp, s.blueprintOptions(ctx, bp.Name, r.URL.Query().Get("domain")))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Find or create project strictly within the caller's authorized org.
	var proj *core.Project
	if projs, err := s.d.DB.ListOrgProjects(ctx, orgID); err == nil {
		for i := range projs {
			if strings.EqualFold(projs[i].Name, plan.Project) {
				proj = &projs[i]
				break
			}
		}
	}
	if proj == nil {
		pid, _ := crypto.NewID()
		proj = &core.Project{ID: pid, OrgID: orgID, Name: plan.Project, Network: docker.ProjectNetwork(pid)}
		if err := s.d.DB.CreateProject(ctx, proj); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}

	// Create compose service.
	sid, _ := crypto.NewID()
	specBytes, _ := json.Marshal(core.ComposeSpec{SourceType: "inline", ComposeYAML: plan.ComposeYAML})
	sv := &core.Service{
		ID: sid, ProjectID: proj.ID, Kind: "compose", Engine: "compose",
		Name: caddy.Slugify(plan.Name), Environment: plan.Environment, SpecJSON: string(specBytes), State: "stopped",
	}
	if err := s.d.DB.CreateService(ctx, sv); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	for _, e := range plan.Envs {
		_, _ = s.upsertOneEnv(ctx, proj.ID, sv.ID, sv.Environment, e.Key, e.Value, e.Encrypted, e.BuildArg)
	}
	for _, ds := range plan.Domains {
		did, _ := crypto.NewID()
		https := true
		if ds.HTTPS != nil {
			https = *ds.HTTPS
		}
		_ = s.d.DB.CreateDomain(ctx, &core.Domain{ID: did, ServiceID: sv.ID, Hostname: ds.Hostname, Port: ds.Port, HTTPS: https})
	}
	if s.d.Caddy != nil && len(plan.Domains) > 0 {
		_ = s.d.Caddy.Sync(ctx)
	}
	j, _ := s.launchDeploy(ctx, sv, "", false)
	writeJSON(w, http.StatusAccepted, map[string]any{"project": proj, "service": sv, "plan": plan, "job": j})
}
