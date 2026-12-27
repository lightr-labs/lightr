package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"strings"

	"engine/core"
	"engine/crypto"
)

func (s *Server) cloneService(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	src, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "admin")
	if !ok {
		return
	}
	var req struct {
		Name          string `json:"name"`
		Environment   string `json:"environment"`
		IncludeEnvs   *bool  `json:"include_envs"`
		IncludeMounts bool   `json:"include_mounts"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	newName := strings.TrimSpace(req.Name)
	if newName == "" {
		newName = src.Name + "-clone"
	}
	newEnv := strings.TrimSpace(req.Environment)
	if newEnv == "" {
		newEnv = src.Environment
	}
	incEnvs := true
	if req.IncludeEnvs != nil {
		incEnvs = *req.IncludeEnvs
	}

	newID, err := crypto.NewID()
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to allocate service id", err)
		return
	}
	specJSON := src.SpecJSON
	var freshHook string
	switch src.Kind {
	case "app":
		var sp core.AppSpec
		if err := json.Unmarshal([]byte(specJSON), &sp); err != nil {
			safeErr(w, http.StatusInternalServerError, "invalid source app spec", err)
			return
		}
		sp.PreviewEnabled = false
		sp.PreviewTemplate = ""
		raw, err := crypto.NewToken()
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to generate hook token", err)
			return
		}
		freshHook = raw
		sp.HookHash = crypto.HashToken(raw)
		b, err := json.Marshal(sp)
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to encode app spec", err)
			return
		}
		specJSON = string(b)
	case "database":
		var dsp core.DBSpec
		if err := json.Unmarshal([]byte(specJSON), &dsp); err != nil {
			safeErr(w, http.StatusInternalServerError, "invalid source database spec", err)
			return
		}
		if dsp.Encrypted && dsp.PasswordEnc != "" {
			if s.d.Cipher == nil {
				writeErr(w, http.StatusInternalServerError, "cipher unavailable")
				return
			}
			pt, err := s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", src.ID))
			if err != nil {
				safeErr(w, http.StatusInternalServerError, "decrypt database credentials failed", err)
				return
			}
			ct, err := s.d.Cipher.Encrypt(pt, crypto.AAD("services", "spec_json", newID))
			if err != nil {
				safeErr(w, http.StatusInternalServerError, "re-encrypt database credentials failed", err)
				return
			}
			dsp.PasswordEnc = ct
		}
		b, err := json.Marshal(dsp)
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to encode database spec", err)
			return
		}
		specJSON = string(b)
	}

	var srcEnvs []core.Env
	if incEnvs {
		var err error
		srcEnvs, err = s.d.DB.ListEnvs(ctx, src.ID)
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to read source envs", err)
			return
		}
	}
	var srcMounts []core.Mount
	if req.IncludeMounts {
		var err error
		srcMounts, err = s.d.DB.ListMounts(ctx, src.ID)
		if err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to read source mounts", err)
			return
		}
	}
	srcProj, err := s.d.DB.GetProject(ctx, src.ProjectID)
	if err != nil {
		delResp(w, err)
		return
	}

	newCode, err := s.d.DB.AllocateServiceCode(ctx, newName)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to allocate service code", err)
		return
	}

	now := core.NowUTC()
	cloned := &core.Service{
		ID: newID, ProjectID: src.ProjectID, NodeID: src.NodeID, ProviderID: src.ProviderID, RegistryID: src.RegistryID,
		Kind: src.Kind, Engine: src.Engine, Name: newName, Code: newCode, Environment: newEnv, SpecJSON: specJSON,
		State: "stopped", ReplicasJSON: "[]", Port: 0, AutoPort: src.AutoPort, Image: src.Image,
		CreatedAt: now, UpdatedAt: now,
	}

	envsCloned := 0
	mountsCloned := 0
	if err := s.d.DB.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO services (id, project_id, node_id, parent_id, provider_id, registry_id, kind, engine, name, code, environment, state, container_id, container_ip, port, auto_port, image, created_at, updated_at)
			VALUES (?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, 'stopped', NULL, NULL, 0, ?, ?, ?, ?)`,
			cloned.ID, cloned.ProjectID, cloned.NodeID, nullStr(cloned.ProviderID), nullStr(cloned.RegistryID),
			cloned.Kind, cloned.Engine, cloned.Name, cloned.Code, cloned.Environment,
			boolInt(cloned.AutoPort), nullStr(cloned.Image), now, now,
		); err != nil {
			return err
		}
		if err := core.SaveServiceChildrenConn(ctx, conn, cloned); err != nil {
			return err
		}
		if incEnvs {
			for _, e := range srcEnvs {
				eid, err := crypto.NewID()
				if err != nil {
					return err
				}
				vEnc, vPlain := e.ValueEnc, e.ValuePlain
				if e.Encrypted && e.ValueEnc != "" {
					if s.d.Cipher == nil {
						return sql.ErrConnDone
					}
					pt, dErr := s.d.Cipher.Decrypt(e.ValueEnc, crypto.AAD("envs", "value_enc", e.ID))
					if dErr != nil {
						return dErr
					}
					ct, eErr := s.d.Cipher.Encrypt(pt, crypto.AAD("envs", "value_enc", eid))
					if eErr != nil {
						return eErr
					}
					vEnc, vPlain = ct, ""
				}
				if _, err := conn.ExecContext(ctx, `
					INSERT INTO envs (id, org_id, project_id, service_id, environment, key, value_enc, value_plain, encrypted, build_arg, created_at, updated_at)
					VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					eid, nullStr(srcProj.OrgID), cloned.ProjectID, cloned.ID, newEnv, e.Key, nullStr(vEnc), nullStr(vPlain),
					boolInt(e.Encrypted), boolInt(e.BuildArg), now, now,
				); err != nil {
					return err
				}
				envsCloned++
			}
		}
		if req.IncludeMounts {
			for _, m := range srcMounts {
				if m.Kind != "file" {
					continue
				}
				mid, err := crypto.NewID()
				if err != nil {
					return err
				}
				cEnc, cPlain := m.ContentEnc, m.ContentPlain
				if m.Encrypted && m.ContentEnc != "" {
					if s.d.Cipher == nil {
						return sql.ErrConnDone
					}
					pt, dErr := s.d.Cipher.Decrypt(m.ContentEnc, crypto.AAD("mounts", "content_enc", m.ID))
					if dErr != nil {
						return dErr
					}
					ct, eErr := s.d.Cipher.Encrypt(pt, crypto.AAD("mounts", "content_enc", mid))
					if eErr != nil {
						return eErr
					}
					cEnc, cPlain = ct, ""
				}
				if _, err := conn.ExecContext(ctx, `
					INSERT INTO mounts (id, service_id, kind, host_path, target_path, readonly, content_enc, content_plain, encrypted, mode, created_at, updated_at)
					VALUES (?, ?, ?, NULL, ?, ?, ?, ?, ?, ?, ?, ?)`,
					mid, cloned.ID, m.Kind, m.TargetPath, boolInt(m.Readonly),
					nullStr(cEnc), nullStr(cPlain), boolInt(m.Encrypted), m.Mode, now, now,
				); err != nil {
					return err
				}
				mountsCloned++
			}
		}
		return nil
	}); err != nil {
		safeErr(w, http.StatusInternalServerError, "clone failed", err)
		return
	}

	resp := map[string]any{"service": toServiceDTO(*cloned), "envs_cloned": envsCloned, "mounts_cloned": mountsCloned}
	if freshHook != "" {
		resp["hook_token"] = freshHook
	}
	writeJSON(w, http.StatusCreated, resp)
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
