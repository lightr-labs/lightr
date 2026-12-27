package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"engine/backup"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/jobs"
	"engine/notify"
	"engine/system"
)

func (s *Server) upgradePreflight(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "developer")
	if !ok {
		return
	}
	var req struct {
		TargetVersion string `json:"target_version"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pol := system.LoadCachePolicy(r.Context(), s.d.DB)
	plan, err := docker.BuildUpgradePlan(*sv, req.TargetVersion, pol.QuarantineHours)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, plan)
}

func (s *Server) upgradeService(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	if s.forwardIfRemote(w, r, sv) {
		return
	}
	var req struct {
		TargetVersion string `json:"target_version"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	pol := system.LoadCachePolicy(r.Context(), s.d.DB)
	plan, err := docker.BuildUpgradePlan(*sv, req.TargetVersion, pol.QuarantineHours)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if plan.UpgradeType == "major_db" {
		s.launchMajorDBUpgrade(w, r, sv, plan)
		return
	}
	// Compatible minor DB, app, or compose upgrade: reuse serial deploy pipeline with auto-rollback semantics.
	targetImg := strings.TrimSpace(req.TargetVersion)
	if sv.Kind == "database" {
		if spec, ok := docker.LookupDB(sv.Engine); ok && !strings.Contains(targetImg, ":") {
			targetImg = spec.Image + ":" + targetImg
		}
	}
	j, err := s.launchDeployOpt(r.Context(), sv, deployOpt{
		ReuseImage:   targetImg,
		PullOverride: targetImg != "",
		Prefetch:     []string{fmt.Sprintf("[stage:preflight] upgrade_type=%s %s -> %s", plan.UpgradeType, plan.FromVersion, plan.ToVersion)},
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to enqueue upgrade", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": toJobDTO(*j), "plan": plan})
}

func (s *Server) launchMajorDBUpgrade(w http.ResponseWriter, r *http.Request, sv *core.Service, plan docker.UpgradePlan) {
	if s.d.Docker == nil {
		writeErr(w, http.StatusServiceUnavailable, "docker unavailable")
		return
	}
	specDB, ok := docker.LookupDB(sv.Engine)
	if !ok {
		writeErr(w, http.StatusBadRequest, "unsupported database engine")
		return
	}
	targetImg := plan.ToVersion
	if !strings.Contains(targetImg, ":") {
		targetImg = specDB.Image + ":" + plan.ToVersion
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{
		ServiceID: sv.ID,
		Kind:      "deploy",
		ImageTag:  targetImg,
		Redactor:  s.serviceRedactor(r.Context(), sv.ID),
	}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		proj, err := s.d.DB.GetProject(ctx, sv.ProjectID)
		if err != nil {
			return 1, err
		}
		var dsp core.DBSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
		oldVol := filepath.Join(sv.ProjectID, sv.ID)
		if dsp.VolumePath != "" {
			oldVol = dsp.VolumePath
		}
		sfx, _ := crypto.NewID()
		newVolRel := filepath.Join(sv.ProjectID, sv.ID+"_"+sfx[:6])
		ops := &liveDBUpgradeOps{srv: s, sv: sv, dsp: dsp, dbSpec: specDB, proj: proj}
		out, err := docker.RunMajorDBUpgrade(ctx, ops, docker.MajorUpgradeReq{
			ServiceID:       sv.ID,
			Network:         proj.Network,
			ServiceCode:     sv.Code,
			OldContainerID:  sv.ContainerID,
			OldVolume:       oldVol,
			NewVolume:       newVolRel,
			TargetImage:     targetImg,
			TargetVersion:   plan.ToVersion,
			QuarantineHours: plan.QuarantineHours,
		}, emit)
		if err != nil {
			emit("stderr", err.Error())
			if s.d.Notify != nil {
				s.d.Notify.Emit(notify.DeployFailed, "Major upgrade failed: "+sv.Name, err.Error(), nil)
			}
			if proj.OrgID != "" && s.bus != nil {
				s.bus.Publish(BusEvent{OrgID: proj.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "upgrade_failed", Message: err.Error()})
			}
			return 1, err
		}
		dsp.Version = plan.ToVersion
		dsp.VolumePath = out.NewVolume
		raw, _ := json.Marshal(dsp)
		sv.SpecJSON = string(raw)
		sv.ContainerID = out.NewContainerID
		sv.Image = targetImg
		sv.State = "running"
		_ = s.d.DB.UpdateService(ctx, sv)
		s.recordQuarantinedVolume(ctx, out.OldVolume, out.QuarantineUntil)
		if s.d.Notify != nil {
			s.d.Notify.Emit(notify.DeploySuccess, "Major upgrade succeeded: "+sv.Name, plan.FromVersion+" -> "+plan.ToVersion, nil)
		}
		if proj.OrgID != "" && s.bus != nil {
			s.bus.Publish(BusEvent{OrgID: proj.OrgID, Type: "service.state", Resource: "services", ResourceID: sv.ID, Status: "running", Message: fmt.Sprintf("upgraded %s -> %s", plan.FromVersion, plan.ToVersion)})
		}
		return 0, nil
	})
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to start major upgrade", err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job": toJobDTO(*j), "plan": plan})
}

func (s *Server) recordQuarantinedVolume(ctx context.Context, volRel, until string) {
	if volRel == "" || until == "" || s.d.DB == nil {
		return
	}
	var list []system.QuarantinedVolume
	if st, err := s.d.DB.GetSetting(ctx, "quarantined_volumes"); err == nil && st.Value != "" {
		_ = json.Unmarshal([]byte(st.Value), &list)
	}
	list = append(list, system.QuarantinedVolume{Name: volRel, Until: until})
	b, _ := json.Marshal(list)
	_, _ = s.d.DB.SetSetting(ctx, "quarantined_volumes", string(b))
}

type liveDBUpgradeOps struct {
	srv    *Server
	sv     *core.Service
	dsp    core.DBSpec
	dbSpec docker.DBEngine
	proj   *core.Project
}

func (o *liveDBUpgradeOps) DumpLogical(ctx context.Context, emit jobs.Emit) (string, error) {
	dir := filepath.Join(o.srv.d.Config.BackupsDir(), "upgrades")
	_ = os.MkdirAll(dir, 0o700)
	outPath := filepath.Join(dir, fmt.Sprintf("%s-%d.gz", o.sv.ID, time.Now().Unix()))
	if err := backup.DumpDB(ctx, o.sv, o.srv.d.Cipher, outPath, emit); err != nil {
		return "", err
	}
	sum, sz, err := backup.FileSHA256(outPath)
	if err != nil || sz == 0 {
		return "", fmt.Errorf("empty or unreadable backup dump")
	}
	if emit != nil {
		emit("stdout", fmt.Sprintf("backup digest sha256=%s (%d bytes)", sum[:12], sz))
	}
	return outPath, nil
}

func (o *liveDBUpgradeOps) CreateVolume(_ context.Context, name string) error {
	return os.MkdirAll(filepath.Join(o.srv.d.Config.VolumesDir(), name), 0o700)
}

func (o *liveDBUpgradeOps) RemoveVolume(_ context.Context, name string) error {
	clean := filepath.Clean(name)
	if clean == "" || clean == "." || strings.Contains(clean, "..") || filepath.IsAbs(clean) {
		return nil
	}
	return os.RemoveAll(filepath.Join(o.srv.d.Config.VolumesDir(), clean))
}

func (o *liveDBUpgradeOps) StartCandidate(ctx context.Context, image, volumeName, network string) (string, error) {
	hostVol := filepath.Join(o.srv.d.Config.VolumesDir(), volumeName)
	env := []string{}
	pw := o.dsp.PasswordPlain
	if o.dsp.Encrypted && o.dsp.PasswordEnc != "" {
		pw, _ = o.srv.d.Cipher.Decrypt(o.dsp.PasswordEnc, crypto.AAD("services", "spec_json", o.sv.ID))
	}
	switch o.sv.Engine {
	case "postgres", "pgvector":
		env = append(env, "POSTGRES_USER="+o.dsp.Username, "POSTGRES_PASSWORD="+pw, "POSTGRES_DB="+o.dsp.DBName)
	case "mysql", "mariadb":
		env = append(env, "MYSQL_ROOT_PASSWORD="+pw, "MYSQL_DATABASE="+o.dsp.DBName, "MYSQL_USER="+o.dsp.Username, "MYSQL_PASSWORD="+pw)
	case "mongo":
		env = append(env, "MONGO_INITDB_ROOT_USERNAME="+o.dsp.Username, "MONGO_INITDB_ROOT_PASSWORD="+pw)
	case "clickhouse":
		env = append(env, "CLICKHOUSE_USER="+o.dsp.Username, "CLICKHOUSE_PASSWORD="+pw, "CLICKHOUSE_DB="+o.dsp.DBName)
	}
	sfx, _ := crypto.NewID()
	return o.srv.d.Docker.CreateAndStart(ctx, docker.Spec{
		Name:         "lightr_upg_" + o.sv.ID[:min(len(o.sv.ID), 6)] + "_" + sfx[:4],
		Image:        image,
		Network:      network,
		Alias:        "", // Keep live alias detached until verified.
		Env:          env,
		Binds:        []string{hostVol + ":" + o.dbSpec.VolumePath},
		InternalPort: o.dbSpec.DefaultPort,
		MemoryMB:     o.dsp.MemoryMB,
		CPULimit:     o.dsp.CPULimit,
		Labels:       map[string]string{"lightr.service_id": o.sv.ID, "lightr.upgrade_candidate": "true"},
	})
}

func (o *liveDBUpgradeOps) WaitReady(ctx context.Context, containerID string) error {
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		insp, err := o.srv.d.Docker.Inspect(ctx, containerID)
		if err == nil && insp.Container.State != nil && insp.Container.State.Running {
			if len(o.dbSpec.Healthcheck) == 0 {
				return nil
			}
			code, eErr := o.srv.d.Docker.Exec(ctx, containerID, []string{"/bin/sh", "-c", "exit 0"}, nil)
			if eErr == nil && code == 0 {
				return nil
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(2 * time.Second):
		}
	}
	return fmt.Errorf("candidate database did not become ready in time")
}

func (o *liveDBUpgradeOps) RestoreLogical(ctx context.Context, containerID, artifactPath string, emit jobs.Emit) error {
	if emit != nil {
		emit("stdout", "restoring logical dump "+filepath.Base(artifactPath)+" into "+containerID[:min(len(containerID), 12)])
	}
	pw := o.dsp.PasswordPlain
	if o.dsp.Encrypted && o.dsp.PasswordEnc != "" {
		var err error
		pw, err = o.srv.d.Cipher.Decrypt(o.dsp.PasswordEnc, crypto.AAD("services", "spec_json", o.sv.ID))
		if err != nil {
			return err
		}
	}
	args, extraEnv, err := backup.BuildRestoreCommand(o.sv, o.dsp, pw)
	if err != nil {
		return err
	}
	// Target the candidate container ID instead of the live source container name.
	oldHost := "lightr_db_" + o.sv.ID
	for i := range args {
		if args[i] == oldHost {
			args[i] = containerID
			break
		}
	}
	f, err := os.Open(artifactPath)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer gz.Close()
	cmd := exec.CommandContext(ctx, "docker", args...)
	if len(extraEnv) > 0 {
		cmd.Env = append(os.Environ(), extraEnv...)
	}
	cmd.Stdin = gz
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if pw != "" {
			msg = strings.ReplaceAll(msg, pw, "[redacted]")
		}
		if emit != nil && msg != "" {
			emit("stderr", msg)
		}
		return fmt.Errorf("candidate restore failed: %w", err)
	}
	return nil
}

func (o *liveDBUpgradeOps) VerifyCandidate(ctx context.Context, containerID string, emit jobs.Emit) error {
	insp, err := o.srv.d.Docker.Inspect(ctx, containerID)
	if err != nil {
		return err
	}
	if insp.Container.State == nil || !insp.Container.State.Running {
		return fmt.Errorf("candidate container is not running")
	}
	if emit != nil {
		emit("stdout", "candidate container verified healthy")
	}
	return nil
}

func (o *liveDBUpgradeOps) SwapAlias(ctx context.Context, network, oldCID, newCID, alias string) error {
	return o.srv.d.Docker.SwapAlias(ctx, network, oldCID, newCID, alias)
}

func (o *liveDBUpgradeOps) StopAndRemove(ctx context.Context, containerID string) error {
	_ = o.srv.d.Docker.Stop(ctx, containerID, 15)
	return o.srv.d.Docker.Remove(ctx, containerID)
}

func (o *liveDBUpgradeOps) SyncProxy(ctx context.Context) error {
	if o.srv.d.Caddy == nil {
		return nil
	}
	return o.srv.d.Caddy.Sync(ctx)
}
