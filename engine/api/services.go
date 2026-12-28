package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"engine/backup"
	"engine/build"
	"engine/caddy"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/git"
	"engine/jobs"
	"engine/notify"
)

func (s *Server) listServices(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	orgID := strings.TrimSpace(r.URL.Query().Get("org_id"))
	if orgID != "" {
		if !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	} else if p.orgID != "" {
		orgID = p.orgID
	}
	list, err := s.d.DB.ListServices(r.Context(), orgID, r.URL.Query().Get("kind"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Filter cross-org services out when caller is user-scoped without explicit org_id.
	if orgID == "" && p.userID != "" {
		allowed := map[string]bool{}
		if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil {
			for _, o := range orgs {
				allowed[o.ID] = true
			}
		}
		out := make([]core.Service, 0, len(list))
		for _, sv := range list {
			if sv.OrgID == "" || allowed[sv.OrgID] {
				out = append(out, sv)
			}
		}
		list = out
	}
	pp := ParsePage(r, 50, map[string]bool{"name": true, "kind": true, "state": true, "created_at": true, "updated_at": true}, "name")
	if pp.Query != "" || pp.Status != "" {
		filtered := make([]core.Service, 0, len(list))
		for _, sv := range list {
			if pp.Query != "" && !strings.Contains(strings.ToLower(sv.Name), pp.Query) && !strings.Contains(strings.ToLower(sv.Code), pp.Query) {
				continue
			}
			if pp.Status != "" && strings.ToLower(sv.State) != pp.Status {
				continue
			}
			filtered = append(filtered, sv)
		}
		list = filtered
	}
	sortSlice(list, pp.Order, func(a, b core.Service) bool {
		switch pp.Sort {
		case "kind":
			return a.Kind < b.Kind
		case "state":
			return a.State < b.State
		case "created_at":
			return a.CreatedAt < b.CreatedAt
		case "updated_at":
			return a.UpdatedAt < b.UpdatedAt
		default:
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
	})
	win, meta := SlicePage(list, pp)
	dtos := make([]ServiceDTO, 0, len(win))
	for _, sv := range win {
		dtos = append(dtos, s.enrichServiceDTO(sv))
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": dtos, "pagination": meta})
}

func (s *Server) enrichServiceDTO(sv core.Service) ServiceDTO {
	dto := toServiceDTO(sv)
	if s.d.Queue != nil {
		if jid, pos := s.d.Queue.PendingForService(sv.ID); pos > 0 {
			dto.QueuedJobID = jid
			dto.QueuePosition = pos
		}
	}
	return dto
}

func (s *Server) serviceRedactor(ctx context.Context, serviceID string) *crypto.Redactor {
	red := crypto.NewRedactor()
	if s.d.DB == nil || s.d.Cipher == nil || serviceID == "" {
		return red
	}
	if envs, err := s.d.DB.ListEnvs(ctx, serviceID); err == nil {
		for _, e := range envs {
			if val, dErr := s.decryptEnv(e); dErr == nil && val != "" {
				red.Add(val)
			}
		}
	}
	if sv, err := s.d.DB.GetService(ctx, serviceID); err == nil && sv.Kind == "database" {
		var dsp core.DBSpec
		if json.Unmarshal([]byte(sv.SpecJSON), &dsp) == nil {
			pw := dsp.PasswordPlain
			if dsp.Encrypted && dsp.PasswordEnc != "" {
				pw, _ = s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", sv.ID))
			}
			if pw != "" {
				red.Add(pw)
			}
		}
	}
	return red
}

func (s *Server) updateService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	var req struct {
		Name          string   `json:"name"`
		Environment   string   `json:"environment"`
		Engine        string   `json:"engine"`
		Port          *int     `json:"port"`
		AutoPort      *bool    `json:"auto_port"`
		Image         string   `json:"image"`
		RestartPolicy *string  `json:"restart_policy"`
		MemoryMB      *int     `json:"memory_mb"`
		CPULimit      *float64 `json:"cpu_limit"`
		PIDsLimit     *int     `json:"pids_limit"`
		DBVersion     *string  `json:"db_version"`
		SpecJSON      string   `json:"spec_json"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if strings.TrimSpace(req.Name) != "" {
		sv.Name = strings.TrimSpace(req.Name)
	}
	if strings.TrimSpace(req.Environment) != "" {
		sv.Environment = strings.TrimSpace(req.Environment)
	}
	if strings.TrimSpace(req.Engine) != "" {
		sv.Engine = strings.TrimSpace(req.Engine)
	}
	if req.Port != nil && *req.Port >= 0 && *req.Port <= 65535 {
		sv.Port = *req.Port
	}
	if req.AutoPort != nil {
		sv.AutoPort = *req.AutoPort
	}
	if req.Image != "" {
		sv.Image = strings.TrimSpace(req.Image)
	}
	if req.SpecJSON != "" {
		sv.SpecJSON = req.SpecJSON
	}
	if req.RestartPolicy != nil || req.MemoryMB != nil || req.CPULimit != nil || req.PIDsLimit != nil || req.DBVersion != nil {
		switch sv.Kind {
		case "app":
			var sp core.AppSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
			if req.RestartPolicy != nil {
				switch strings.TrimSpace(*req.RestartPolicy) {
				case "unless-stopped", "always", "on-failure", "no":
					sp.RestartPolicy = strings.TrimSpace(*req.RestartPolicy)
				default:
					writeErr(w, http.StatusBadRequest, "restart_policy must be unless-stopped, always, on-failure, or no")
					return
				}
			}
			if req.MemoryMB != nil && *req.MemoryMB >= 0 {
				sp.MemoryMB = *req.MemoryMB
			}
			if req.CPULimit != nil && *req.CPULimit >= 0 {
				sp.CPULimit = *req.CPULimit
			}
			if req.PIDsLimit != nil && *req.PIDsLimit >= 0 {
				sp.PIDsLimit = *req.PIDsLimit
			}
			if b, err := json.Marshal(sp); err == nil {
				sv.SpecJSON = string(b)
			}
		case "database":
			var dsp core.DBSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
			if req.MemoryMB != nil && *req.MemoryMB >= 0 {
				dsp.MemoryMB = *req.MemoryMB
			}
			if req.CPULimit != nil && *req.CPULimit >= 0 {
				dsp.CPULimit = *req.CPULimit
			}
			if req.DBVersion != nil {
				ver, err := docker.ValidateDBVersion(sv.Engine, *req.DBVersion)
				if err != nil {
					writeErr(w, http.StatusBadRequest, err.Error())
					return
				}
				dsp.Version = ver
				dsp.VolumePath = docker.DBVolumePath(sv.Engine, ver)
				if def, ok := docker.LookupDB(sv.Engine); ok {
					sv.Image = def.Image + ":" + ver
				}
			}
			if b, err := json.Marshal(dsp); err == nil {
				sv.SpecJSON = string(b)
			}
		}
	}
	if err := s.d.DB.UpdateService(r.Context(), sv); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if orgID := s.orgIDForService(r.Context(), sv.ID); orgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{OrgID: orgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: "service updated: " + sv.Name})
	}
	writeJSON(w, http.StatusOK, toServiceDTO(*sv))
}

func (s *Server) makeMagicDomain(ctx context.Context, name string) (string, bool) {
	if st, err := s.d.DB.GetSetting(ctx, "magic_base_domain"); err == nil && strings.TrimSpace(st.Value) != "" {
		return caddy.MagicDomain(name, strings.TrimSpace(st.Value), ""), false
	}
	if st, err := s.d.DB.GetSetting(ctx, "preview_wildcard_domain"); err == nil && strings.TrimSpace(st.Value) != "" {
		return caddy.MagicDomain(name, strings.TrimSpace(st.Value), ""), true
	}
	return "", false
}

func (s *Server) ensureAutoPreviewDomain(ctx context.Context, sv *core.Service) (*core.Domain, error) {
	dom, created, err := caddy.EnsurePreviewDomain(ctx, s.d.DB, sv)
	if err != nil || dom == nil {
		return dom, err
	}
	if created && s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(ctx)
	}
	return dom, nil
}

func (s *Server) attachMagicDomain(ctx context.Context, sv *core.Service) (*core.Domain, error) {
	base, verified, _ := s.previewConfig(ctx)
	cleanBase := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(strings.TrimSpace(base)), "*."), ".")
	if cleanBase == "" {
		return nil, errors.New("no wildcard preview domain configured; configure one under Domains -> Preview")
	}
	dnsStatus := "pending"
	if verified {
		dnsStatus = "verified"
	}
	var lastErr error
	for range 3 {
		host, err := caddy.GenerateRandomPrefixPreviewHost(sv.Name, cleanBase)
		if err != nil {
			return nil, err
		}
		did, _ := crypto.NewID()
		dom := &core.Domain{
			ID:        did,
			ServiceID: sv.ID,
			Hostname:  host,
			Kind:      "preview",
			Port:      sv.Port,
			HTTPS:     true,
			DNSStatus: dnsStatus,
		}
		if err := s.d.DB.CreateDomain(ctx, dom); err != nil {
			lastErr = err
			continue
		}
		if s.d.Caddy != nil {
			_ = s.d.Caddy.Sync(ctx)
		}
		return dom, nil
	}
	return nil, lastErr
}

func (s *Server) assignMagicDomain(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	dom, err := s.attachMagicDomain(r.Context(), sv)
	if err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, dom)
}

func (s *Server) createService(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		core.Service
		SpecJSON    string `json:"spec_json"`
		MagicDomain bool   `json:"magic_domain"`
		AutoDeploy  *bool  `json:"auto_deploy"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	sv := req.Service
	if req.SpecJSON != "" {
		sv.SpecJSON = req.SpecJSON
	}
	sv.OrgID = strings.TrimSpace(sv.OrgID)
	if sv.OrgID == "" {
		sv.OrgID = p.orgID
	}
	if sv.OrgID == "" && p.userID != "" {
		if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil && len(orgs) > 0 {
			sv.OrgID = orgs[0].ID
		}
	}
	if sv.OrgID == "" {
		if orgs, err := s.d.DB.ListOrgs(r.Context()); err == nil && len(orgs) > 0 {
			sv.OrgID = orgs[0].ID
		}
	}
	if sv.OrgID == "" {
		writeErr(w, http.StatusBadRequest, "org_id is required")
		return
	}
	if !s.hasOrgAccess(r.Context(), p, sv.OrgID, "developer") {
		writeErr(w, http.StatusForbidden, "access denied for organization")
		return
	}
	if sv.ProviderID != "" {
		prov, ok := s.requireProviderAccess(w, r, sv.ProviderID, "viewer")
		if !ok {
			return
		}
		if sv.OrgID != "" && prov.OrgID != "" && prov.OrgID != sv.OrgID {
			writeErr(w, http.StatusForbidden, "provider belongs to a different organization")
			return
		}
	}
	if sv.RegistryID != "" {
		reg, ok := s.requireProviderAccess(w, r, sv.RegistryID, "viewer")
		if !ok {
			return
		}
		if sv.OrgID != "" && reg.OrgID != "" && reg.OrgID != sv.OrgID {
			writeErr(w, http.StatusForbidden, "registry provider belongs to a different organization")
			return
		}
	}
	id, _ := crypto.NewID()
	sv.ID = id
	if sv.Kind == "" {
		sv.Kind = "app"
	}
	if sv.Engine == "" {
		sv.Engine = "auto"
	}
	if sv.Environment == "" {
		sv.Environment = "prod"
	}
	if sv.SpecJSON == "" {
		sv.SpecJSON = "{}"
	}
	if sv.Kind == "app" {
		var appSp core.AppSpec
		if json.Unmarshal([]byte(sv.SpecJSON), &appSp) == nil {
			appSp.MemoryMB = 0
			appSp.CPULimit = 0
			appSp.PIDsLimit = 0
			if b, err := json.Marshal(appSp); err == nil {
				sv.SpecJSON = string(b)
			}
		}
	}
	if sv.Kind == "database" {
		def, ok := docker.LookupDB(sv.Engine)
		if !ok {
			writeErr(w, http.StatusBadRequest, "unsupported database engine")
			return
		}
		var dsp core.DBSpec
		if err := json.Unmarshal([]byte(sv.SpecJSON), &dsp); err != nil {
			writeErr(w, http.StatusBadRequest, "invalid database spec_json")
			return
		}
		dsp.MemoryMB = 0
		dsp.CPULimit = 0
		if strings.TrimSpace(sv.Name) == "" {
			sv.Name = sv.Engine + "-" + id[:6]
		}
		ver, err := docker.ValidateDBVersion(sv.Engine, dsp.Version)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		dsp.Version = ver
		dsp.VolumePath = docker.DBVolumePath(sv.Engine, ver)
		if (sv.Engine == "postgres" || sv.Engine == "pgvector") && strings.EqualFold(strings.TrimSpace(dsp.Username), "root") {
			writeErr(w, http.StatusBadRequest, `username "root" is not valid for postgresql; use "postgres" or a custom role name`)
			return
		}
		dsp.Username, dsp.DBName = docker.NormalizeDBCreds(sv.Engine, dsp.Username, dsp.DBName)
		if strings.TrimSpace(dsp.DBName) == "" && (sv.Engine == "mysql" || sv.Engine == "mariadb" || sv.Engine == "mongo") {
			dsp.DBName = sv.Engine + "_" + id[:6]
		}
		if (sv.Engine == "postgres" || sv.Engine == "pgvector") && strings.EqualFold(dsp.DBName, dsp.Username) && strings.TrimSpace(req.SpecJSON) != "" {
			var rawSpec map[string]any
			if json.Unmarshal([]byte(req.SpecJSON), &rawSpec) == nil {
				if v, _ := rawSpec["db_name"].(string); strings.TrimSpace(v) == "" {
					dsp.DBName = sv.Engine + "_" + id[:6]
				}
			}
		}
		if dsp.PasswordPlain == "" && dsp.PasswordEnc == "" {
			if gen, err := crypto.NewToken(); err == nil && len(gen) >= 24 {
				dsp.PasswordPlain = gen[:24]
			}
		}
		if dsp.PasswordPlain != "" && s.d.Cipher != nil {
			if enc, err := s.d.Cipher.Encrypt(dsp.PasswordPlain, crypto.AAD("services", "spec_json", sv.ID)); err == nil {
				dsp.PasswordEnc = enc
				dsp.PasswordPlain = ""
				dsp.Encrypted = true
			}
		}
		if b, err := json.Marshal(dsp); err == nil {
			sv.SpecJSON = string(b)
		}
		if sv.Port <= 0 {
			sv.Port = def.DefaultPort
		}
		sv.Image = def.Image + ":" + ver
	}
	if err := s.d.DB.CreateService(r.Context(), &sv); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	shouldDeploy := false
	if sv.Kind == "database" {
		shouldDeploy = true
	} else if sv.Kind == "app" {
		autoDep := true
		if req.AutoDeploy != nil {
			autoDep = *req.AutoDeploy
		}
		var appSp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &appSp)
		if autoDep && (strings.TrimSpace(sv.Image) != "" || strings.TrimSpace(appSp.RepoURL) != "") {
			shouldDeploy = true
		}
	}
	var deployErr string
	if shouldDeploy && s.d.Docker != nil && s.d.Queue != nil {
		if j, dErr := s.launchDeploy(r.Context(), &sv, "", false); dErr != nil {
			deployErr = dErr.Error()
			sv.State = "failed"
			_ = s.d.DB.UpdateService(r.Context(), &sv)
		} else if j != nil {
			if j.QueuePosition > 0 {
				sv.State = "queued"
			} else if sv.Kind == "app" {
				sv.State = "building"
			} else {
				sv.State = "deploying"
			}
			_ = s.d.DB.UpdateService(r.Context(), &sv)
		}
	}
	if sv.OrgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: "service created: " + sv.Name})
	}
	var dom *core.Domain
	if sv.Kind == "app" {
		dom, _ = s.ensureAutoPreviewDomain(r.Context(), &sv)
	} else if sv.Kind == "database" {
		if dbDom, changed, err := s.autoEnableDBAccess(r.Context(), &sv); err == nil && dbDom != nil {
			dom = dbDom
			if changed {
				s.syncDBRouting(r.Context())
			} else if s.d.Caddy != nil {
				_ = s.d.Caddy.Sync(r.Context())
			}
		}
	}
	if dom == nil && req.MagicDomain {
		dom, _ = s.attachMagicDomain(r.Context(), &sv)
	}
	dto := s.enrichServiceDTO(sv)
	if deployErr != "" {
		writeJSON(w, http.StatusCreated, map[string]any{"service": dto, "domain": dom, "deploy_error": deployErr})
		return
	}
	if dom != nil {
		writeJSON(w, http.StatusCreated, map[string]any{"service": dto, "domain": dom})
		return
	}
	writeJSON(w, http.StatusCreated, dto)
}

func (s *Server) forwardIfRemote(w http.ResponseWriter, r *http.Request, sv *core.Service) bool {
	if sv == nil || sv.NodeID == "" || sv.NodeID == core.LocalNodeID {
		return false
	}
	n, err := s.d.DB.GetNode(r.Context(), sv.NodeID)
	if err != nil || n.Local {
		return false
	}
	if s.d.Cluster == nil {
		writeErr(w, http.StatusBadGateway, "cluster proxy unavailable")
		return true
	}
	if err := s.d.Cluster.Forward(w, r, n, r.URL.Path); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
	}
	return true
}

func (s *Server) getService(w http.ResponseWriter, r *http.Request) {
	sv, err := s.d.DB.GetService(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	p, _ := currentPrincipal(r.Context())
	if sv.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, sv.OrgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for service organization")
			return
		}
	}
	dto := s.enrichServiceDTO(*sv)
	if sv.Kind == "database" {
		canReveal := roleRank(p.role) >= roleRank("admin")
		if sv.OrgID != "" {
			canReveal = s.hasOrgAccess(r.Context(), p, sv.OrgID, "admin")
		}
		if _, changed, err := s.autoEnableDBAccess(r.Context(), sv); err == nil && changed {
			s.syncDBRouting(r.Context())
		}
		conn, _, _ := s.buildDBConnection(r.Context(), sv, canReveal)
		dto.Connection = conn
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) ensureAutoDBDomain(ctx context.Context, sv *core.Service) (*core.Domain, error) {
	// Permanent hostname rule: return any existing non-preview custom/default DB hostname unchanged.
	// Strictly NEVER read or fall back to preview_wildcard_domain or kind="preview" domains.
	if existing := s.findPrimaryDBDomain(ctx, sv.ID); existing != nil {
		return existing, nil
	}
	base, verified, _ := s.dbDomainConfig(ctx, sv.OrgID)
	cleanBase := caddy.NormalizeWildcardBase(base)
	if cleanBase == "" {
		return nil, errors.New("Attach a custom domain or configure a Default Database Domain under Domains -> Database before enabling external access.")
	}
	dnsStatus := "pending"
	if verified {
		dnsStatus = "verified"
	}
	var lastErr error
	for range 5 {
		host, err := caddy.GenerateSixCharHost(cleanBase)
		if err != nil {
			return nil, err
		}
		did, _ := crypto.NewID()
		dom := &core.Domain{
			ID:        did,
			ServiceID: sv.ID,
			Hostname:  host,
			Kind:      "prod",
			Port:      docker.DBExternalPort(sv.Engine),
			HTTPS:     true,
			DNSStatus: dnsStatus,
		}
		if err := s.d.DB.CreateDomain(ctx, dom); err != nil {
			lastErr = err
			continue
		}
		return dom, nil
	}
	return nil, lastErr
}

func (s *Server) updateServiceAccess(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "external TCP access settings apply only to databases")
		return
	}
	var req struct {
		ExposeExternal bool `json:"expose_external"`
		ExternalPort   int  `json:"external_port"`
		TLSEnabled     bool `json:"tls_enabled"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)

	var extDomain string
	if req.ExposeExternal {
		eng := strings.ToLower(strings.TrimSpace(sv.Engine))
		// MySQL/MariaDB is server-speaks-first: only one external instance can bind :3306 per host.
		if eng == "mysql" || eng == "mariadb" {
			if allSvcs, err := s.d.DB.ListServices(r.Context(), "", "database"); err == nil {
				for _, other := range allSvcs {
					if other.ID == sv.ID {
						continue
					}
					oe := strings.ToLower(strings.TrimSpace(other.Engine))
					if oe != "mysql" && oe != "mariadb" {
						continue
					}
					var oSpec core.DBSpec
					if json.Unmarshal([]byte(other.SpecJSON), &oSpec) == nil && oSpec.ExposeExternal {
						writeErr(w, http.StatusConflict, "Only one external MySQL/MariaDB instance can bind default port 3306 per host.")
						return
					}
				}
			}
		}
		dom, err := s.ensureAutoDBDomain(r.Context(), sv)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		extDomain = dom.Hostname
		dsp.ExposeExternal = true
		dsp.ExternalDisabled = false
		dsp.ExternalPort = docker.DBExternalPort(sv.Engine)
		dsp.TLSEnabled = eng != "mysql" && eng != "mariadb"
	} else {
		dsp.ExposeExternal = false
		dsp.ExternalDisabled = true
		dsp.ExternalPort = 0
		dsp.TLSEnabled = false
	}

	raw, err := json.Marshal(dsp)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	sv.SpecJSON = string(raw)
	if err := s.d.DB.UpdateService(r.Context(), sv); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to update access settings", err)
		return
	}
	// Trigger Caddy sync (registers /internal/caddy/ask + ClickHouse HTTP :443) and reconcile L4 router.
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(r.Context())
	}
	if s.d.Router != nil {
		if rErr := s.d.Router.Reconcile(r.Context()); rErr != nil {
			writeErr(w, http.StatusBadGateway, rErr.Error())
			return
		}
	}
	conn, _, _ := s.buildDBConnection(r.Context(), sv, true)
	writeJSON(w, http.StatusOK, map[string]any{
		"service_id":       sv.ID,
		"expose_external":  dsp.ExposeExternal,
		"external_port":    dsp.ExternalPort,
		"external_domain":  extDomain,
		"tls_enabled":      dsp.TLSEnabled,
		"restart_required": false,
		"verified":         dsp.ExposeExternal,
		"connection":       conn,
	})
}

func (s *Server) deleteService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	id := sv.ID
	if s.d.Docker != nil {
		for _, rep := range core.ParseReplicas(sv.ReplicasJSON) {
			if rep.ID != "" {
				_ = s.d.Docker.Remove(r.Context(), rep.ID)
			}
		}
		if sv.ContainerID != "" {
			_ = s.d.Docker.Remove(r.Context(), sv.ContainerID)
		}
	}
	err := s.d.DB.DeleteService(r.Context(), id)
	if err == nil {
		if s.d.Caddy != nil {
			_ = s.d.Caddy.Sync(r.Context())
		}
		if sv.OrgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: id, Status: "deleted", Message: "service deleted: " + sv.Name})
		}
	}
	delResp(w, err)
}

func (s *Server) serviceAction(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
		if !ok {
			return
		}
		if s.forwardIfRemote(w, r, sv) {
			return
		}
		if sv.ContainerID == "" {
			if action == "start" {
				var appSp core.AppSpec
				_ = json.Unmarshal([]byte(sv.SpecJSON), &appSp)
				canDeploy := sv.Kind == "database" || sv.Engine == "image" || strings.TrimSpace(appSp.RepoURL) != "" || strings.TrimSpace(sv.Image) != ""
				if !canDeploy {
					writeErr(w, http.StatusBadRequest, "cannot start project: no repository URL or container image configured")
					return
				}
				if s.d.Queue == nil {
					writeErr(w, http.StatusServiceUnavailable, "deploy queue unavailable")
					return
				}
				j, dErr := s.launchDeploy(r.Context(), sv, "", false)
				if dErr != nil {
					writeErr(w, http.StatusInternalServerError, dErr.Error())
					return
				}
				if j != nil && j.QueuePosition > 0 {
					sv.State = "queued"
				} else if sv.Kind == "app" {
					sv.State = "building"
				} else {
					sv.State = "deploying"
				}
				_ = s.d.DB.UpdateService(r.Context(), sv)
				if sv.OrgID != "" && s.bus != nil {
					s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: sv.Name + " " + sv.State})
				}
				dto := s.enrichServiceDTO(*sv)
				if j != nil && dto.QueuedJobID == "" {
					dto.QueuedJobID = j.ID
				}
				writeJSON(w, http.StatusAccepted, dto)
				return
			}
			writeErr(w, http.StatusBadRequest, "service has no active container")
			return
		}
		if s.d.Docker == nil {
			writeErr(w, http.StatusServiceUnavailable, "docker runtime unavailable")
			return
		}
		var err error
		switch action {
		case "start":
			err = s.d.Docker.Start(r.Context(), sv.ContainerID)
			sv.State = "running"
			if err == nil {
				s.ensurePostgresReady(r.Context(), sv, sv.ContainerID, nil)
			}
		case "stop":
			err = s.d.Docker.Stop(r.Context(), sv.ContainerID, 10)
			sv.State = "stopped"
		case "restart":
			err = s.d.Docker.Restart(r.Context(), sv.ContainerID, 10)
			sv.State = "running"
			if err == nil {
				s.ensurePostgresReady(r.Context(), sv, sv.ContainerID, nil)
			}
		}
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		_ = s.d.DB.UpdateService(r.Context(), sv)
		if orgID := s.orgIDForService(r.Context(), sv.ID); orgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: orgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: sv.Name + " " + action})
		}
		writeJSON(w, http.StatusOK, toServiceDTO(*sv))
	}
}

func (s *Server) detectService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	tmp, err := os.MkdirTemp("", "lightr-det-*")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	defer os.RemoveAll(tmp)
	if _, err := git.Clone(r.Context(), s.d.DB, s.d.Cipher, sv.ProviderID, sp.RepoURL, sp.Branch, tmp, nil); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	det, _ := build.Detect(tmp, sp.Context, nil)
	sp.DetectedEngine, sp.Runtime, sp.RootDir = det.Engine, det.Runtime, det.RootDir
	if raw, err := json.Marshal(sp); err == nil {
		sv.SpecJSON = string(raw)
		_ = s.d.DB.UpdateService(r.Context(), sv)
	}
	writeJSON(w, http.StatusOK, det)
}

func (s *Server) deployService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	var req struct {
		NoCache bool `json:"no_cache"`
	}
	_ = readJSON(w, r, &req)
	j, err := s.launchDeploy(r.Context(), sv, "", req.NoCache)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if j != nil && j.QueuePosition > 0 && sv.State != "running" {
		sv.State = "queued"
		_ = s.d.DB.UpdateService(r.Context(), sv)
		if sv.OrgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "queued", Message: "deploy queued: " + sv.Name})
		}
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

func (s *Server) rollbackService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	prev, err := s.d.DB.GetJob(r.Context(), r.PathValue("job"))
	if err != nil || prev.ServiceID != sv.ID || prev.ImageTag == "" {
		writeErr(w, http.StatusBadRequest, "previous job does not belong to this service or has no image_tag")
		return
	}
	j, err := s.launchDeploy(r.Context(), sv, prev.ImageTag, false)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	if j != nil && j.QueuePosition > 0 && sv.State != "running" {
		sv.State = "queued"
		_ = s.d.DB.UpdateService(r.Context(), sv)
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}

type deployOpt struct {
	JobID        string
	ReuseImage   string
	CommitSHA    string
	NoCache      bool
	PullOverride bool
	Prefetch     []string
}

func (s *Server) launchDeploy(ctx context.Context, sv *core.Service, reuseImage string, noCache bool) (*core.Job, error) {
	return s.launchDeployOpt(ctx, sv, deployOpt{ReuseImage: reuseImage, NoCache: noCache})
}

func (s *Server) ensurePostgresReady(ctx context.Context, sv *core.Service, cid string, emit jobs.Emit) {
	if s.d.Docker == nil || sv == nil || cid == "" || sv.Kind != "database" {
		return
	}
	eng := strings.ToLower(strings.TrimSpace(sv.Engine))
	if eng != "postgres" && eng != "pgvector" {
		return
	}
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
	pw := ""
	if dsp.PasswordEnc != "" && s.d.Cipher != nil {
		if dec, err := s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", sv.ID)); err == nil && dec != "" {
			pw = dec
		}
	}
	if pw == "" {
		pw = dsp.PasswordPlain
	}
	cmd, env, err := docker.EnsurePostgresRoleCmd(dsp.Username, dsp.DBName, pw)
	if err != nil {
		if emit != nil {
			emit("stderr", "[stage:db_init] "+err.Error())
		}
		return
	}
	eCtx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	_, stderr, code, _, execErr := s.d.Docker.ExecOutput(eCtx, cid, cmd, env, 64*1024)
	if emit != nil {
		if execErr != nil || code != 0 {
			msg := strings.TrimSpace(stderr)
			if msg == "" && execErr != nil {
				msg = execErr.Error()
			}
			emit("stderr", fmt.Sprintf("[stage:db_init] role/db check warning (exit=%d): %s", code, msg))
		} else {
			u, db := docker.NormalizeDBCreds(sv.Engine, dsp.Username, dsp.DBName)
			emit("stdout", fmt.Sprintf("[stage:db_init] verified role %q and database %q", u, db))
		}
	}
}

func (s *Server) rebuildDeployJob(ctx context.Context, job *core.Job) (jobs.JobFunc, error) {
	if job == nil || job.ServiceID == "" {
		return nil, errors.New("queued job missing service_id")
	}
	sv, err := s.d.DB.GetService(ctx, job.ServiceID)
	if err != nil {
		return nil, err
	}
	opt := deployOpt{CommitSHA: job.CommitSHA}
	if job.Kind == "rollback" && job.ImageTag != "" {
		opt.ReuseImage = job.ImageTag
	}
	return s.makeDeployFunc(sv, opt), nil
}

func (s *Server) launchDeployOpt(ctx context.Context, sv *core.Service, opt deployOpt) (*core.Job, error) {
	reuseImage := opt.ReuseImage
	kind := "deploy"
	if reuseImage != "" && !opt.PullOverride && len(opt.Prefetch) == 0 {
		kind = "rollback"
	}
	fn := s.makeDeployFunc(sv, opt)
	spec := jobs.Spec{ID: opt.JobID, ServiceID: sv.ID, Kind: kind, CommitSHA: opt.CommitSHA, ImageTag: reuseImage, Redactor: s.serviceRedactor(ctx, sv.ID)}
	if s.d.Queue != nil {
		return s.d.Queue.Enqueue(ctx, spec, fn)
	}
	return s.d.Runner.Run(ctx, spec, fn)
}

func (s *Server) makeDeployFunc(sv *core.Service, opt deployOpt) jobs.JobFunc {
	reuseImage, noCache := opt.ReuseImage, opt.NoCache
	return func(jCtx context.Context, emit jobs.Emit, job *core.Job) (retCode int64, retErr error) {
		for _, ln := range opt.Prefetch {
			emit("stdout", ln)
		}
		if opt.CommitSHA != "" {
			job.CommitSHA = opt.CommitSHA
		}
		// Refresh live service row and transition state when this job actually starts executing.
		if latest, lErr := s.d.DB.GetService(jCtx, sv.ID); lErr == nil && latest != nil {
			sv = latest
		}
		prevState := sv.State
		activeState := "deploying"
		if prevState == "running" {
			activeState = "redeploying"
		} else if sv.Kind == "app" {
			activeState = "building"
		}
		sv.State = activeState
		_ = s.d.DB.UpdateService(jCtx, sv)
		if sv.OrgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: activeState, Message: sv.Name + " " + activeState})
		}
		emit("stdout", fmt.Sprintf("[stage:prepare] %s %s (kind=%s engine=%s)", activeState, sv.Name, sv.Kind, sv.Engine))
		defer func() {
			if retErr != nil || retCode != 0 {
				if sv.ContainerID == "" {
					sv.State = "failed"
					_ = s.d.DB.UpdateService(context.Background(), sv)
					if sv.OrgID != "" && s.bus != nil {
						s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "failed", Message: sv.Name + " deploy failed"})
					}
				} else if prevState == "running" {
					sv.State = "running"
					_ = s.d.DB.UpdateService(context.Background(), sv)
					if sv.OrgID != "" && s.bus != nil {
						s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "running", Message: sv.Name + " redeploy failed; previous container still running"})
					}
				}
			} else if sv.State != "running" {
				sv.State = "running"
				_ = s.d.DB.UpdateService(context.Background(), sv)
				if sv.OrgID != "" && s.bus != nil {
					s.bus.Publish(BusEvent{OrgID: sv.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "running", Message: sv.Name + " running"})
				}
			}
			if s.d.Notify != nil {
				ev := notify.DeploySuccess
				if retErr != nil || retCode != 0 || (job.Status != "" && job.Status != core.JobSucceeded) {
					ev = notify.DeployFailed
				}
				s.d.Notify.Emit(ev, "Deploy "+sv.Name, "image="+job.ImageTag, nil)
			}
		}()
		orgNet := docker.OrgNetwork(sv.OrgID)
		var sp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		envMap, buildMap, err := s.resolveEnvs(jCtx, sv.ID)
		if err != nil {
			return 1, err
		}

		// Handle dedicated database image, writable named volume, init env, and healthcheck.
		var dbDef docker.DBEngine
		var dbInitEnv []string
		var dbVolBind string
		var dbHealth []string
		var dbPassword string
		if sv.Kind == "database" {
			var dsp core.DBSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
			if def, ok := docker.LookupDB(sv.Engine); ok {
				dbDef = def
				dbHealth = def.Healthcheck
				ver, vErr := docker.ValidateDBVersion(sv.Engine, dsp.Version)
				if vErr != nil {
					emit("stderr", vErr.Error())
					return 1, vErr
				}
				if reuseImage == "" {
					reuseImage = def.Image + ":" + ver
					opt.PullOverride = true
				}
				volPath := docker.DBVolumePath(sv.Engine, ver)
				if volPath != "" {
					namedVol := docker.DBNamedVolume(sv.ID)
					dbVolBind = namedVol + ":" + volPath
				}
				specDirty := false
				normUser, normDB := docker.NormalizeDBCreds(sv.Engine, dsp.Username, dsp.DBName)
				if normUser != dsp.Username {
					dsp.Username = normUser
					specDirty = true
				}
				if normDB != dsp.DBName {
					dsp.DBName = normDB
					specDirty = true
				}
				if dsp.Version != ver {
					dsp.Version = ver
					specDirty = true
				}
				if volPath != "" && dsp.VolumePath != volPath {
					dsp.VolumePath = volPath
					specDirty = true
				}
				pw := ""
				if dsp.PasswordEnc != "" && s.d.Cipher != nil {
					if dec, dErr := s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", sv.ID)); dErr == nil && dec != "" {
						pw = dec
					}
				}
				if pw == "" {
					pw = dsp.PasswordPlain
				}
				if pw == "" {
					if gen, gErr := crypto.NewToken(); gErr == nil && len(gen) >= 24 {
						pw = gen[:24]
						if s.d.Cipher != nil {
							if enc, eErr := s.d.Cipher.Encrypt(pw, crypto.AAD("services", "spec_json", sv.ID)); eErr == nil {
								dsp.PasswordEnc = enc
								dsp.PasswordPlain = ""
								dsp.Encrypted = true
								specDirty = true
							}
						} else {
							dsp.PasswordPlain = pw
							specDirty = true
						}
					}
				}
				if specDirty {
					if b, mErr := json.Marshal(dsp); mErr == nil {
						sv.SpecJSON = string(b)
						_ = s.d.DB.UpdateService(jCtx, sv)
					}
				}
				dbPassword = pw
				dbInitEnv = docker.DBInitEnv(sv.Engine, dsp.Username, dsp.DBName, pw)
				dbHealth = docker.DBHealthcheck(sv.Engine, dsp.Username, dsp.DBName)
				if sp.ShmSizeMB <= 0 && dsp.ShmSizeMB > 0 {
					sp.ShmSizeMB = dsp.ShmSizeMB
				}
				if sv.Port <= 0 {
					sv.Port = def.DefaultPort
				}
			}
			if dsp.ExposeExternal && dsp.TLSEnabled && s.d.Config != nil {
				tlsDir := filepath.Join(s.d.Config.VolumesDir(), sv.OrgID, sv.ID, "tls")
				if _, _, err := docker.EnsureDBTLS(tlsDir, sv.Name); err != nil {
					emit("stderr", "tls cert gen failed: "+err.Error())
					return 1, err
				}
				emit("stdout", "generated/verified database TLS certificates")
			}
			_ = dbDef
		}

		img := reuseImage
		if opt.PullOverride && img != "" {
			var ru, user, pass string
			if sv.RegistryID != "" {
				if reg, err := s.d.DB.GetProvider(jCtx, sv.RegistryID); err == nil {
					rc, _ := git.ResolveConfig(reg, s.d.Cipher)
					ru, user, pass = rc.BaseURL, rc.Username, rc.Secret
				}
			}
			emit("stdout", "[stage:pull] pulling "+img)
			if s.d.Docker == nil {
				emit("stderr", "docker unavailable")
				return 1, errors.New("docker unavailable")
			}
			if err := build.PullImage(jCtx, s.d.Docker, img, ru, user, pass, emit); err != nil {
				return 1, err
			}
		} else if img == "" {
			if sv.Engine == "image" {
				img = strings.TrimSpace(sv.Image)
				if img == "" {
					return 1, errors.New("no container image configured for this project")
				}
				if s.d.Docker == nil {
					return 1, errors.New("docker runtime unavailable")
				}
				var ru, user, pass string
				if sv.RegistryID != "" {
					if reg, err := s.d.DB.GetProvider(jCtx, sv.RegistryID); err == nil {
						rc, _ := git.ResolveConfig(reg, s.d.Cipher)
						ru, user, pass = rc.BaseURL, rc.Username, rc.Secret
					}
				}
				emit("stdout", "[stage:pull] pulling "+img)
				if err := build.PullImage(jCtx, s.d.Docker, img, ru, user, pass, emit); err != nil {
					return 1, err
				}
			} else {
				if strings.TrimSpace(sp.RepoURL) == "" {
					return 1, errors.New("no repository URL or container image configured for this project")
				}
				if s.d.Config == nil {
					return 1, errors.New("engine config unavailable")
				}
				lim := build.LoadLimits(jCtx, s.d.DB)
				if s.d.BuildSem != nil {
					emit("stdout", fmt.Sprintf("[stage:build] waiting for build slot (max_concurrent=%d)", lim.MaxConcurrent))
					rel, err := s.d.BuildSem.Acquire(jCtx, lim.MaxConcurrent)
					if err != nil {
						return 1, err
					}
					defer rel()
				}
				bCtx := jCtx
				if lim.TimeoutSec > 0 {
					var bCancel context.CancelFunc
					bCtx, bCancel = context.WithTimeout(jCtx, time.Duration(lim.TimeoutSec)*time.Second)
					defer bCancel()
				}
				bDir := filepath.Join(s.d.Config.BuildsDir(), job.ID)
				defer os.RemoveAll(bDir)
				emit("stdout", "[stage:clone] cloning "+sp.RepoURL)
				sha, err := git.Clone(bCtx, s.d.DB, s.d.Cipher, sv.ProviderID, sp.RepoURL, sp.Branch, bDir, emit)
				if err != nil {
					return 1, err
				}
				job.CommitSHA = sha
				short := job.ID[:8]
				if len(sha) >= 8 {
					short = sha[:8]
				}
				img = fmt.Sprintf("lightr/%s:%s", sv.ID, short)
				logW := build.WrapEmit(emit)
				det, detErr := build.Detect(bDir, sp.Context, logW)
				if detErr != nil {
					return 1, detErr
				}
				eng := sv.Engine
				if eng == "auto" {
					eng = det.Engine
					reason := strings.Join(det.Reasons, ", ")
					if reason == "" {
						reason = "default rule"
					}
					emit("stdout", fmt.Sprintf("[stage:detect] auto-selected builder=%s (%s)", eng, reason))
					if resolved, note := build.ResolveAvailableAuto(eng); resolved != eng {
						eng = resolved
						emit("stdout", fmt.Sprintf("[stage:detect] %s", note))
					}
				}
				bldr, err := build.Lookup(eng)
				if err != nil {
					return 1, err
				}
				appDir := bDir
				if det.RootDir != "" && det.RootDir != "." {
					appDir = filepath.Join(bDir, det.RootDir)
				}
				dfPath := sp.Dockerfile
				if dfPath == "" && eng == "dockerfile" && det.Dockerfile != "" {
					dfPath = det.Dockerfile
				}
				res, err := bldr.Build(bCtx, build.Request{
					ServiceID: sv.ID, RepoDir: bDir, AppDir: appDir, ImageTag: img,
					Dockerfile: dfPath, PublishDir: sp.PublishDir,
					BuildCmd: sp.BuildCmd, StartCmd: sp.StartCmd, NoCache: noCache,
					MemoryMB: lim.MemoryMB, CPUs: lim.CPUs, Env: buildMap,
				}, logW)
				if err != nil {
					return 1, err
				}
				img = res.ImageTag
			}
		}
		job.ImageTag = img

		envPort := 8080
		if sv.Kind != "database" {
			if rawP, ok := envMap["PORT"]; ok {
				if p, err := strconv.Atoi(strings.TrimSpace(rawP)); err == nil && p > 0 {
					envPort = p
				}
			} else {
				envMap["PORT"] = "8080"
			}
			if _, ok := envMap["HOST"]; !ok {
				envMap["HOST"] = "0.0.0.0"
			}
		}
		envList := make([]string, 0, len(envMap)+len(dbInitEnv))
		envList = append(envList, dbInitEnv...)
		for k, v := range envMap {
			envList = append(envList, k+"="+v)
		}
		if s.d.Docker == nil {
			emit("stderr", "docker unavailable")
			return 1, errors.New("docker unavailable")
		}
		var binds []string
		if s.d.Files != nil {
			binds, err = s.d.Files.Materialize(jCtx, s.d.DB, s.d.Cipher, sv.ID)
			if err != nil {
				return 1, err
			}
		}
		if dbVolBind != "" {
			binds = append(binds, dbVolBind)
		}
		labels := map[string]string{"lightr.org_id": sv.OrgID, "lightr.service_id": sv.ID}
		for k, v := range sp.Labels {
			labels[k] = v
		}
		var customCmd []string
		if strings.TrimSpace(sp.CustomCmd) != "" {
			customCmd = strings.Fields(sp.CustomCmd)
		} else if sv.Kind == "database" && dbPassword != "" {
			switch strings.ToLower(strings.TrimSpace(sv.Engine)) {
			case "redis":
				customCmd = []string{"redis-server", "--requirepass", dbPassword, "--appendonly", "yes"}
			case "valkey":
				customCmd = []string{"valkey-server", "--requirepass", dbPassword, "--appendonly", "yes"}
			}
		}
		replicas := sp.Replicas
		if replicas < 1 {
			replicas = 1
		}
		oldReps := core.ParseReplicas(sv.ReplicasJSON)
		oldCID := sv.ContainerID

		rp := strings.TrimSpace(sp.RestartPolicy)
		if rp == "" {
			rp = "unless-stopped"
		}
		var capAdd []string
		// All database containers stay private on lightr_net_<org_id> with zero Docker host
		// port bindings; external traffic routes through the built-in L4 Protocol/SNI router.
		if sv.Kind == "database" {
			capAdd = docker.DBMinimalCaps
		} else {
			capAdd = docker.AppMinimalCaps
		}
		extraNets := docker.ServiceExtraNetworks(sv.Kind, sp.ExtraNetworks)
		newReps := make([]core.Replica, 0, replicas)
		for i := range replicas {
			sfx, _ := crypto.NewID()
			cname := fmt.Sprintf("lightr_svc_%s_%d_%s", sv.ID[:6], i, sfx[:4])
			emit("stdout", fmt.Sprintf("[stage:deploy] creating container %s from %s on network %s", cname, img, orgNet))
			// Zero-downtime cutover: boot and healthcheck WITHOUT the live internal alias first.
			cid, err := s.d.Docker.CreateAndStart(jCtx, docker.Spec{
				Name: cname, Image: img,
				Network: orgNet, ExtraNetworks: extraNets, Alias: "",
				Env: envList, Cmd: customCmd, Binds: binds, CapAdd: capAdd,
				InternalPort: sv.Port, HostPort: 0, BindPublic: false,
				ShmSizeMB: sp.ShmSizeMB,
				RestartPolicy: rp, Healthcheck: dbHealth, Labels: labels,
			})
			if err != nil {
				for _, r := range newReps {
					_ = s.d.Docker.Remove(context.Background(), r.ID)
				}
				return 1, err
			}
			emit("stdout", fmt.Sprintf("[stage:start] started container %s", cid[:min(len(cid), 12)]))
			if sv.Kind == "database" {
				s.ensurePostgresReady(jCtx, sv, cid, emit)
			}
			if sp.PreDeployCmd != "" && i == 0 {
				if code, err := s.d.Docker.Exec(jCtx, cid, []string{"/bin/sh", "-c", sp.PreDeployCmd}, emit); err != nil || code != 0 {
					_ = s.d.Docker.Remove(context.Background(), cid)
					for _, r := range newReps {
						_ = s.d.Docker.Remove(context.Background(), r.ID)
					}
					return 1, fmt.Errorf("pre_deploy_cmd failed (exit=%d): %v", code, err)
				}
			}
			cip, exposed, err := s.d.Docker.BridgeIP(jCtx, cid, orgNet)
			if err != nil || cip == "" {
				_ = s.d.Docker.Remove(context.Background(), cid)
				for _, r := range newReps {
					_ = s.d.Docker.Remove(context.Background(), r.ID)
				}
				return 1, fmt.Errorf("bridge ip: %w", err)
			}
			port := sv.Port
			if sv.AutoPort || port <= 0 {
				port, err = s.d.Docker.DiscoverPort(jCtx, cid, cip, exposed, envPort, sp.HealthcheckPath, 45*time.Second, func(m string) {
					emit("stdout", "[stage:port_discover] "+m)
				})
				if err != nil {
					_ = s.d.Docker.Remove(context.Background(), cid)
					for _, r := range newReps {
						_ = s.d.Docker.Remove(context.Background(), r.ID)
					}
					return 1, err
				}
			}
			newReps = append(newReps, core.Replica{ID: cid, IP: cip, Port: port})
		}

		sv.ContainerID, sv.ContainerIP, sv.Port, sv.Image, sv.State = newReps[0].ID, newReps[0].IP, newReps[0].Port, img, "running"
		sv.ReplicasJSON = core.MarshalReplicas(newReps)
		emit("stdout", fmt.Sprintf("[stage:ready] container %s running on %s:%d", newReps[0].ID[:min(len(newReps[0].ID), 12)], newReps[0].IP, newReps[0].Port))
		// Atomically cut over permanent internal DNS alias after healthcheck passes.
		if sv.Code != "" {
			if err := s.d.Docker.SwapAlias(jCtx, orgNet, oldCID, newReps[0].ID, sv.Code); err != nil {
				emit("stderr", "alias swap warning: "+err.Error())
			}
		}
		_ = s.d.DB.UpdateService(jCtx, sv)
		if sv.Kind == "app" {
			if pvDom, pvErr := caddy.RotatePreviewDomain(jCtx, s.d.DB, sv); pvErr == nil && pvDom != nil {
				emit("stdout", "[stage:preview] https://"+pvDom.Hostname)
				if sv.OrgID != "" && s.bus != nil {
					s.bus.Publish(BusEvent{
						OrgID: sv.OrgID, Type: "domain.dns", Resource: "domains", ResourceID: pvDom.ID,
						Status: pvDom.DNSStatus, Message: "preview rotated: " + pvDom.Hostname,
						Meta: map[string]any{"service_id": sv.ID, "hostname": pvDom.Hostname, "kind": "preview"},
					})
				}
			}
		}
		if s.d.Caddy != nil {
			if cErr := s.d.Caddy.SyncWithRetry(jCtx, 3); cErr != nil {
				emit("stderr", "[stage:caddy] sync failed: "+cErr.Error())
			} else {
				emit("stdout", "[stage:caddy] routes and TLS configuration synced")
			}
		}
		if sv.Kind == "database" && s.d.Router != nil {
			_ = s.d.Router.Reconcile(jCtx)
		}
		if sp.PostDeployCmd != "" {
			_, _ = s.d.Docker.Exec(jCtx, newReps[0].ID, []string{"/bin/sh", "-c", sp.PostDeployCmd}, emit)
		}
		seenOld := make(map[string]bool)
		if oldCID != "" {
			seenOld[oldCID] = true
		}
		for _, r := range oldReps {
			if r.ID != "" {
				seenOld[r.ID] = true
			}
		}
		newSet := make(map[string]bool, len(newReps))
		for _, r := range newReps {
			newSet[r.ID] = true
		}
		grace := sp.StopGraceSec
		if grace <= 0 {
			grace = 15
		}
		hasOld := false
		for oid := range seenOld {
			if !newSet[oid] {
				hasOld = true
				break
			}
		}
		if hasOld {
			emit("stdout", fmt.Sprintf("[stage:drain] waiting %ds for in-flight requests to drain", grace))
			select {
			case <-time.After(time.Duration(grace) * time.Second):
			case <-jCtx.Done():
			}
		}
		for oid := range seenOld {
			if !newSet[oid] {
				_ = s.d.Docker.Stop(context.Background(), oid, grace)
				_ = s.d.Docker.Remove(context.Background(), oid)
			}
		}

		// Honor per-service automatic pruning toggle and pinned build retention list.
		bpol := s.loadBuildPolicy(jCtx, sv.ID, sp.ImageRetention)
		if !bpol.AutoPrune {
			if emit != nil {
				emit("stdout", "[stage:cleanup] automatic pruning disabled; retaining all historical builds")
			}
		} else {
			keep := []string{img}
			pinnedSet := make(map[string]bool, len(bpol.PinnedJobIDs))
			for _, pid := range bpol.PinnedJobIDs {
				pinnedSet[pid] = true
			}
			if hist, err := s.d.DB.ListServiceImages(jCtx, sv.ID); err == nil {
				recent := 0
				for _, hj := range hist {
					if pinnedSet[hj.ID] {
						keep = append(keep, hj.ImageTag)
						continue
					}
					if recent < bpol.ImageRetention {
						keep = append(keep, hj.ImageTag)
						recent++
					}
				}
			}
			_, _ = s.d.Docker.PruneServiceImages(jCtx, sv.ID, keep, emit)
		}
		// Post-deploy safe build cache cleanup (skipped automatically while any other build holds the lock).
		if bpol.AutoPrune && (s.d.BuildSem == nil || s.d.BuildSem.ActiveCount() <= 1) {
			if reclaimed, err := s.d.Docker.PruneTarget(jCtx, "buildcache", emit); err == nil && reclaimed > 0 && emit != nil {
				emit("stdout", fmt.Sprintf("[stage:cleanup] reclaimed %d bytes of build cache", reclaimed))
			}
		}
		return 0, nil
	}
}

func (s *Server) serviceLogs(w http.ResponseWriter, r *http.Request) {
	sv, err := s.d.DB.GetService(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	p, _ := currentPrincipal(r.Context())
	if sv.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, sv.OrgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for service organization")
			return
		}
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "no active container")
		return
	}
	q := r.URL.Query()
	getActive := func() string {
		cur, err := s.d.DB.GetService(r.Context(), sv.ID)
		if err != nil {
			return ""
		}
		return cur.ContainerID
	}
	_ = s.d.Docker.StreamServiceLogs(r.Context(), sv.ContainerID, getActive, docker.LogOpts{
		Tail: q.Get("tail"), Follow: q.Get("follow") != "false", Since: q.Get("since"),
		Stream: q.Get("stream"), Search: q.Get("search"), Redactor: s.serviceRedactor(r.Context(), sv.ID),
	}, w)
}

func (s *Server) serviceExec(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "no active container")
		return
	}
	_ = s.d.Docker.ExecWSOrigin(r.Context(), sv.ContainerID, nil, nil, s.uiOrigin(r.Context()), w, r)
}

func (s *Server) serviceConsole(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "console is only available for database services")
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "database has no active container")
		return
	}
	conn, _, _ := s.buildDBConnection(r.Context(), sv, true)
	cmd, env, err := docker.DBConsoleCmd(sv.Engine, conn.Username, conn.Database, conn.Password)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.d.Docker.ExecWSOrigin(r.Context(), sv.ContainerID, cmd, env, s.uiOrigin(r.Context()), w, r)
}

func (s *Server) serviceStats(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "no active container")
		return
	}
	wantStream := r.URL.Query().Get("stream") == "1" || strings.EqualFold(r.URL.Query().Get("stream"), "true")
	if !wantStream {
		raw, err := s.d.Docker.Stats(r.Context(), sv.ContainerID)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, json.RawMessage(raw))
		return
	}
	rc, err := s.d.Docker.StatsStream(r.Context(), sv.ContainerID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	defer rc.Close()

	h := w.Header()
	h.Set("Content-Type", "application/x-ndjson")
	h.Set("Cache-Control", "no-cache")
	h.Set("Connection", "keep-alive")
	h.Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	ctrl := http.NewResponseController(w)
	dec := json.NewDecoder(rc)
	enc := json.NewEncoder(w)

	var prevRx, prevTx uint64
	var prevAt time.Time
	for {
		var frame struct {
			CPUStats struct {
				CPUUsage struct {
					TotalUsage uint64 `json:"total_usage"`
				} `json:"cpu_usage"`
				SystemCPUUsage uint64 `json:"system_cpu_usage"`
				OnlineCPUs     int    `json:"online_cpus"`
			} `json:"cpu_stats"`
			PreCPUStats struct {
				CPUUsage struct {
					TotalUsage uint64 `json:"total_usage"`
				} `json:"cpu_usage"`
				SystemCPUUsage uint64 `json:"system_cpu_usage"`
			} `json:"precpu_stats"`
			MemoryStats struct {
				Usage uint64            `json:"usage"`
				Limit uint64            `json:"limit"`
				Stats map[string]uint64 `json:"stats"`
			} `json:"memory_stats"`
			Networks map[string]struct {
				RxBytes uint64 `json:"rx_bytes"`
				TxBytes uint64 `json:"tx_bytes"`
			} `json:"networks"`
			BlkioStats struct {
				IoServiceBytesRecursive []struct {
					Op    string `json:"op"`
					Value uint64 `json:"value"`
				} `json:"io_service_bytes_recursive"`
			} `json:"blkio_stats"`
		}
		if err := dec.Decode(&frame); err != nil {
			return
		}
		now := time.Now().UTC()
		var cpuPct float64
		cpuDelta := float64(frame.CPUStats.CPUUsage.TotalUsage - frame.PreCPUStats.CPUUsage.TotalUsage)
		sysDelta := float64(frame.CPUStats.SystemCPUUsage - frame.PreCPUStats.SystemCPUUsage)
		if cpuDelta > 0 && sysDelta > 0 {
			cpus := float64(frame.CPUStats.OnlineCPUs)
			if cpus <= 0 {
				cpus = 1
			}
			cpuPct = (cpuDelta / sysDelta) * cpus * 100.0
		}
		memUsed := frame.MemoryStats.Usage
		if cache, ok := frame.MemoryStats.Stats["inactive_file"]; ok && memUsed > cache {
			memUsed -= cache
		} else if cache, ok := frame.MemoryStats.Stats["cache"]; ok && memUsed > cache {
			memUsed -= cache
		}
		var netRx, netTx uint64
		for _, n := range frame.Networks {
			netRx += n.RxBytes
			netTx += n.TxBytes
		}
		var rxRate, txRate float64
		if !prevAt.IsZero() {
			if dt := now.Sub(prevAt).Seconds(); dt > 0 && netRx >= prevRx && netTx >= prevTx {
				rxRate = float64(netRx-prevRx) / dt
				txRate = float64(netTx-prevTx) / dt
			}
		}
		prevRx, prevTx, prevAt = netRx, netTx, now
		var blkRead, blkWrite uint64
		for _, b := range frame.BlkioStats.IoServiceBytesRecursive {
			switch strings.ToLower(b.Op) {
			case "read":
				blkRead += b.Value
			case "write":
				blkWrite += b.Value
			}
		}
		point := map[string]any{
			"ts":          now.Format("2006-01-02T15:04:05.000Z"),
			"cpu_pct":     cpuPct,
			"mem_used":    memUsed,
			"mem_limit":   frame.MemoryStats.Limit,
			"net_rx":      netRx,
			"net_tx":      netTx,
			"net_rx_rate": rxRate,
			"net_tx_rate": txRate,
			"block_read":  blkRead,
			"block_write": blkWrite,
		}
		if err := enc.Encode(point); err != nil {
			return
		}
		if err := ctrl.Flush(); err != nil {
			return
		}
	}
}

func (s *Server) serviceMetrics(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	rng := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("range")))
	dur := time.Hour
	switch rng {
	case "15m":
		dur = 15 * time.Minute
	case "1h", "":
		rng = "1h"
		dur = time.Hour
	case "6h":
		dur = 6 * time.Hour
	case "24h":
		dur = 24 * time.Hour
	default:
		rng = "1h"
		dur = time.Hour
	}
	since := time.Now().UTC().Add(-dur).Format("2006-01-02T15:04:05.000Z")
	list, err := s.d.DB.ListMetrics(r.Context(), sv.ID, since)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type point struct {
		TS          string  `json:"ts"`
		CPUPct      float64 `json:"cpu_pct"`
		MemUsed     int64   `json:"mem_used"`
		MemLimit    int64   `json:"mem_limit"`
		NetRx       int64   `json:"net_rx"`
		NetTx       int64   `json:"net_tx"`
		NetRxRate   float64 `json:"net_rx_rate"`
		NetTxRate   float64 `json:"net_tx_rate"`
		BlockRead   int64   `json:"block_read"`
		BlockWrite  int64   `json:"block_write"`
		PIDs        int64   `json:"pids"`
		Healthy     bool    `json:"healthy"`
	}
	points := make([]point, 0, len(list))
	for _, m := range list {
		points = append(points, point{
			TS:         m.RecordedAt,
			CPUPct:     m.CPU,
			MemUsed:    m.MemUsed,
			MemLimit:   m.MemLimit,
			NetRx:      m.NetRx,
			NetTx:      m.NetTx,
			NetRxRate:  m.NetRxRate,
			NetTxRate:  m.NetTxRate,
			BlockRead:  m.BlkRead,
			BlockWrite: m.BlkWrite,
			PIDs:       m.PIDs,
			Healthy:    m.Healthy,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"service_id": sv.ID,
		"range":      rng,
		"points":     points,
	})
}

const maxQueryBytes = 32 * 1024

// ParseTSVQueryResult splits tab-delimited database CLI output into columns and bounded rows.
func ParseTSVQueryResult(engine, raw string, maxRows int) (columns []string, rows [][]string, truncated bool) {
	if maxRows <= 0 || maxRows > 500 {
		maxRows = 200
	}
	cleaned := strings.ReplaceAll(raw, "\r\n", "\n")
	lines := strings.Split(strings.TrimRight(cleaned, "\n"), "\n")
	if len(lines) == 0 || (len(lines) == 1 && strings.TrimSpace(lines[0]) == "") {
		return []string{}, [][]string{}, false
	}
	eng := strings.ToLower(strings.TrimSpace(engine))
	if (eng == "postgres" || eng == "pgvector") && len(lines) >= 2 {
		last := strings.TrimSpace(lines[len(lines)-1])
		if strings.HasPrefix(last, "(") && (strings.HasSuffix(last, " row)") || strings.HasSuffix(last, " rows)")) {
			lines = lines[:len(lines)-1]
		}
	}
	if len(lines) == 0 || (len(lines) == 1 && strings.TrimSpace(lines[0]) == "") {
		return []string{}, [][]string{}, false
	}
	columns = strings.Split(lines[0], "\t")
	dataLines := lines[1:]
	if len(dataLines) > maxRows {
		dataLines = dataLines[:maxRows]
		truncated = true
	}
	rows = make([][]string, 0, len(dataLines))
	for _, ln := range dataLines {
		if ln == "" && len(columns) == 0 {
			continue
		}
		cells := strings.Split(ln, "\t")
		for len(cells) < len(columns) {
			cells = append(cells, "")
		}
		if len(cells) > len(columns) {
			cells = cells[:len(columns)]
		}
		rows = append(rows, cells)
	}
	return columns, rows, truncated
}

func (s *Server) serviceQuery(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "query console is only available for database services")
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "database has no active container")
		return
	}
	var req struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	q := strings.TrimSpace(req.Query)
	if q == "" {
		writeErr(w, http.StatusBadRequest, "query is required")
		return
	}
	if len(q) > maxQueryBytes {
		writeErr(w, http.StatusBadRequest, "query exceeds 32 KiB limit")
		return
	}
	conn, _, _ := s.buildDBConnection(r.Context(), sv, true)
	cmd, env, format, err := docker.DBQueryCmd(sv.Engine, conn.Username, conn.Database, conn.Password, q)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	limit := req.Limit
	if limit <= 0 || limit > 500 {
		limit = 200
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	start := time.Now()
	stdout, stderr, exitCode, bufTrunc, execErr := s.d.Docker.ExecOutput(ctx, sv.ContainerID, cmd, env, 1<<20)
	durMs := time.Since(start).Milliseconds()

	if sv.OrgID != "" {
		s.writeRevealAudit(r.Context(), r, sv.OrgID, "service.query", sv.ID)
	}

	if execErr != nil {
		errText := strings.TrimSpace(stderr)
		if errText == "" {
			errText = execErr.Error()
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"columns":     []string{},
			"rows":        [][]string{},
			"row_count":   0,
			"truncated":   false,
			"duration_ms": durMs,
			"username":    conn.Username,
			"database":    conn.Database,
			"error":       docker.FormatDBAuthError(sv.Engine, conn.Username, conn.Database, errText),
		})
		return
	}
	if exitCode != 0 {
		errText := strings.TrimSpace(stderr)
		if errText == "" {
			errText = strings.TrimSpace(stdout)
		}
		if errText == "" {
			errText = fmt.Sprintf("query exited with code %d", exitCode)
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"columns":     []string{},
			"rows":        [][]string{},
			"row_count":   0,
			"truncated":   false,
			"duration_ms": durMs,
			"username":    conn.Username,
			"database":    conn.Database,
			"error":       docker.FormatDBAuthError(sv.Engine, conn.Username, conn.Database, errText),
		})
		return
	}
	if format == "tsv" {
		cols, rows, rowTrunc := ParseTSVQueryResult(sv.Engine, stdout, limit)
		resp := map[string]any{
			"columns":     cols,
			"rows":        rows,
			"row_count":   len(rows),
			"truncated":   bufTrunc || rowTrunc,
			"duration_ms": durMs,
		}
		if len(cols) == 0 && strings.TrimSpace(stdout) != "" {
			resp["raw_output"] = strings.TrimSpace(stdout)
		} else if len(rows) == 0 && len(cols) == 1 && (strings.HasPrefix(cols[0], "INSERT ") || strings.HasPrefix(cols[0], "UPDATE ") || strings.HasPrefix(cols[0], "DELETE ") || strings.HasPrefix(cols[0], "CREATE ") || strings.HasPrefix(cols[0], "DROP ") || strings.HasPrefix(cols[0], "ALTER ")) {
			resp["columns"] = []string{}
			resp["raw_output"] = cols[0]
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"columns":     []string{},
		"rows":        [][]string{},
		"row_count":   0,
		"truncated":   bufTrunc,
		"duration_ms": durMs,
		"raw_output":  strings.TrimRight(stdout, "\n"),
	})
}

func (s *Server) backupService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		ProviderID      string `json:"provider_id"`
		Encrypt         bool   `json:"encrypt"`
		IncludeKey      bool   `json:"include_key"`
		ConfirmKeyExport bool  `json:"confirm_key_export"`
	}
	_ = readJSON(w, r, &req)
	p, _ := currentPrincipal(r.Context())
	if req.IncludeKey {
		if !s.isPlatformOwner(p) || !req.ConfirmKeyExport {
			writeErr(w, http.StatusForbidden, "bundling master key requires platform owner role and confirm_key_export=true")
			return
		}
	}
	if req.ProviderID != "" {
		if _, ok := s.requireProviderAccess(w, r, req.ProviderID, "admin"); !ok {
			return
		}
	}
	j, err := backup.Run(r.Context(), s.d.DB, s.d.Cipher, s.d.Runner, s.d.ConfigPath, s.d.Config.KeyPath, s.d.Config.BackupsDir(), sv.ID, req.ProviderID, "", "backup", req.Encrypt, req.IncludeKey, 0)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, toJobDTO(*j))
}
