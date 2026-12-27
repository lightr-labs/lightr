package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"engine/auth"
	"engine/core"
	"engine/crypto"
	"engine/email"
)

var (
	errLastOwner = errors.New("cannot remove or demote the last remaining owner")
	errNotMember = errors.New("not a member of organization")
)

// hasOrgAccess checks whether principal p holds at least minRole inside orgID.
// Root bootstrap API keys (no user_id, no org_id, scope=owner/admin) bypass org restriction.
// Org-scoped API keys are strictly bound to their single org_id.
// User sessions verify live membership rows in SQLite so removal/downgrade takes effect immediately.
// effectiveOrgRoleRank returns the principal's effective role rank in orgID,
// applying API key scope as a hard ceiling so a lower-scoped key can never
// inherit a higher live membership role.
func (s *Server) effectiveOrgRoleRank(ctx context.Context, p principal, orgID string) int {
	if orgID == "" {
		if p.keyID != "" && p.orgID == "" && p.userID == "" {
			return roleRank(p.role)
		}
		return 0
	}
	// Strictly enforce org-scoped API keys BEFORE checking user memberships.
	if p.keyID != "" && p.orgID != "" {
		if p.orgID != orgID {
			return 0
		}
		r := roleRank(p.role)
		if p.userID != "" {
			if m, err := s.d.DB.GetMember(ctx, orgID, p.userID); err == nil {
				if mr := roleRank(m.Role); mr < r {
					r = mr
				}
			} else {
				return 0
			}
		}
		return r
	}
	if p.keyID != "" && p.userID == "" {
		if p.orgID == "" && roleRank(p.role) >= roleRank("owner") {
			return roleRank(p.role)
		}
		return 0
	}
	if p.userID == "" {
		return 0
	}
	m, err := s.d.DB.GetMember(ctx, orgID, p.userID)
	if err != nil {
		return 0
	}
	r := roleRank(m.Role)
	// Hard ceiling: if authenticated via a user-bound API key, never exceed key scope.
	if p.keyID != "" {
		if kr := roleRank(p.role); kr < r {
			r = kr
		}
	}
	return r
}

func (s *Server) hasOrgAccess(ctx context.Context, p principal, orgID, minRole string) bool {
	return s.effectiveOrgRoleRank(ctx, p, orgID) >= roleRank(minRole)
}

func (s *Server) isPlatformOwner(p principal) bool {
	if p.keyID != "" && p.orgID != "" {
		return false
	}
	return roleRank(p.role) >= roleRank("owner")
}

func (s *Server) requireProjectAccess(w http.ResponseWriter, r *http.Request, projectID, minRole string) (*core.Project, bool) {
	p, _ := currentPrincipal(r.Context())
	proj, err := s.d.DB.GetProject(r.Context(), projectID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if proj.OrgID == "" {
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for unscoped project")
			return nil, false
		}
		return proj, true
	}
	if !s.hasOrgAccess(r.Context(), p, proj.OrgID, minRole) {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return nil, false
	}
	return proj, true
}

func (s *Server) requireServiceAccess(w http.ResponseWriter, r *http.Request, serviceID, minRole string) (*core.Service, bool) {
	sv, err := s.d.DB.GetService(r.Context(), serviceID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if _, ok := s.requireProjectAccess(w, r, sv.ProjectID, minRole); !ok {
		return nil, false
	}
	return sv, true
}

func (s *Server) requireDomainAccess(w http.ResponseWriter, r *http.Request, domainID, minRole string) (*core.Domain, bool) {
	dom, err := s.d.DB.GetDomain(r.Context(), domainID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if _, ok := s.requireServiceAccess(w, r, dom.ServiceID, minRole); !ok {
		return nil, false
	}
	return dom, true
}

func (s *Server) requireRuleAccess(w http.ResponseWriter, r *http.Request, ruleID, minRole string) (*core.Rule, bool) {
	rec, err := s.d.DB.GetRule(r.Context(), ruleID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if rec.DomainID == "" {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for global rule")
			return nil, false
		}
		return rec, true
	}
	if _, ok := s.requireDomainAccess(w, r, rec.DomainID, minRole); !ok {
		return nil, false
	}
	return rec, true
}

func (s *Server) requireMountAccess(w http.ResponseWriter, r *http.Request, mountID, minRole string) (*core.Mount, bool) {
	m, err := s.d.DB.GetMount(r.Context(), mountID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if _, ok := s.requireServiceAccess(w, r, m.ServiceID, minRole); !ok {
		return nil, false
	}
	return m, true
}

func (s *Server) requireProviderAccess(w http.ResponseWriter, r *http.Request, providerID, minRole string) (*core.Provider, bool) {
	p, _ := currentPrincipal(r.Context())
	prov, err := s.d.DB.GetProvider(r.Context(), providerID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if prov.OrgID == "" {
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for unscoped provider")
			return nil, false
		}
		return prov, true
	}
	if !s.hasOrgAccess(r.Context(), p, prov.OrgID, minRole) {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return nil, false
	}
	return prov, true
}

func (s *Server) requireScheduleAccess(w http.ResponseWriter, r *http.Request, scheduleID, minRole string) (*core.Schedule, bool) {
	sc, err := s.d.DB.GetSchedule(r.Context(), scheduleID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if sc.ServiceID == "" {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for global schedule")
			return nil, false
		}
		return sc, true
	}
	if _, ok := s.requireServiceAccess(w, r, sc.ServiceID, minRole); !ok {
		return nil, false
	}
	return sc, true
}

func (s *Server) requireJobAccess(w http.ResponseWriter, r *http.Request, jobID, minRole string) (*core.Job, bool) {
	j, err := s.d.DB.GetJob(r.Context(), jobID)
	if err != nil {
		delResp(w, err)
		return nil, false
	}
	if j.ServiceID == "" {
		p, _ := currentPrincipal(r.Context())
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for global job")
			return nil, false
		}
		return j, true
	}
	if _, ok := s.requireServiceAccess(w, r, j.ServiceID, minRole); !ok {
		return nil, false
	}
	return j, true
}

func (s *Server) listOrgs(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if p.userID != "" {
		orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"orgs": orgs})
		return
	}
	if p.orgID != "" {
		o, err := s.d.DB.GetOrg(r.Context(), p.orgID)
		if err != nil {
			delResp(w, err)
			return
		}
		o.Role = p.role
		writeJSON(w, http.StatusOK, map[string]any{"orgs": []core.Org{*o}})
		return
	}
	orgs, err := s.d.DB.ListOrgs(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"orgs": orgs})
}

func (s *Server) createOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		Name string `json:"name"`
		Slug string `json:"slug"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" {
		writeErr(w, http.StatusBadRequest, "name is required")
		return
	}
	id, _ := crypto.NewID()
	o := &core.Org{ID: id, Name: strings.TrimSpace(req.Name), Slug: req.Slug}
	if err := s.d.DB.CreateOrg(r.Context(), o); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if p.userID != "" {
		mid, _ := crypto.NewID()
		_ = s.d.DB.CreateMember(r.Context(), &core.Member{ID: mid, OrgID: o.ID, UserID: p.userID, Role: "owner"})
		o.Role = "owner"
	}
	writeJSON(w, http.StatusCreated, o)
}

func (s *Server) getOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	id := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, id, "viewer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	o, err := s.d.DB.GetOrg(r.Context(), id)
	if err != nil {
		delResp(w, err)
		return
	}
	if p.userID != "" {
		if m, err := s.d.DB.GetMember(r.Context(), id, p.userID); err == nil {
			o.Role = m.Role
		}
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) updateOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	id := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, id, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required in organization")
		return
	}
	o, err := s.d.DB.GetOrg(r.Context(), id)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Name    string  `json:"name"`
		Slug    string  `json:"slug"`
		LogoURL *string `json:"logo_url"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		o.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.Slug) != "" {
		o.Slug = strings.TrimSpace(req.Slug)
	}
	if req.LogoURL != nil {
		cleaned, err := validateMediaURL(*req.LogoURL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if cleaned == "" {
			s.deleteMediaFiles("orgs", o.ID)
		}
		o.LogoURL = cleaned
	}
	if err := s.d.DB.UpdateOrg(r.Context(), o); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) deleteOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	id := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, id, "owner") {
		writeErr(w, http.StatusForbidden, "owner role required in organization")
		return
	}
	cnt, _ := s.d.DB.CountOrgServices(r.Context(), id)
	if cnt > 0 && r.URL.Query().Get("force") != "true" {
		writeErr(w, http.StatusConflict, "cannot delete organization with active services (pass force=true to empty)")
		return
	}
	delResp(w, s.d.DB.DeleteOrg(r.Context(), id))
}

func (s *Server) switchOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	if p.sessionID == "" {
		writeErr(w, http.StatusBadRequest, "active session required to switch organization")
		return
	}
	var req struct {
		OrgID string `json:"org_id"`
	}
	if err := readJSON(w, r, &req); err != nil || req.OrgID == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return
	}
	m, err := s.d.DB.GetMember(r.Context(), req.OrgID, p.userID)
	if err != nil {
		writeErr(w, http.StatusForbidden, "not a member of organization")
		return
	}
	if err := s.d.DB.UpdateSessionOrg(r.Context(), p.sessionID, req.OrgID); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	o, _ := s.d.DB.GetOrg(r.Context(), req.OrgID)
	writeJSON(w, http.StatusOK, map[string]any{"org": o, "role": m.Role})
}

func (s *Server) transferOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, orgID, "owner") {
		writeErr(w, http.StatusForbidden, "owner role required")
		return
	}
	var req struct {
		UserID string `json:"user_id"`
	}
	if err := readJSON(w, r, &req); err != nil || req.UserID == "" {
		writeErr(w, http.StatusBadRequest, "user_id is required")
		return
	}
	if _, err := s.d.DB.GetMember(r.Context(), orgID, req.UserID); err != nil {
		writeErr(w, http.StatusNotFound, "target user is not a member of this organization")
		return
	}
	_ = s.d.DB.UpdateMemberRole(r.Context(), orgID, req.UserID, "owner")
	if p.userID != "" && p.userID != req.UserID {
		_ = s.d.DB.UpdateMemberRole(r.Context(), orgID, p.userID, "admin")
	}
	writeJSON(w, http.StatusOK, map[string]bool{"transferred": true})
}

func (s *Server) listOrgAudits(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	list, err := s.d.DB.ListAudits(r.Context(), core.AuditFilter{
		OrgID: orgID, Method: r.URL.Query().Get("method"), Resource: r.URL.Query().Get("resource"), Limit: limit,
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audits": list})
}

func (s *Server) listMembers(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	list, err := s.d.DB.ListMembers(r.Context(), orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": list})
}

func (s *Server) updateMemberRole(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID, uid := r.PathValue("id"), r.PathValue("uid")
	if !s.hasOrgAccess(r.Context(), p, orgID, "owner") {
		writeErr(w, http.StatusForbidden, "owner role required")
		return
	}
	var req struct{ Role string `json:"role"` }
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	switch req.Role {
	case "owner", "admin", "developer", "viewer":
	default:
		writeErr(w, http.StatusBadRequest, "role must be owner, admin, developer, or viewer")
		return
	}
	txErr := s.d.DB.WithImmediateTx(r.Context(), func(conn *sql.Conn) error {
		var curRole string
		if err := conn.QueryRowContext(r.Context(), `SELECT role FROM members WHERE org_id=? AND user_id=?`, orgID, uid).Scan(&curRole); err != nil {
			return err
		}
		if curRole == "owner" && req.Role != "owner" {
			var cnt int
			if err := conn.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM members WHERE org_id=? AND role='owner'`, orgID).Scan(&cnt); err != nil {
				return err
			}
			if cnt <= 1 {
				return errLastOwner
			}
		}
		_, err := conn.ExecContext(r.Context(), `UPDATE members SET role=?, updated_at=? WHERE org_id=? AND user_id=?`, req.Role, core.NowUTC(), orgID, uid)
		return err
	})
	if errors.Is(txErr, errLastOwner) {
		writeErr(w, http.StatusConflict, "cannot demote the last remaining owner")
		return
	}
	if errors.Is(txErr, sql.ErrNoRows) {
		delResp(w, core.ErrNotFound)
		return
	}
	if txErr != nil {
		writeErr(w, http.StatusInternalServerError, txErr.Error())
		return
	}
	if u, uErr := s.d.DB.GetUser(r.Context(), uid); uErr == nil && u != nil && u.Email != "" {
		orgName := orgID
		if org, oErr := s.d.DB.GetOrg(r.Context(), orgID); oErr == nil && org != nil {
			orgName = org.Name
		}
		s.queueAlertEmails(r.Context(), orgID, email.EventTeamRoleUpdated, "Your role changed in "+orgName, email.TemplateData{
			OrgName: orgName,
			Title:   "Organization role updated",
			Summary: "Your membership role in " + orgName + " has been updated.",
			Details: []email.DetailRow{
				{Label: "Organization", Value: orgName},
				{Label: "New role", Value: req.Role},
			},
			ActionLabel: "Open workspace",
			ActionURL:   s.uiOrigin(r.Context()),
		}, []string{u.Email})
	}
	writeJSON(w, http.StatusOK, map[string]any{"org_id": orgID, "user_id": uid, "role": req.Role})
}

func (s *Server) removeMember(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID, uid := r.PathValue("id"), r.PathValue("uid")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	callerIsOwner := s.hasOrgAccess(r.Context(), p, orgID, "owner")
	txErr := s.d.DB.WithImmediateTx(r.Context(), func(conn *sql.Conn) error {
		var curRole string
		if err := conn.QueryRowContext(r.Context(), `SELECT role FROM members WHERE org_id=? AND user_id=?`, orgID, uid).Scan(&curRole); err != nil {
			return err
		}
		if curRole == "owner" {
			if !callerIsOwner {
				return errors.New("owner_required")
			}
			var cnt int
			if err := conn.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM members WHERE org_id=? AND role='owner'`, orgID).Scan(&cnt); err != nil {
				return err
			}
			if cnt <= 1 {
				return errLastOwner
			}
		}
		_, err := conn.ExecContext(r.Context(), `DELETE FROM members WHERE org_id=? AND user_id=?`, orgID, uid)
		return err
	})
	if txErr != nil && txErr.Error() == "owner_required" {
		writeErr(w, http.StatusForbidden, "owner role required to remove an owner")
		return
	}
	if errors.Is(txErr, errLastOwner) {
		writeErr(w, http.StatusConflict, "cannot remove the last remaining owner")
		return
	}
	if errors.Is(txErr, sql.ErrNoRows) {
		delResp(w, core.ErrNotFound)
		return
	}
	if txErr == nil {
		if u, uErr := s.d.DB.GetUser(r.Context(), uid); uErr == nil && u != nil && u.Email != "" {
			orgName := orgID
			if org, oErr := s.d.DB.GetOrg(r.Context(), orgID); oErr == nil && org != nil {
				orgName = org.Name
			}
			s.queueAlertEmails(r.Context(), orgID, email.EventTeamRemoved, "Removed from "+orgName, email.TemplateData{
				OrgName: orgName,
				Title:   "Membership removed",
				Summary: "Your access to " + orgName + " on lightr has been removed.",
				Details: []email.DetailRow{{Label: "Organization", Value: orgName}},
			}, []string{u.Email})
		}
	}
	delResp(w, txErr)
}

func (s *Server) leaveOrg(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	txErr := s.d.DB.WithImmediateTx(r.Context(), func(conn *sql.Conn) error {
		var curRole string
		if err := conn.QueryRowContext(r.Context(), `SELECT role FROM members WHERE org_id=? AND user_id=?`, orgID, p.userID).Scan(&curRole); err != nil {
			return err
		}
		if curRole == "owner" {
			var cnt int
			if err := conn.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM members WHERE org_id=? AND role='owner'`, orgID).Scan(&cnt); err != nil {
				return err
			}
			if cnt <= 1 {
				return errLastOwner
			}
		}
		_, err := conn.ExecContext(r.Context(), `DELETE FROM members WHERE org_id=? AND user_id=?`, orgID, p.userID)
		return err
	})
	if errors.Is(txErr, errLastOwner) {
		writeErr(w, http.StatusConflict, "last remaining owner cannot leave organization")
		return
	}
	if errors.Is(txErr, sql.ErrNoRows) {
		delResp(w, core.ErrNotFound)
		return
	}
	delResp(w, txErr)
}

func (s *Server) listOrgInvites(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	list, err := auth.ListOrgInvites(r.Context(), s.d.DB, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": list})
}

func (s *Server) createOrgInvite(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := r.PathValue("id")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	var req struct {
		Email string `json:"email"`
		Role  string `json:"role"`
	}
	_ = readJSON(w, r, &req)
	callerRank := s.effectiveOrgRoleRank(r.Context(), p, orgID)
	if roleRank(req.Role) > callerRank {
		writeErr(w, http.StatusForbidden, "cannot invite with role exceeding caller role")
		return
	}
	tok, inv, err := auth.CreateOrgInvite(r.Context(), s.d.DB, orgID, req.Email, req.Role, p.userID, 24*time.Hour)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	inviterName := "An administrator"
	if p.userID != "" {
		if inviter, uErr := s.d.DB.GetUser(r.Context(), p.userID); uErr == nil && inviter != nil {
			if inviter.Name != "" {
				inviterName = inviter.Name
			} else if inviter.Email != "" {
				inviterName = inviter.Email
			}
		}
	}
	inviteURL := s.orgInviteURL(r.Context(), tok, inv.Email)
	emailStatus, emailErr, emailLogID := s.sendOrgInviteEmail(r.Context(), orgID, inv.Email, inv.Role, inviterName, tok, inv.ExpiresAt)
	writeJSON(w, http.StatusCreated, map[string]any{
		"token":        tok,
		"invite":       inv,
		"invite_url":   inviteURL,
		"email_status": emailStatus,
		"email_error":  emailErr,
		"email_log_id": emailLogID,
	})
}

func (s *Server) resendOrgInvite(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID, hash := r.PathValue("id"), r.PathValue("hash")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	list, err := auth.ListOrgInvites(r.Context(), s.d.DB, orgID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	var target *auth.Invite
	for i := range list {
		if list[i].Hash == hash {
			target = &list[i]
			break
		}
	}
	if target == nil {
		writeErr(w, http.StatusNotFound, "invite not found")
		return
	}
	if strings.TrimSpace(target.Email) == "" {
		writeErr(w, http.StatusBadRequest, "invite has no recipient email")
		return
	}
	tok, inv, err := auth.CreateOrgInvite(r.Context(), s.d.DB, orgID, target.Email, target.Role, p.userID, 24*time.Hour)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = auth.RevokeOrgInvite(r.Context(), s.d.DB, orgID, hash)
	inviterName := "An administrator"
	if p.userID != "" {
		if inviter, uErr := s.d.DB.GetUser(r.Context(), p.userID); uErr == nil && inviter != nil {
			if inviter.Name != "" {
				inviterName = inviter.Name
			} else if inviter.Email != "" {
				inviterName = inviter.Email
			}
		}
	}
	inviteURL := s.orgInviteURL(r.Context(), tok, inv.Email)
	emailStatus, emailErr, emailLogID := s.sendOrgInviteEmail(r.Context(), orgID, inv.Email, inv.Role, inviterName, tok, inv.ExpiresAt)
	writeJSON(w, http.StatusOK, map[string]any{
		"token":        tok,
		"invite":       inv,
		"invite_url":   inviteURL,
		"email_status": emailStatus,
		"email_error":  emailErr,
		"email_log_id": emailLogID,
	})
}

func (s *Server) revokeOrgInvite(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID, hash := r.PathValue("id"), r.PathValue("hash")
	if !s.hasOrgAccess(r.Context(), p, orgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	delResp(w, auth.RevokeOrgInvite(r.Context(), s.d.DB, orgID, hash))
}
