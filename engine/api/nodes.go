package api

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"engine/cluster"
	"engine/core"
	"engine/crypto"
	"engine/jobs"
)

func (s *Server) listNodes(w http.ResponseWriter, r *http.Request) {
	nodes, err := s.d.DB.ListNodes(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	type nodeView struct {
		core.Node
		ServiceCount int `json:"service_count"`
	}
	out := make([]nodeView, 0, len(nodes))
	for _, n := range nodes {
		cnt, _ := s.d.DB.CountServicesOnNode(r.Context(), n.ID)
		out = append(out, nodeView{Node: n, ServiceCount: cnt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": out})
}

func (s *Server) createNode(w http.ResponseWriter, r *http.Request) {
	if !s.checkClusterGate(w, r) {
		return
	}
	var req struct {
		Name     string `json:"name"`
		Hostname string `json:"hostname"`
		Token    string `json:"token"`
	}
	if err := readJSON(w, r, &req); err != nil || strings.TrimSpace(req.Name) == "" || strings.TrimSpace(req.Hostname) == "" || strings.TrimSpace(req.Token) == "" {
		writeErr(w, http.StatusBadRequest, "name, hostname, and token are required")
		return
	}
	id, _ := crypto.NewID()
	enc, err := s.d.Cipher.Encrypt(strings.TrimSpace(req.Token), crypto.AAD("nodes", "token_enc", id))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	n := &core.Node{
		ID: id, Name: strings.TrimSpace(req.Name), Hostname: strings.TrimSpace(req.Hostname),
		Local: false, TokenEnc: enc, Status: "offline",
	}
	px := s.d.Cluster
	if px == nil {
		px = cluster.NewProxy(s.d.Cipher)
	}
	resp, err := px.GetJSON(r.Context(), n, "/v1/system/info")
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeErr(w, http.StatusBadGateway, "failed to reach remote worker node")
		return
	}
	var info struct {
		Version string `json:"version"`
		OSInfo  string `json:"os_info"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&info)
	_ = resp.Body.Close()
	n.Status, n.Version, n.OSInfo, n.LastSeenAt = "online", info.Version, info.OSInfo, core.NowUTC()

	if err := s.d.DB.CreateNode(r.Context(), n); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	if s.bus != nil {
		s.bus.PublishAll(BusEvent{Type: "node.status", Resource: "nodes", ResourceID: n.ID, Status: n.Status, Message: "node attached: " + n.Name})
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) testNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.d.DB.GetNode(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if n.Local {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "local": true})
		return
	}
	px := s.d.Cluster
	if px == nil {
		px = cluster.NewProxy(s.d.Cipher)
	}
	resp, err := px.GetJSON(r.Context(), n, "/v1/system/info")
	if err != nil || resp.StatusCode >= 300 {
		if resp != nil {
			_ = resp.Body.Close()
		}
		writeErr(w, http.StatusBadGateway, "worker unreachable")
		return
	}
	defer resp.Body.Close()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": body})
}

func (s *Server) doctorNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.d.DB.GetNode(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if n.Local {
		s.systemDoctor(w, r)
		return
	}
	px := s.d.Cluster
	if px == nil {
		px = cluster.NewProxy(s.d.Cipher)
	}
	if err := px.Forward(w, r, n, "/v1/system/doctor"); err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
	}
}

func (s *Server) deleteNode(w http.ResponseWriter, r *http.Request) {
	n, err := s.d.DB.GetNode(r.Context(), r.PathValue("id"))
	if err != nil {
		delResp(w, err)
		return
	}
	if n.Local {
		writeErr(w, http.StatusConflict, "cannot delete local host node")
		return
	}
	cnt, _ := s.d.DB.CountServicesOnNode(r.Context(), n.ID)
	if cnt > 0 {
		writeErr(w, http.StatusConflict, "cannot delete node with assigned services")
		return
	}
	err = s.d.DB.DeleteNode(r.Context(), n.ID)
	if err == nil && s.bus != nil {
		s.bus.PublishAll(BusEvent{Type: "node.status", Resource: "nodes", ResourceID: n.ID, Status: "deleted", Message: "node removed: " + n.Name})
	}
	delResp(w, err)
}

func (s *Server) joinCommand(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"command": "sudo LIGHTR_MODE=worker LIGHTR_HOST=<worker-hostname> LIGHTR_EMAIL=<acme-email> bash lightr-linux-amd64.run",
	})
}

func (s *Server) provisionNode(w http.ResponseWriter, r *http.Request) {
	if !s.checkClusterGate(w, r) {
		return
	}
	var req struct {
		Name     string `json:"name"`
		Hostname string `json:"hostname"`
		Host     string `json:"host"`
		Port     int    `json:"port"`
		User     string `json:"user"`
		Password string `json:"password"`
		SSHKey   string `json:"ssh_key"`
		Email    string `json:"email"`
	}
	if err := readJSON(w, r, &req); err != nil || req.Host == "" || req.Hostname == "" || req.Name == "" {
		writeErr(w, http.StatusBadRequest, "name, hostname, and host are required")
		return
	}
	j, err := s.d.Runner.Run(r.Context(), jobs.Spec{Kind: "install"}, func(ctx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		tok, err := cluster.Provision(ctx, cluster.ProvisionReq{
			Host: req.Host, Port: req.Port, User: req.User, Password: req.Password,
			SSHKey: req.SSHKey, Hostname: req.Hostname, Email: req.Email,
		}, emit)
		if err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		id, _ := crypto.NewID()
		enc, err := s.d.Cipher.Encrypt(tok, crypto.AAD("nodes", "token_enc", id))
		if err != nil {
			return 1, err
		}
		n := &core.Node{ID: id, Name: req.Name, Hostname: req.Hostname, TokenEnc: enc, Status: "online", LastSeenAt: core.NowUTC()}
		if err := s.d.DB.CreateNode(ctx, n); err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		emit("stdout", "Worker node registered: "+n.Name)
		return 0, nil
	})
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, j)
}
