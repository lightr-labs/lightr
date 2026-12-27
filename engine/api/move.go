package api

import (
	"database/sql"
	"fmt"
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
)

type moveReport struct {
	DryRun          bool     `json:"dry_run"`
	Moved           bool     `json:"moved"`
	CrossOrg        bool     `json:"cross_org"`
	NameConflict    bool     `json:"name_conflict"`
	BrokenDeps      []string `json:"broken_deps,omitempty"`
	BrokenEnvRefs   []string `json:"broken_env_refs,omitempty"`
	ProviderLeaks   []string `json:"provider_leaks,omitempty"`
	InternalCode    string   `json:"internal_code,omitempty"`
	TargetProjectID string   `json:"target_project_id,omitempty"`
	TargetOrgID     string   `json:"target_org_id,omitempty"`
}

func (s *Server) moveService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, _ := currentPrincipal(r.Context())
	sv, err := s.d.DB.GetService(ctx, r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	srcProj, err := s.d.DB.GetProject(ctx, sv.ProjectID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		TargetProjectID string            `json:"target_project_id"`
		NewName         string            `json:"new_name"`
		DryRun          bool              `json:"dry_run"`
		RegenerateCode  bool              `json:"regenerate_code"`
		DetachProviders bool              `json:"detach_providers"`
		ProviderMap     map[string]string `json:"provider_map"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.TargetProjectID) == "" {
		writeErr(w, http.StatusBadRequest, "target_project_id is required")
		return
	}
	dstProj, err := s.d.DB.GetProject(ctx, req.TargetProjectID)
	if err != nil {
		delResp(w, err)
		return
	}
	// Dual-org authorization: require owner or admin in BOTH source AND destination orgs.
	if !s.hasOrgAccess(ctx, p, srcProj.OrgID, "admin") || !s.hasOrgAccess(ctx, p, dstProj.OrgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin or owner role required in both source and destination organizations")
		return
	}

	// Verify every remapped target provider belongs strictly to the destination organization.
	for _, dstProvID := range req.ProviderMap {
		if strings.TrimSpace(dstProvID) == "" {
			continue
		}
		prov, err := s.d.DB.GetProvider(ctx, dstProvID)
		if err != nil || prov.OrgID != dstProj.OrgID {
			writeErr(w, http.StatusForbidden, "remapped provider does not belong to destination organization")
			return
		}
	}

	targetName := sv.Name
	if strings.TrimSpace(req.NewName) != "" {
		targetName = strings.TrimSpace(req.NewName)
	}
	crossOrg := srcProj.OrgID != dstProj.OrgID
	rep := moveReport{
		DryRun:          req.DryRun,
		CrossOrg:        crossOrg,
		InternalCode:    sv.Code,
		TargetProjectID: dstProj.ID,
		TargetOrgID:     dstProj.OrgID,
	}

	// Check name collision in destination project.
	if siblings, err := s.d.DB.ListServices(ctx, dstProj.ID, ""); err == nil {
		for _, sib := range siblings {
			if sib.ID != sv.ID && strings.EqualFold(sib.Name, targetName) {
				rep.NameConflict = true
				break
			}
		}
	}

	for _, depID := range core.ServiceDeps(*sv) {
		rep.BrokenDeps = append(rep.BrokenDeps, depID)
	}

	envs, _ := s.d.DB.ListEnvs(ctx, sv.ID)
	for _, e := range envs {
		val := e.ValuePlain
		if e.Encrypted && e.ValueEnc != "" && s.d.Cipher != nil {
			if pt, err := s.d.Cipher.Decrypt(e.ValueEnc, crypto.AAD("envs", "value_enc", e.ID)); err == nil {
				val = pt
			}
		}
		if strings.Contains(val, "{{shared.") || strings.Contains(val, "{{service.") {
			rep.BrokenEnvRefs = append(rep.BrokenEnvRefs, e.Key)
		}
	}

	if crossOrg {
		checkProv := func(field, pid string) {
			if pid == "" {
				return
			}
			if mapped, ok := req.ProviderMap[pid]; ok && mapped != "" {
				return
			}
			rep.ProviderLeaks = append(rep.ProviderLeaks, field+":"+pid)
		}
		checkProv("provider_id", sv.ProviderID)
		checkProv("registry_id", sv.RegistryID)
		if scheds, err := s.d.DB.ListSchedules(ctx, sv.ID, ""); err == nil {
			for _, sc := range scheds {
				checkProv("schedule.provider_id", sc.ProviderID)
			}
		}
		if doms, err := s.d.DB.ListDomains(ctx, sv.ID); err == nil {
			for _, dm := range doms {
				checkProv("domain.dns_provider_id", dm.DNSProviderID)
			}
		}
	}

	if req.DryRun {
		writeJSON(w, http.StatusOK, rep)
		return
	}
	if rep.NameConflict {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "service name collision in target project", "report": rep})
		return
	}
	if crossOrg && len(rep.ProviderLeaks) > 0 && !req.DetachProviders {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "cross-org provider dependencies must be rebound or detached", "report": rep})
		return
	}

	newCode := sv.Code
	if req.RegenerateCode {
		if nc, err := s.d.DB.AllocateServiceCode(ctx, targetName); err == nil {
			newCode = nc
		}
	}
	newProv := sv.ProviderID
	newReg := sv.RegistryID
	if crossOrg {
		if m, ok := req.ProviderMap[newProv]; ok {
			newProv = m
		} else if newProv != "" {
			newProv = ""
		}
		if m, ok := req.ProviderMap[newReg]; ok {
			newReg = m
		} else if newReg != "" {
			newReg = ""
		}
	}

	if err := s.d.DB.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
			UPDATE services SET project_id = ?, name = ?, code = ?, provider_id = ?, registry_id = ?, updated_at = ?
			WHERE id = ?`,
			dstProj.ID, targetName, newCode, nullStr(newProv), nullStr(newReg), core.NowUTC(), sv.ID,
		); err != nil {
			return err
		}
		// Move child preview services alongside their parent so none remain orphaned in the old org/project.
		if _, err := conn.ExecContext(ctx, `UPDATE services SET project_id = ?, updated_at = ? WHERE parent_id = ?`,
			dstProj.ID, core.NowUTC(), sv.ID,
		); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `UPDATE envs SET project_id = ?, org_id = ? WHERE service_id = ? OR service_id IN (SELECT id FROM services WHERE parent_id = ?)`,
			dstProj.ID, nullStr(dstProj.OrgID), sv.ID, sv.ID,
		); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `DELETE FROM service_dependencies WHERE service_id = ?`, sv.ID); err != nil {
			return err
		}
		if crossOrg {
			// Apply explicit destination-org provider remaps, otherwise detach cleanly.
			sRows, err := conn.QueryContext(ctx, `SELECT id, provider_id FROM schedules WHERE service_id = ? AND provider_id IS NOT NULL`, sv.ID)
			if err != nil {
				return err
			}
			type pair struct{ id, pid string }
			var sp []pair
			for sRows.Next() {
				var it pair
				if sRows.Scan(&it.id, &it.pid) == nil {
					sp = append(sp, it)
				}
			}
			_ = sRows.Close()
			for _, it := range sp {
				mapped := req.ProviderMap[it.pid]
				if _, err := conn.ExecContext(ctx, `UPDATE schedules SET provider_id = ? WHERE id = ?`, nullStr(mapped), it.id); err != nil {
					return err
				}
			}

			dRows, err := conn.QueryContext(ctx, `SELECT id, dns_provider_id FROM domains WHERE service_id = ? AND dns_provider_id IS NOT NULL`, sv.ID)
			if err != nil {
				return err
			}
			var dp []pair
			for dRows.Next() {
				var it pair
				if dRows.Scan(&it.id, &it.pid) == nil {
					dp = append(dp, it)
				}
			}
			_ = dRows.Close()
			for _, it := range dp {
				mapped := req.ProviderMap[it.pid]
				if _, err := conn.ExecContext(ctx, `UPDATE domains SET dns_provider_id = ? WHERE id = ?`, nullStr(mapped), it.id); err != nil {
					return err
				}
			}
		}
		return nil
	}); err != nil {
		safeErr(w, http.StatusInternalServerError, "move service failed", err)
		return
	}

	// Zero-IP Docker bridge network rewiring: abort disconnecting old network if attaching new network fails!
	if s.d.Docker != nil && sv.ContainerID != "" && srcProj.Network != dstProj.Network {
		if err := s.d.Docker.ConnectWithAlias(ctx, dstProj.Network, sv.ContainerID, newCode); err == nil {
			if cip, _, bErr := s.d.Docker.BridgeIP(ctx, sv.ContainerID, dstProj.Network); bErr == nil && cip != "" {
				if updated, uErr := s.d.DB.GetService(ctx, sv.ID); uErr == nil {
					updated.ContainerIP = cip
					_ = s.d.DB.UpdateService(ctx, updated)
				}
			}
			if s.d.Caddy != nil {
				_ = s.d.Caddy.Sync(ctx)
			}
			_ = s.d.Docker.Disconnect(ctx, srcProj.Network, sv.ContainerID)
		}
	}

	for _, oid := range []string{srcProj.OrgID, dstProj.OrgID} {
		if oid == "" {
			continue
		}
		aid, _ := crypto.NewID()
		_ = s.d.DB.CreateAudit(ctx, &core.Audit{
			ID: aid, KeyID: p.keyID, UserID: p.userID, OrgID: oid,
			Method: "POST", Path: fmt.Sprintf("/v1/services/%s/move", sv.ID),
			Resource: "services", TargetID: sv.ID, Status: http.StatusOK, IP: clientIP(r),
		})
		if srcProj.OrgID == dstProj.OrgID {
			break
		}
	}

	rep.Moved = true
	rep.InternalCode = newCode
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) moveProject(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	p, _ := currentPrincipal(r.Context())
	proj, err := s.d.DB.GetProject(ctx, r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		TargetOrgID     string `json:"target_org_id"`
		DryRun          bool   `json:"dry_run"`
		DetachProviders bool   `json:"detach_providers"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.TargetOrgID) == "" {
		writeErr(w, http.StatusBadRequest, "target_org_id is required")
		return
	}
	if !s.hasOrgAccess(ctx, p, proj.OrgID, "admin") || !s.hasOrgAccess(ctx, p, req.TargetOrgID, "admin") {
		writeErr(w, http.StatusForbidden, "admin or owner role required in both source and destination organizations")
		return
	}
	if _, err := s.d.DB.GetOrg(ctx, req.TargetOrgID); err != nil {
		writeErr(w, http.StatusNotFound, "destination organization not found")
		return
	}
	if proj.OrgID == req.TargetOrgID {
		writeJSON(w, http.StatusOK, moveReport{Moved: true, CrossOrg: false, TargetOrgID: req.TargetOrgID})
		return
	}

	svcs, _ := s.d.DB.ListServices(ctx, proj.ID, "")
	var leaks []string
	for _, sv := range svcs {
		if sv.ProviderID != "" {
			leaks = append(leaks, sv.Name+":provider_id")
		}
		if sv.RegistryID != "" {
			leaks = append(leaks, sv.Name+":registry_id")
		}
		if scheds, err := s.d.DB.ListSchedules(ctx, sv.ID, ""); err == nil {
			for _, sc := range scheds {
				if sc.ProviderID != "" {
					leaks = append(leaks, sv.Name+":schedule.provider_id")
				}
			}
		}
		if doms, err := s.d.DB.ListDomains(ctx, sv.ID); err == nil {
			for _, dm := range doms {
				if dm.DNSProviderID != "" {
					leaks = append(leaks, sv.Name+":domain.dns_provider_id")
				}
			}
		}
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, moveReport{
			DryRun: true, CrossOrg: true, TargetOrgID: req.TargetOrgID, ProviderLeaks: leaks,
		})
		return
	}
	if len(leaks) > 0 && !req.DetachProviders {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "project has cross-org provider bindings; pass detach_providers=true", "provider_leaks": leaks})
		return
	}

	if err := s.d.DB.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `UPDATE projects SET org_id = ?, updated_at = ? WHERE id = ?`, req.TargetOrgID, core.NowUTC(), proj.ID); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `UPDATE envs SET org_id = ? WHERE project_id = ?`, req.TargetOrgID, proj.ID); err != nil {
			return err
		}
		if len(leaks) > 0 {
			if _, err := conn.ExecContext(ctx, `UPDATE services SET provider_id = NULL, registry_id = NULL WHERE project_id = ?`, proj.ID); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, `UPDATE schedules SET provider_id = NULL WHERE service_id IN (SELECT id FROM services WHERE project_id = ?)`, proj.ID); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, `UPDATE domains SET dns_provider_id = NULL WHERE service_id IN (SELECT id FROM services WHERE project_id = ?)`, proj.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		safeErr(w, http.StatusInternalServerError, "move project failed", err)
		return
	}

	for _, oid := range []string{proj.OrgID, req.TargetOrgID} {
		if oid == "" {
			continue
		}
		aid, _ := crypto.NewID()
		_ = s.d.DB.CreateAudit(ctx, &core.Audit{
			ID: aid, KeyID: p.keyID, UserID: p.userID, OrgID: oid,
			Method: "POST", Path: fmt.Sprintf("/v1/projects/%s/move", proj.ID),
			Resource: "projects", TargetID: proj.ID, Status: http.StatusOK, IP: clientIP(r),
		})
	}
	writeJSON(w, http.StatusOK, moveReport{Moved: true, CrossOrg: true, TargetOrgID: req.TargetOrgID, ProviderLeaks: leaks})
}
