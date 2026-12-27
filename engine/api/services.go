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
	projID := r.URL.Query().Get("project_id")
	if projID != "" {
		if _, ok := s.requireProjectAccess(w, r, projID, "viewer"); !ok {
			return
		}
	}
	list, err := s.d.DB.ListServices(r.Context(), projID, r.URL.Query().Get("kind"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Filter cross-org services out when caller is user/org-scoped.
	if projID == "" && (p.userID != "" || p.orgID != "") {
		allowed := map[string]bool{}
		if p.userID != "" {
			if orgs, err := s.d.DB.ListUserOrgs(r.Context(), p.userID); err == nil {
				for _, o := range orgs {
					allowed[o.ID] = true
				}
			}
		} else if p.orgID != "" {
			allowed[p.orgID] = true
		}
		projOrg := map[string]string{}
		if projs, err := s.d.DB.ListProjects(r.Context()); err == nil {
			for _, pr := range projs {
				projOrg[pr.ID] = pr.OrgID
			}
		}
		out := make([]core.Service, 0, len(list))
		for _, sv := range list {
			oid := projOrg[sv.ProjectID]
			if oid == "" || allowed[oid] {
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
	writeJSON(w, http.StatusOK, map[string]any{"services": toServiceDTOs(win), "pagination": meta})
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
		Name        string `json:"name"`
		Environment string `json:"environment"`
		Engine      string `json:"engine"`
		Port        *int   `json:"port"`
		AutoPort    *bool  `json:"auto_port"`
		Image       string `json:"image"`
		SpecJSON    string `json:"spec_json"`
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
	if err := s.d.DB.UpdateService(r.Context(), sv); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if orgID := s.orgIDForService(r.Context(), sv.ID); orgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{OrgID: orgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: "service updated: " + sv.Name})
	}
	writeJSON(w, http.StatusOK, toServiceDTO(*sv))
}

func (s *Server) makeMagicDomain(ctx context.Context, name string) string {
	var base string
	if st, err := s.d.DB.GetSetting(ctx, "magic_base_domain"); err == nil {
		base = strings.TrimSpace(st.Value)
	}
	var ip string
	if s.d.DNS != nil {
		ip, _ = s.d.DNS.PublicIPs(ctx)
	} else if s.d.Config != nil {
		ip = s.d.Config.PublicIPv4
	}
	return caddy.MagicDomain(name, base, ip)
}

func (s *Server) attachMagicDomain(ctx context.Context, sv *core.Service) (*core.Domain, error) {
	host := s.makeMagicDomain(ctx, sv.Name)
	did, _ := crypto.NewID()
	dom := &core.Domain{ID: did, ServiceID: sv.ID, Hostname: host, Port: sv.Port, HTTPS: true}
	if err := s.d.DB.CreateDomain(ctx, dom); err != nil {
		return nil, err
	}
	if s.d.Caddy != nil {
		_ = s.d.Caddy.Sync(ctx)
	}
	return dom, nil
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
	var req struct {
		core.Service
		SpecJSON    string `json:"spec_json"`
		MagicDomain bool   `json:"magic_domain"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	sv := req.Service
	if req.SpecJSON != "" {
		sv.SpecJSON = req.SpecJSON
	}
	if sv.ProjectID == "" {
		writeErr(w, http.StatusBadRequest, "project_id is required")
		return
	}
	proj, ok := s.requireProjectAccess(w, r, sv.ProjectID, "developer")
	if !ok {
		return
	}
	if sv.ProviderID != "" {
		prov, ok := s.requireProviderAccess(w, r, sv.ProviderID, "viewer")
		if !ok {
			return
		}
		if proj.OrgID != "" && prov.OrgID != "" && prov.OrgID != proj.OrgID {
			writeErr(w, http.StatusForbidden, "provider belongs to a different organization")
			return
		}
	}
	if sv.RegistryID != "" {
		reg, ok := s.requireProviderAccess(w, r, sv.RegistryID, "viewer")
		if !ok {
			return
		}
		if proj.OrgID != "" && reg.OrgID != "" && reg.OrgID != proj.OrgID {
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
	if err := s.d.DB.CreateService(r.Context(), &sv); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if proj.OrgID != "" && s.bus != nil {
		s.bus.Publish(BusEvent{OrgID: proj.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: sv.State, Message: "service created: " + sv.Name})
	}
	var dom *core.Domain
	if req.MagicDomain {
		dom, _ = s.attachMagicDomain(r.Context(), &sv)
	}
	if dom != nil {
		writeJSON(w, http.StatusCreated, map[string]any{"service": toServiceDTO(sv), "domain": dom})
		return
	}
	writeJSON(w, http.StatusCreated, toServiceDTO(sv))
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
	if proj, err := s.d.DB.GetProject(r.Context(), sv.ProjectID); err == nil && proj.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, proj.OrgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for service organization")
			return
		}
	}
	writeJSON(w, http.StatusOK, toServiceDTO(*sv))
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
		if proj, pErr := s.d.DB.GetProject(r.Context(), sv.ProjectID); pErr == nil && proj.OrgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: proj.OrgID, Type: "service.state", Resource: "services", ResourceID: id, Status: "deleted", Message: "service deleted: " + sv.Name})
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
		if s.d.Docker == nil || sv.ContainerID == "" {
			writeErr(w, http.StatusBadRequest, "service has no active container")
			return
		}
		var err error
		switch action {
		case "start":
			err = s.d.Docker.Start(r.Context(), sv.ContainerID)
			sv.State = "running"
		case "stop":
			err = s.d.Docker.Stop(r.Context(), sv.ContainerID, 10)
			sv.State = "stopped"
		case "restart":
			err = s.d.Docker.Restart(r.Context(), sv.ContainerID, 10)
			sv.State = "running"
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
	writeJSON(w, http.StatusAccepted, j)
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
	writeJSON(w, http.StatusAccepted, j)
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

func (s *Server) launchDeployOpt(ctx context.Context, sv *core.Service, opt deployOpt) (*core.Job, error) {
	reuseImage, noCache := opt.ReuseImage, opt.NoCache
	kind := "deploy"
	if reuseImage != "" && !opt.PullOverride && len(opt.Prefetch) == 0 {
		kind = "rollback"
	}
	fn := func(jCtx context.Context, emit jobs.Emit, job *core.Job) (int64, error) {
		for _, ln := range opt.Prefetch {
			emit("stdout", ln)
		}
		if opt.CommitSHA != "" {
			job.CommitSHA = opt.CommitSHA
		}
		defer func() {
			if s.d.Notify != nil {
				ev := notify.DeploySuccess
				if job.Status != "" && job.Status != core.JobSucceeded {
					ev = notify.DeployFailed
				}
				s.d.Notify.Emit(ev, "Deploy "+sv.Name, "image="+job.ImageTag, nil)
			}
		}()
		proj, err := s.d.DB.GetProject(jCtx, sv.ProjectID)
		if err != nil {
			return 1, err
		}
		var sp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		envMap, buildMap, err := s.resolveEnvs(jCtx, sv.ID)
		if err != nil {
			emit("stderr", err.Error())
			return 1, err
		}

		// Handle external DB TLS cert generation if enabled.
		if sv.Kind == "database" {
			var dsp core.DBSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
			if dsp.ExposeExternal && dsp.TLSEnabled && s.d.Config != nil {
				tlsDir := filepath.Join(s.d.Config.VolumesDir(), proj.ID, sv.ID, "tls")
				if _, _, err := docker.EnsureDBTLS(tlsDir, sv.Name); err != nil {
					emit("stderr", "tls cert gen failed: "+err.Error())
					return 1, err
				}
				emit("stdout", "generated/verified database TLS certificates")
			}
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
				emit("stderr", err.Error())
				return 1, err
			}
		} else if img == "" {
			if sv.Engine == "image" {
				img = sv.Image
				var ru, user, pass string
				if sv.RegistryID != "" {
					if reg, err := s.d.DB.GetProvider(jCtx, sv.RegistryID); err == nil {
						rc, _ := git.ResolveConfig(reg, s.d.Cipher)
						ru, user, pass = rc.BaseURL, rc.Username, rc.Secret
					}
				}
				if err := build.PullImage(jCtx, s.d.Docker, img, ru, user, pass, emit); err != nil {
					emit("stderr", err.Error())
					return 1, err
				}
			} else {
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
				sha, err := git.Clone(bCtx, s.d.DB, s.d.Cipher, sv.ProviderID, sp.RepoURL, sp.Branch, bDir, emit)
				if err != nil {
					emit("stderr", err.Error())
					return 1, err
				}
				job.CommitSHA = sha
				short := job.ID[:8]
				if len(sha) >= 8 {
					short = sha[:8]
				}
				img = fmt.Sprintf("lightr/%s:%s", sv.ID, short)
				logW := build.WrapEmit(emit)
				det, _ := build.Detect(bDir, sp.Context, logW)
				eng := sv.Engine
				if eng == "auto" {
					eng = det.Engine
				}
				bldr, err := build.Lookup(eng)
				if err != nil {
					return 1, err
				}
				appDir := bDir
				if det.RootDir != "" && det.RootDir != "." {
					appDir = filepath.Join(bDir, det.RootDir)
				}
				res, err := bldr.Build(bCtx, build.Request{
					ServiceID: sv.ID, RepoDir: bDir, AppDir: appDir, ImageTag: img,
					Dockerfile: sp.Dockerfile, PublishDir: sp.PublishDir,
					BuildCmd: sp.BuildCmd, StartCmd: sp.StartCmd, NoCache: noCache,
					MemoryMB: lim.MemoryMB, CPUs: lim.CPUs, Env: buildMap,
				}, logW)
				if err != nil {
					emit("stderr", err.Error())
					return 1, err
				}
				img = res.ImageTag
			}
		}
		job.ImageTag = img

		envPort := 8080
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
		envList := make([]string, 0, len(envMap))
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
		labels := map[string]string{"lightr.project_id": proj.ID, "lightr.service_id": sv.ID}
		for k, v := range sp.Labels {
			labels[k] = v
		}
		var customCmd []string
		if strings.TrimSpace(sp.CustomCmd) != "" {
			customCmd = strings.Fields(sp.CustomCmd)
		}
		replicas := sp.Replicas
		if replicas < 1 {
			replicas = 1
		}
		oldReps := core.ParseReplicas(sv.ReplicasJSON)
		oldCID := sv.ContainerID

		newReps := make([]core.Replica, 0, replicas)
		for i := range replicas {
			sfx, _ := crypto.NewID()
			// Zero-downtime cutover: boot and healthcheck WITHOUT the live internal alias first.
			cid, err := s.d.Docker.CreateAndStart(jCtx, docker.Spec{
				Name: fmt.Sprintf("lightr_svc_%s_%d_%s", sv.ID[:6], i, sfx[:4]), Image: img,
				Network: proj.Network, ExtraNetworks: sp.ExtraNetworks, Alias: "",
				Env: envList, Cmd: customCmd, Binds: binds, InternalPort: sv.Port,
				MemoryMB: sp.MemoryMB, CPULimit: sp.CPULimit, PIDsLimit: sp.PIDsLimit, ShmSizeMB: sp.ShmSizeMB,
				RestartPolicy: sp.RestartPolicy, Labels: labels,
			})
			if err != nil {
				for _, r := range newReps {
					_ = s.d.Docker.Remove(context.Background(), r.ID)
				}
				return 1, err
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
			cip, exposed, err := s.d.Docker.BridgeIP(jCtx, cid, proj.Network)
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
		// Atomically cut over permanent internal DNS alias after healthcheck passes.
		if sv.Code != "" {
			if err := s.d.Docker.SwapAlias(jCtx, proj.Network, oldCID, newReps[0].ID, sv.Code); err != nil {
				emit("stderr", "alias swap warning: "+err.Error())
			}
		}
		_ = s.d.DB.UpdateService(jCtx, sv)
		if s.d.Caddy != nil {
			_ = s.d.Caddy.Sync(jCtx)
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

	spec := jobs.Spec{ID: opt.JobID, ServiceID: sv.ID, Kind: kind, CommitSHA: opt.CommitSHA, ImageTag: reuseImage, Redactor: s.serviceRedactor(ctx, sv.ID)}
	if s.d.Queue != nil {
		return s.d.Queue.Enqueue(ctx, spec, fn)
	}
	return s.d.Runner.Run(ctx, spec, fn)
}

func (s *Server) serviceLogs(w http.ResponseWriter, r *http.Request) {
	sv, err := s.d.DB.GetService(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	p, _ := currentPrincipal(r.Context())
	if proj, err := s.d.DB.GetProject(r.Context(), sv.ProjectID); err == nil && proj.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, proj.OrgID, "viewer") {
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
	_ = s.d.Docker.ExecWS(r.Context(), sv.ContainerID, nil, w, r)
}

func (s *Server) serviceConsole(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	var err error
	if sv.Kind != "database" {
		writeErr(w, http.StatusBadRequest, "console is only available for database services")
		return
	}
	if s.d.Docker == nil || sv.ContainerID == "" {
		writeErr(w, http.StatusBadRequest, "database has no active container")
		return
	}
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
	pw := dsp.PasswordPlain
	if dsp.Encrypted && dsp.PasswordEnc != "" {
		pw, err = s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", sv.ID))
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "decrypt credentials failed")
			return
		}
	}
	cmd, env, err := docker.DBConsoleCmd(sv.Engine, dsp.Username, dsp.DBName, pw)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	_ = s.d.Docker.ExecWSEnv(r.Context(), sv.ContainerID, cmd, env, w, r)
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
	raw, err := s.d.Docker.Stats(r.Context(), sv.ContainerID)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, json.RawMessage(raw))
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
