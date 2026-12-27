package api

import (
	"bufio"
	"context"
	"errors"
	"net/http"
	"strings"

	"engine/build"
	"engine/core"
	"engine/crypto"
)

type envView struct {
	ID          string `json:"id"`
	OrgID       string `json:"org_id,omitempty"`
	ServiceID   string `json:"service_id,omitempty"`
	Environment string `json:"environment,omitempty"`
	Key         string `json:"key"`
	Value       string `json:"value"`
	Encrypted   bool   `json:"encrypted"`
	BuildArg    bool   `json:"build_arg"`
	CreatedAt   string `json:"created_at"`
	UpdatedAt   string `json:"updated_at"`
}

func toEnvView(e core.Env) envView {
	v := e.ValuePlain
	if e.Encrypted {
		v = "••••••••"
	}
	return envView{
		ID: e.ID, OrgID: e.OrgID, ServiceID: e.ServiceID, Environment: e.Environment,
		Key: e.Key, Value: v, Encrypted: e.Encrypted, BuildArg: e.BuildArg,
		CreatedAt: e.CreatedAt, UpdatedAt: e.UpdatedAt,
	}
}

func (s *Server) decryptEnv(e core.Env) (string, error) {
	if e.Encrypted && e.ValueEnc != "" {
		return s.d.Cipher.Decrypt(e.ValueEnc, crypto.AAD("envs", "value_enc", e.ID))
	}
	return e.ValuePlain, nil
}

func (s *Server) resolveEnvs(ctx context.Context, serviceID string) (runtime, buildArgs map[string]string, err error) {
	sv, err := s.d.DB.GetService(ctx, serviceID)
	if err != nil {
		return nil, nil, err
	}
	items, err := s.d.DB.ListEnvs(ctx, serviceID)
	if err != nil {
		return nil, nil, err
	}
	rawSvc := make(map[string]string, len(items))
	buildKeys := make(map[string]bool)
	for _, e := range items {
		val, dErr := s.decryptEnv(e)
		if dErr != nil {
			return nil, nil, dErr
		}
		rawSvc[e.Key] = val
		if e.BuildArg {
			buildKeys[e.Key] = true
		}
	}
	// Load org-scoped shared variables for this service's environment.
	sharedItems, err := s.d.DB.ListOrgEnvs(ctx, sv.OrgID, sv.Environment)
	if err != nil {
		return nil, nil, err
	}
	rawShared := make(map[string]string, len(sharedItems))
	for _, e := range sharedItems {
		val, dErr := s.decryptEnv(e)
		if dErr != nil {
			return nil, nil, dErr
		}
		rawShared[e.Key] = val
	}
	// Build sibling map using permanent internal DNS codes (never raw container IPs).
	sibs := make(map[string]core.Sibling)
	if list, err := s.d.DB.ListServices(ctx, sv.OrgID, ""); err == nil {
		for _, other := range list {
			host := other.Code
			if host == "" {
				host = other.Name
			}
			entry := core.Sibling{Name: other.Name, Host: host, Port: other.Port}
			sibs[strings.ToLower(other.Name)] = entry
			if other.Code != "" {
				sibs[strings.ToLower(other.Code)] = entry
			}
		}
	}
	runtime, err = core.Interpolate(rawSvc, rawShared, sibs)
	if err != nil {
		return nil, nil, err
	}
	buildArgs = make(map[string]string)
	for k, v := range runtime {
		if buildKeys[k] {
			buildArgs[k] = v
		}
	}
	return runtime, buildArgs, nil
}

func (s *Server) upsertOneEnv(ctx context.Context, orgID, serviceID, environment, key, value string, encrypted, buildArg bool) (*envView, error) {
	if environment == "" {
		environment = "prod"
	}
	var ex *core.Env
	var err error
	if serviceID != "" {
		ex, err = s.d.DB.GetEnvByKey(ctx, serviceID, key)
		if orgID == "" {
			if sv, sErr := s.d.DB.GetService(ctx, serviceID); sErr == nil {
				orgID = sv.OrgID
				environment = sv.Environment
			}
		}
	} else {
		ex, err = s.d.DB.GetOrgEnvByKey(ctx, orgID, environment, key)
	}
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		return nil, err
	}
	var e *core.Env
	if ex != nil {
		e = ex
	} else {
		id, _ := crypto.NewID()
		e = &core.Env{ID: id, OrgID: orgID, ServiceID: serviceID, Environment: environment, Key: key}
	}
	e.Encrypted, e.BuildArg, e.Environment = encrypted, buildArg, environment
	if encrypted {
		enc, err := s.d.Cipher.Encrypt(value, crypto.AAD("envs", "value_enc", e.ID))
		if err != nil {
			return nil, err
		}
		e.ValueEnc, e.ValuePlain = enc, ""
	} else {
		e.ValuePlain, e.ValueEnc = value, ""
	}
	if ex != nil {
		err = s.d.DB.UpdateEnv(ctx, e)
	} else {
		err = s.d.DB.CreateEnv(ctx, e)
	}
	if err != nil {
		return nil, err
	}
	v := toEnvView(*e)
	return &v, nil
}

func (s *Server) listEnvs(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	q := r.URL.Query()
	var items []core.Env
	var err error
	if svcID := q.Get("service_id"); svcID != "" {
		if _, ok := s.requireServiceAccess(w, r, svcID, "viewer"); !ok {
			return
		}
		items, err = s.d.DB.ListEnvs(r.Context(), svcID)
	} else if orgID := q.Get("org_id"); orgID != "" {
		if !s.hasOrgAccess(r.Context(), p, orgID, "viewer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
		items, err = s.d.DB.ListOrgEnvs(r.Context(), orgID, q.Get("environment"))
	} else if p.orgID != "" {
		items, err = s.d.DB.ListOrgEnvs(r.Context(), p.orgID, q.Get("environment"))
	} else {
		writeErr(w, http.StatusBadRequest, "service_id or org_id is required")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	out := make([]envView, 0, len(items))
	for _, it := range items {
		out = append(out, toEnvView(it))
	}
	pp := ParsePage(r, 100, map[string]bool{"key": true, "created_at": true, "updated_at": true}, "key")
	if pp.Query != "" {
		f := make([]envView, 0, len(out))
		for _, it := range out {
			if strings.Contains(strings.ToLower(it.Key), pp.Query) {
				f = append(f, it)
			}
		}
		out = f
	}
	sortSlice(out, pp.Order, func(a, b envView) bool {
		switch pp.Sort {
		case "created_at":
			return a.CreatedAt < b.CreatedAt
		case "updated_at":
			return a.UpdatedAt < b.UpdatedAt
		default:
			return a.Key < b.Key
		}
	})
	win, meta := SlicePage(out, pp)
	writeJSON(w, http.StatusOK, map[string]any{"envs": win, "pagination": meta})
}

func (s *Server) upsertEnv(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		OrgID       string `json:"org_id"`
		ServiceID   string `json:"service_id"`
		Environment string `json:"environment"`
		Key         string `json:"key"`
		Value       string `json:"value"`
		Encrypted   *bool  `json:"encrypted"`
		BuildArg    bool   `json:"build_arg"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Key) == "" {
		writeErr(w, http.StatusBadRequest, "key and either service_id or org_id are required")
		return
	}
	if req.ServiceID != "" {
		sv, ok := s.requireServiceAccess(w, r, req.ServiceID, "developer")
		if !ok {
			return
		}
		if req.OrgID != "" && req.OrgID != sv.OrgID {
			writeErr(w, http.StatusBadRequest, "service_id does not belong to org_id")
			return
		}
		req.OrgID = sv.OrgID
	} else {
		if req.OrgID == "" {
			req.OrgID = p.orgID
		}
		if req.OrgID == "" {
			writeErr(w, http.StatusBadRequest, "key and either service_id or org_id are required")
			return
		}
		if !s.hasOrgAccess(r.Context(), p, req.OrgID, "developer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	}
	if err := build.ValidateEnvKey(strings.TrimSpace(req.Key)); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	enc := true
	if req.Encrypted != nil {
		enc = *req.Encrypted
	}
	v, err := s.upsertOneEnv(r.Context(), req.OrgID, req.ServiceID, req.Environment, strings.TrimSpace(req.Key), req.Value, enc, req.BuildArg)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (s *Server) bulkEnvs(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	var req struct {
		OrgID       string `json:"org_id"`
		ServiceID   string `json:"service_id"`
		Environment string `json:"environment"`
		Raw         string `json:"raw"`
		Encrypted   *bool  `json:"encrypted"`
		BuildArg    bool   `json:"build_arg"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "service_id or org_id is required")
		return
	}
	if req.ServiceID != "" {
		sv, ok := s.requireServiceAccess(w, r, req.ServiceID, "developer")
		if !ok {
			return
		}
		if req.OrgID != "" && req.OrgID != sv.OrgID {
			writeErr(w, http.StatusBadRequest, "service_id does not belong to org_id")
			return
		}
		req.OrgID = sv.OrgID
	} else {
		if req.OrgID == "" {
			req.OrgID = p.orgID
		}
		if req.OrgID == "" {
			writeErr(w, http.StatusBadRequest, "service_id or org_id is required")
			return
		}
		if !s.hasOrgAccess(r.Context(), p, req.OrgID, "developer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	}
	enc := true
	if req.Encrypted != nil {
		enc = *req.Encrypted
	}
	var out []envView
	sc := bufio.NewScanner(strings.NewReader(req.Raw))
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		line = strings.TrimPrefix(line, "export ")
		idx := strings.IndexByte(line, '=')
		if idx <= 0 {
			continue
		}
		k := strings.TrimSpace(line[:idx])
		if err := build.ValidateEnvKey(k); err != nil {
			continue
		}
		v := strings.Trim(strings.TrimSpace(line[idx+1:]), `"'`)
		if view, err := s.upsertOneEnv(r.Context(), req.OrgID, req.ServiceID, req.Environment, k, v, enc, req.BuildArg); err == nil {
			out = append(out, *view)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"envs": out})
}

func (s *Server) revealEnv(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	e, err := s.d.DB.GetEnv(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if e.ServiceID != "" {
		if _, ok := s.requireServiceAccess(w, r, e.ServiceID, "admin"); !ok {
			return
		}
	} else if e.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, e.OrgID, "admin") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	} else if !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "access denied")
		return
	}
	val, err := s.decryptEnv(*e)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "decrypt env failed", err)
		return
	}
	s.writeRevealAudit(r.Context(), r, e.OrgID, "envs", e.ID)
	writeJSON(w, http.StatusOK, map[string]any{"id": e.ID, "key": e.Key, "value": val, "encrypted": e.Encrypted})
}

func (s *Server) deleteEnv(w http.ResponseWriter, r *http.Request) {
	p, _ := currentPrincipal(r.Context())
	e, err := s.d.DB.GetEnv(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if e.ServiceID != "" {
		if _, ok := s.requireServiceAccess(w, r, e.ServiceID, "developer"); !ok {
			return
		}
	} else if e.OrgID != "" {
		if !s.hasOrgAccess(r.Context(), p, e.OrgID, "developer") {
			writeErr(w, http.StatusForbidden, "access denied for organization")
			return
		}
	} else if !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "access denied")
		return
	}
	delResp(w, s.d.DB.DeleteEnv(r.Context(), e.ID))
}
