package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

const (
	maxAvatarBytes = 2 * 1024 * 1024
	wsTicketTTL    = 60 * time.Second
	maxWSTickets   = 512
)

type wsTicket struct {
	principal principal
	kind      string // exec | console | node
	targetID  string
	expiresAt time.Time
}

type wsTicketStore struct {
	mu      sync.Mutex
	tickets map[string]wsTicket
}

func newWSTicketStore() *wsTicketStore {
	return &wsTicketStore{tickets: make(map[string]wsTicket)}
}

func (ts *wsTicketStore) issue(p principal, kind, targetID string) (string, error) {
	tok, err := crypto.NewToken()
	if err != nil {
		return "", err
	}
	now := time.Now().UTC()
	ts.mu.Lock()
	defer ts.mu.Unlock()
	for k, v := range ts.tickets {
		if now.After(v.expiresAt) {
			delete(ts.tickets, k)
		}
	}
	if len(ts.tickets) >= maxWSTickets {
		return "", errors.New("too many active terminal tickets")
	}
	ts.tickets[tok] = wsTicket{
		principal: p,
		kind:      kind,
		targetID:  targetID,
		expiresAt: now.Add(wsTicketTTL),
	}
	return tok, nil
}

func (ts *wsTicketStore) consume(tok, kind, targetID string) (principal, bool) {
	if tok == "" {
		return principal{}, false
	}
	ts.mu.Lock()
	defer ts.mu.Unlock()
	tk, ok := ts.tickets[tok]
	if !ok {
		return principal{}, false
	}
	delete(ts.tickets, tok)
	if time.Now().UTC().After(tk.expiresAt) {
		return principal{}, false
	}
	if tk.kind != kind || tk.targetID != targetID {
		return principal{}, false
	}
	return tk.principal, true
}

func (s *Server) issueWSTicket(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok {
		writeErr(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req struct {
		Kind      string `json:"kind"`       // exec | console | node
		ServiceID string `json:"service_id"` // required for exec/console
		NodeID    string `json:"node_id"`    // required for node
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	var targetID string
	switch kind {
	case "exec", "console":
		targetID = strings.TrimSpace(req.ServiceID)
		if targetID == "" {
			writeErr(w, http.StatusBadRequest, "service_id is required")
			return
		}
		sv, ok := s.requireServiceAccess(w, r, targetID, "admin")
		if !ok {
			return
		}
		if kind == "console" && sv.Kind != "database" {
			writeErr(w, http.StatusBadRequest, "console is only available for database services")
			return
		}
	case "node":
		targetID = strings.TrimSpace(req.NodeID)
		if targetID == "" {
			targetID = core.LocalNodeID
		}
		if !s.isPlatformOwner(p) {
			writeErr(w, http.StatusForbidden, "owner role required for host terminal")
			return
		}
	default:
		writeErr(w, http.StatusBadRequest, "kind must be exec, console, or node")
		return
	}
	tok, err := s.wsTickets.issue(p, kind, targetID)
	if err != nil {
		writeErr(w, http.StatusTooManyRequests, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ticket":     tok,
		"expires_in": int(wsTicketTTL.Seconds()),
		"kind":       kind,
		"target_id":  targetID,
	})
}

func (s *Server) wsAuth(kind string, targetParam string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if tok := strings.TrimSpace(r.URL.Query().Get("ticket")); tok != "" {
			targetID := strings.TrimSpace(r.PathValue(targetParam))
			if targetID == "" && kind == "node" {
				targetID = core.LocalNodeID
			}
			p, ok := s.wsTickets.consume(tok, kind, targetID)
			if !ok {
				writeErr(w, http.StatusUnauthorized, "invalid or expired terminal ticket")
				return
			}
			if p.userID != "" {
				setAuditUser(r.Context(), p.userID)
			}
			if p.keyID != "" {
				setAuditKey(r.Context(), p.keyID)
			}
			if p.orgID != "" {
				setAuditOrg(r.Context(), p.orgID)
			}
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), principalKey, p)))
			return
		}
		s.auth(next)(w, r)
	}
}

func (s *Server) mediaDir() string {
	base := "/var/lib/lightr"
	if s.d.Config != nil && strings.TrimSpace(s.d.Config.DataDir) != "" {
		base = s.d.Config.DataDir
	}
	return filepath.Join(base, "media")
}

func detectImageExt(data []byte) (ext, mime string, ok bool) {
	if len(data) < 12 {
		return "", "", false
	}
	switch {
	case bytes.HasPrefix(data, []byte("\x89PNG\r\n\x1a\n")):
		return ".png", "image/png", true
	case bytes.HasPrefix(data, []byte{0xFF, 0xD8, 0xFF}):
		return ".jpg", "image/jpeg", true
	case bytes.HasPrefix(data, []byte("GIF87a")) || bytes.HasPrefix(data, []byte("GIF89a")):
		return ".gif", "image/gif", true
	case bytes.HasPrefix(data, []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return ".webp", "image/webp", true
	default:
		return "", "", false
	}
}

func validateMediaURL(raw string) (string, error) {
	val := strings.TrimSpace(raw)
	if val == "" {
		return "", nil
	}
	if len(val) > 1024 {
		return "", errors.New("image URL is too long")
	}
	if strings.HasPrefix(val, "/v1/media/") {
		return val, nil
	}
	u, err := url.Parse(val)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return "", errors.New("image URL must use http://, https://, or an uploaded /v1/media/ path")
	}
	return u.String(), nil
}

func (s *Server) saveMediaFile(kind, id string, r *http.Request) (string, error) {
	r.Body = http.MaxBytesReader(nil, r.Body, maxAvatarBytes+64*1024)
	var data []byte
	ct := strings.ToLower(r.Header.Get("Content-Type"))
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err := r.ParseMultipartForm(maxAvatarBytes + 64*1024); err != nil {
			return "", errors.New("upload exceeds 2 MiB limit or invalid form data")
		}
		f, _, err := r.FormFile("file")
		if err != nil {
			return "", errors.New("missing file field")
		}
		defer f.Close()
		var rErr error
		data, rErr = io.ReadAll(io.LimitReader(f, maxAvatarBytes+1))
		if rErr != nil {
			return "", rErr
		}
	} else {
		var rErr error
		data, rErr = io.ReadAll(io.LimitReader(r.Body, maxAvatarBytes+1))
		if rErr != nil {
			return "", rErr
		}
	}
	if len(data) == 0 {
		return "", errors.New("empty image upload")
	}
	if len(data) > maxAvatarBytes {
		return "", errors.New("image exceeds 2 MiB limit")
	}
	ext, _, ok := detectImageExt(data)
	if !ok {
		return "", errors.New("only PNG, JPEG, GIF, and WebP images are allowed")
	}
	dir := filepath.Join(s.mediaDir(), kind)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	// Remove previous variants for this ID.
	for _, oldExt := range []string{".png", ".jpg", ".gif", ".webp"} {
		_ = os.Remove(filepath.Join(dir, id+oldExt))
	}
	if err := os.WriteFile(filepath.Join(dir, id+ext), data, 0o600); err != nil {
		return "", err
	}
	return "/v1/media/" + kind + "/" + id + "?v=" + crypto.HashToken(string(data))[:8], nil
}

func (s *Server) deleteMediaFiles(kind, id string) {
	dir := filepath.Join(s.mediaDir(), kind)
	for _, ext := range []string{".png", ".jpg", ".gif", ".webp"} {
		_ = os.Remove(filepath.Join(dir, id+ext))
	}
}

func (s *Server) serveMedia(w http.ResponseWriter, r *http.Request) {
	kind := r.PathValue("kind")
	if kind != "users" && kind != "orgs" {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	id := strings.TrimSpace(r.PathValue("id"))
	if !isSafeHexID(id) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	dir := filepath.Join(s.mediaDir(), kind)
	for _, pair := range []struct{ ext, mime string }{
		{".png", "image/png"},
		{".jpg", "image/jpeg"},
		{".gif", "image/gif"},
		{".webp", "image/webp"},
	} {
		fp := filepath.Join(dir, id+pair.ext)
		if data, err := os.ReadFile(fp); err == nil {
			w.Header().Set("Content-Type", pair.mime)
			w.Header().Set("X-Content-Type-Options", "nosniff")
			w.Header().Set("Cache-Control", "public, max-age=3600")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
			return
		}
	}
	writeErr(w, http.StatusNotFound, "not found")
}

func isSafeHexID(id string) bool {
	if len(id) < 4 || len(id) > 64 {
		return false
	}
	for _, ch := range id {
		if !((ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F') || ch == '-' || ch == '_') {
			return false
		}
	}
	return true
}

func (s *Server) updateMe(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	var req struct {
		Name      *string `json:"name"`
		AvatarURL *string `json:"avatar_url"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	if req.Name != nil && strings.TrimSpace(*req.Name) != "" {
		u.Name = strings.TrimSpace(*req.Name)
	}
	if req.AvatarURL != nil {
		cleaned, err := validateMediaURL(*req.AvatarURL)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if cleaned == "" {
			s.deleteMediaFiles("users", u.ID)
		}
		u.AvatarURL = cleaned
	}
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) uploadMyAvatar(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	mediaURL, err := s.saveMediaFile("users", u.ID, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	u.AvatarURL = mediaURL
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) deleteMyAvatar(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || p.userID == "" {
		writeErr(w, http.StatusBadRequest, "user session required")
		return
	}
	u, err := s.d.DB.GetUser(r.Context(), p.userID)
	if err != nil {
		delResp(w, err)
		return
	}
	s.deleteMediaFiles("users", u.ID)
	u.AvatarURL = ""
	if err := s.d.DB.UpdateUser(r.Context(), u); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) uploadOrgLogo(w http.ResponseWriter, r *http.Request) {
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
	mediaURL, err := s.saveMediaFile("orgs", o.ID, r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	o.LogoURL = mediaURL
	if err := s.d.DB.UpdateOrg(r.Context(), o); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) deleteOrgLogo(w http.ResponseWriter, r *http.Request) {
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
	s.deleteMediaFiles("orgs", o.ID)
	o.LogoURL = ""
	if err := s.d.DB.UpdateOrg(r.Context(), o); err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func (s *Server) listDatabaseVersions(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"engines": docker.ListDBEnginesLive(r.Context())})
}

func (s *Server) buildDBConnection(ctx context.Context, sv *core.Service, includeSecret bool) (*DBConnectionDTO, core.DBSpec, docker.DBConnectionStrings) {
	var dsp core.DBSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
	def, _ := docker.LookupDB(sv.Engine)
	port := sv.Port
	if port <= 0 {
		port = def.DefaultPort
	}
	user := strings.TrimSpace(dsp.Username)
	dbName := strings.TrimSpace(dsp.DBName)
	isPG := strings.EqualFold(sv.Engine, "postgres") || strings.EqualFold(sv.Engine, "pgvector")
	pw := ""
	if includeSecret {
		if dsp.PasswordEnc != "" && s.d.Cipher != nil {
			if dec, err := s.d.Cipher.Decrypt(dsp.PasswordEnc, crypto.AAD("services", "spec_json", sv.ID)); err == nil && dec != "" {
				pw = dec
			}
		}
		if pw == "" {
			pw = dsp.PasswordPlain
		}
	}
	// Inspect container env vars when SQLite fields are missing or when PostgreSQL/pgvector
	// has a legacy/drifted "root" username so URI, query, and console match the live container.
	pgRootDrift := isPG && strings.EqualFold(user, "root")
	if s.d.Docker != nil && sv.ContainerID != "" && (user == "" || pgRootDrift || dbName == "" || (includeSecret && pw == "")) {
		if insp, err := s.d.Docker.Inspect(ctx, sv.ContainerID); err == nil && insp.Container.Config != nil {
			eu, ep, ed := docker.ExtractDBCredsFromEnv(sv.Engine, insp.Container.Config.Env)
			if user == "" || pgRootDrift {
				if eu != "" {
					user = eu
				}
			}
			if dbName == "" && ed != "" {
				dbName = ed
			}
			if includeSecret && pw == "" && ep != "" {
				pw = ep
			}
		}
	}
	user, dbName = docker.NormalizeDBCreds(sv.Engine, user, dbName)
	ver := dsp.Version
	if ver == "" {
		ver = def.DefaultVer
	}
	extDomain := ""
	if doms, err := s.d.DB.ListDomains(ctx, sv.ID); err == nil {
		var previewFallback string
		for _, d := range doms {
			h := strings.TrimSpace(d.Hostname)
			if h == "" || net.ParseIP(h) != nil {
				continue
			}
			if d.Kind != "preview" {
				extDomain = h
				break
			}
			if previewFallback == "" {
				previewFallback = h
			}
		}
		if extDomain == "" {
			extDomain = previewFallback
		}
	}
	extEnabled := dsp.ExposeExternal
	extPort := 0
	effectiveTLS := false
	if extEnabled {
		extPort = docker.DBExternalPort(sv.Engine)
		// Postgres/pgvector supports both TLS SNI and plaintext StartupMessage on :5432;
		// keep URIs clean without forced ?sslmode=require. Redis/Valkey/Mongo/ClickHouse use TLS SNI.
		fam := strings.ToLower(strings.TrimSpace(sv.Engine))
		effectiveTLS = fam == "redis" || fam == "valkey" || fam == "mongo" || fam == "clickhouse"
	}
	cs := docker.BuildDBConnections(
		sv.Engine, user, pw, sv.Code, port, dbName,
		false, extEnabled && extDomain != "", extPort,
		extDomain, "",
	)
	internalPort := port
	if def.NativePort > 0 && def.HTTPPort > 0 {
		internalPort = def.NativePort
	}
	dto := &DBConnectionDTO{
		Engine:          sv.Engine,
		Version:         ver,
		InternalHost:    sv.Code,
		InternalPort:    internalPort,
		Database:        dbName,
		Username:        user,
		InternalURI:     cs.InternalURL,
		InternalHTTPURI: cs.InternalHTTPURL,
		ExternalEnabled: extEnabled,
		ExternalHost:    cs.ExternalHost,
		ExternalIP:      "",
		ExternalDomain:  cs.ExternalDomain,
		ExternalPort:    extPort,
		ExternalURI:     cs.ExternalURL,
		ExternalIPURI:   "",
		ExternalHTTPURI: cs.ExternalHTTPURL,
		TLSEnabled:      effectiveTLS,
	}
	if includeSecret && pw != "" {
		dto.Password = pw
	}
	return dto, dsp, cs
}

func (s *Server) serviceConnection(w http.ResponseWriter, r *http.Request) {
	sv, ok := s.requireServiceAccess(w, r, r.PathValue("id"), "viewer")
	if !ok {
		return
	}
	p, _ := currentPrincipal(r.Context())
	netName := docker.OrgNetwork(sv.OrgID)
	if sv.Kind != "database" {
		writeJSON(w, http.StatusOK, map[string]any{
			"service_id": sv.ID,
			"host":       sv.Code,
			"port":       sv.Port,
			"network":    netName,
			"image":      sv.Image,
		})
		return
	}
	canReveal := roleRank(p.role) >= roleRank("admin")
	if sv.OrgID != "" {
		canReveal = s.hasOrgAccess(r.Context(), p, sv.OrgID, "admin")
	}
	conn, dsp, cs := s.buildDBConnection(r.Context(), sv, canReveal)
	if canReveal && conn.Password != "" && sv.OrgID != "" {
		s.writeRevealAudit(r.Context(), r, sv.OrgID, "service.connection", sv.ID)
	}
	resp := map[string]any{
		"service_id":       sv.ID,
		"engine":           conn.Engine,
		"version":          conn.Version,
		"host":             conn.InternalHost,
		"internal_host":    conn.InternalHost,
		"port":             conn.InternalPort,
		"internal_port":    conn.InternalPort,
		"external_enabled": conn.ExternalEnabled,
		"external_host":    conn.ExternalHost,
		"external_ip":      conn.ExternalIP,
		"external_domain":  conn.ExternalDomain,
		"db_name":          conn.Database,
		"database":         conn.Database,
		"username":         conn.Username,
		"tls_enabled":      conn.TLSEnabled,
		"expose_external":  conn.ExternalEnabled,
		"external_port":    conn.ExternalPort,
		"has_password":     dsp.PasswordEnc != "" || dsp.PasswordPlain != "" || conn.Password != "",
		"volume_path":      dsp.VolumePath,
		"network":          netName,
		"connection_url":   conn.InternalURI,
		"internal_url":     conn.InternalURI,
		"internal_uri":     conn.InternalURI,
	}
	if conn.InternalHTTPURI != "" {
		resp["internal_http_url"] = conn.InternalHTTPURI
		resp["internal_http_uri"] = conn.InternalHTTPURI
	}
	if conn.ExternalURI != "" {
		resp["external_url"] = conn.ExternalURI
		resp["external_uri"] = conn.ExternalURI
	}
	if cs.ExternalDomainURL != "" {
		resp["external_domain_url"] = cs.ExternalDomainURL
	}
	if conn.ExternalIPURI != "" {
		resp["external_ip_url"] = conn.ExternalIPURI
		resp["external_ip_uri"] = conn.ExternalIPURI
	}
	if conn.ExternalHTTPURI != "" {
		resp["external_http_url"] = conn.ExternalHTTPURI
		resp["external_http_uri"] = conn.ExternalHTTPURI
	}
	if canReveal && conn.Password != "" {
		resp["password"] = conn.Password
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) nodeExec(w http.ResponseWriter, r *http.Request) {
	p, ok := currentPrincipal(r.Context())
	if !ok || !s.isPlatformOwner(p) {
		writeErr(w, http.StatusForbidden, "owner role required for host terminal")
		return
	}
	nodeID := strings.TrimSpace(r.PathValue("id"))
	if nodeID != "" && nodeID != core.LocalNodeID {
		n, err := s.d.DB.GetNode(r.Context(), nodeID)
		if err != nil {
			delResp(w, err)
			return
		}
		if !n.Local {
			writeErr(w, http.StatusNotImplemented, "remote node shell requires direct node agent connection")
			return
		}
	}
	ws, err := websocket.Accept(w, r, &websocket.AcceptOptions{
		OriginPatterns: docker.WSOriginPatterns(s.uiOrigin(r.Context())),
	})
	if err != nil {
		return
	}
	defer ws.Close(websocket.StatusNormalClosure, "ended")

	runCtx, cancel := context.WithCancel(r.Context())
	defer cancel()

	var cmd *exec.Cmd
	if runtime.GOOS == "linux" {
		if _, err := exec.LookPath("script"); err == nil {
			cmd = exec.CommandContext(runCtx, "script", "-q", "-c", "/bin/sh -i", "/dev/null")
		} else {
			cmd = exec.CommandContext(runCtx, "/bin/sh", "-i")
		}
	} else {
		cmd = exec.CommandContext(runCtx, "/bin/sh", "-i")
	}
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	stdin, err := cmd.StdinPipe()
	if err != nil {
		_ = ws.Write(runCtx, websocket.MessageText, []byte("\r\n[shell error] "+err.Error()+"\r\n"))
		return
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = ws.Write(runCtx, websocket.MessageText, []byte("\r\n[shell error] "+err.Error()+"\r\n"))
		return
	}
	cmd.Stderr = cmd.Stdout
	if err := cmd.Start(); err != nil {
		_ = ws.Write(runCtx, websocket.MessageText, []byte("\r\n[shell start error] "+err.Error()+"\r\n"))
		return
	}
	defer func() {
		cancel()
		_ = stdin.Close()
		_ = cmd.Wait()
	}()

	go func() {
		tk := time.NewTicker(25 * time.Second)
		defer tk.Stop()
		for {
			select {
			case <-runCtx.Done():
				return
			case <-tk.C:
				_ = ws.Ping(runCtx)
			}
		}
	}()

	errCh := make(chan error, 2)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := stdout.Read(buf)
			if n > 0 {
				if wErr := ws.Write(runCtx, websocket.MessageBinary, buf[:n]); wErr != nil {
					errCh <- wErr
					return
				}
			}
			if err != nil {
				errCh <- err
				return
			}
		}
	}()
	go func() {
		for {
			msgType, data, err := ws.Read(runCtx)
			if err != nil {
				errCh <- err
				return
			}
			if msgType == websocket.MessageText {
				if _, _, ok := docker.ParseResizeMessage(data); ok {
					continue
				}
			}
			if _, wErr := stdin.Write(data); wErr != nil {
				errCh <- wErr
				return
			}
		}
	}()
	<-errCh
}
