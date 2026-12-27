package api

import (
	"encoding/json"
	"math"
	"net/http"
	"sort"
	"time"

	"engine/core"
)

func isPublicService(sv core.Service) bool {
	switch sv.Kind {
	case "app":
		var sp core.AppSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		return sp.PublicStatus
	case "database":
		var sp core.DBSpec
		_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
		return sp.PublicStatus
	default:
		return false
	}
}

// publicStatus exposes ONLY opted-in public_status services with zero internal infrastructure details.
func (s *Server) publicStatus(w http.ResponseWriter, r *http.Request) {
	svcs, err := s.d.DB.ListServices(r.Context(), "", "")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "status unavailable")
		return
	}
	since24 := time.Now().UTC().Add(-24 * time.Hour).Format("2006-01-02T15:04:05.000Z")
	since7d := time.Now().UTC().Add(-7 * 24 * time.Hour).Format("2006-01-02T15:04:05.000Z")

	type item struct {
		Name        string  `json:"name"`
		Status      string  `json:"status"` // up | degraded | down
		Uptime24h   float64 `json:"uptime_24h"`
		Uptime7d    float64 `json:"uptime_7d"`
		P50Latency  float64 `json:"p50_ms"`
		LastChecked string  `json:"last_checked,omitempty"`
	}
	out := make([]item, 0)
	for _, sv := range svcs {
		if !isPublicService(sv) {
			continue
		}
		m24, _ := s.d.DB.ListMetrics(r.Context(), sv.ID, since24)
		m7d, _ := s.d.DB.ListMetrics(r.Context(), sv.ID, since7d)
		u24 := calcUptime(m24)
		u7d := calcUptime(m7d)
		status := "up"
		if sv.State != "running" || (len(m24) > 0 && !m24[len(m24)-1].Healthy) {
			status = "down"
		} else if u24 < 99.0 {
			status = "degraded"
		}
		var last string
		var lats []float64
		for _, m := range m24 {
			if m.LatencyMS > 0 {
				lats = append(lats, m.LatencyMS)
			}
			last = m.RecordedAt
		}
		out = append(out, item{
			Name:        sv.Name,
			Status:      status,
			Uptime24h:   u24,
			Uptime7d:    u7d,
			P50Latency:  calcP50(lats),
			LastChecked: last,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"services": out, "checked_at": core.NowUTC()})
}

func calcUptime(rows []core.Metric) float64 {
	if len(rows) == 0 {
		return 100.0
	}
	ok := 0
	for _, m := range rows {
		if m.Healthy {
			ok++
		}
	}
	return math.Round((float64(ok)*10000.0)/float64(len(rows))) / 100.0
}

func calcP50(lats []float64) float64 {
	if len(lats) == 0 {
		return 0
	}
	sort.Float64s(lats)
	idx := len(lats) / 2
	if len(lats)%2 == 0 {
		idx--
	}
	return lats[idx]
}

// openAPISpec serves a complete self-hosted OpenAPI 3.1 document matching all implemented lightr routes,
// live streams, WebSockets, pagination parameters, and strict DTO schemas.
func (s *Server) openAPISpec(w http.ResponseWriter, _ *http.Request) {
	spec := map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":   "lightr API",
			"version": s.d.Version,
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"bearerAuth":    map[string]any{"type": "http", "scheme": "bearer"},
				"sessionCookie": map[string]any{"type": "apiKey", "in": "cookie", "name": sessionCookieName},
				"bridgeSecret":  map[string]any{"type": "apiKey", "in": "header", "name": "X-Lightr-Bridge-Secret"},
			},
			"parameters": map[string]any{
				"page":   map[string]any{"name": "page", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1}},
				"limit":  map[string]any{"name": "limit", "in": "query", "schema": map[string]any{"type": "integer", "minimum": 1, "maximum": 200}},
				"sort":   map[string]any{"name": "sort", "in": "query", "schema": map[string]any{"type": "string"}},
				"order":  map[string]any{"name": "order", "in": "query", "schema": map[string]any{"type": "string", "enum": []string{"asc", "desc"}}},
				"q":      map[string]any{"name": "q", "in": "query", "schema": map[string]any{"type": "string"}},
				"status": map[string]any{"name": "status", "in": "query", "schema": map[string]any{"type": "string"}},
			},
			"schemas": map[string]any{
				"Pagination": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"total":    map[string]any{"type": "integer"},
						"page":     map[string]any{"type": "integer"},
						"limit":    map[string]any{"type": "integer"},
						"has_more": map[string]any{"type": "boolean"},
						"sort":     map[string]any{"type": "string"},
						"order":    map[string]any{"type": "string"},
					},
				},
				"ServiceDTO": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "string"}, "project_id": map[string]any{"type": "string"},
						"node_id": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"},
						"engine": map[string]any{"type": "string"}, "name": map[string]any{"type": "string"},
						"code": map[string]any{"type": "string"}, "environment": map[string]any{"type": "string"},
						"state": map[string]any{"type": "string"}, "port": map[string]any{"type": "integer"},
						"auto_port": map[string]any{"type": "boolean"}, "image": map[string]any{"type": "string"},
						"has_password": map[string]any{"type": "boolean"}, "has_hook_token": map[string]any{"type": "boolean"},
						"replica_count": map[string]any{"type": "integer"},
					},
				},
				"JobDTO": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "string"}, "service_id": map[string]any{"type": "string"},
						"kind": map[string]any{"type": "string"}, "status": map[string]any{"type": "string"},
						"commit_sha": map[string]any{"type": "string"}, "image_tag": map[string]any{"type": "string"},
						"size_bytes": map[string]any{"type": "integer"}, "sha256": map[string]any{"type": "string"},
						"exit_code": map[string]any{"type": "integer"},
					},
				},
				"MountDTO": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "string"}, "service_id": map[string]any{"type": "string"},
						"kind": map[string]any{"type": "string"}, "target_path": map[string]any{"type": "string"},
						"readonly": map[string]any{"type": "boolean"}, "encrypted": map[string]any{"type": "boolean"},
						"mode": map[string]any{"type": "string"}, "has_content": map[string]any{"type": "boolean"},
					},
				},
				"BusEvent": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"id": map[string]any{"type": "string"}, "org_id": map[string]any{"type": "string"},
						"type": map[string]any{"type": "string"}, "resource": map[string]any{"type": "string"},
						"resource_id": map[string]any{"type": "string"}, "status": map[string]any{"type": "string"},
						"message": map[string]any{"type": "string"}, "ts": map[string]any{"type": "string"},
					},
				},
			},
		},
		"paths": map[string]any{
			"/healthz":                         map[string]any{"get": op("Health check")},
			"/v1/public/status":                map[string]any{"get": op("Opt-in public status feed")},
			"/v1/openapi.json":                 map[string]any{"get": op("Self-hosted OpenAPI 3.1 specification")},
			"/v1/preview/ask":                  map[string]any{"get": op("Caddy On-Demand TLS preview check")},
			"/v1/preview/auth":                 map[string]any{"get": op("Caddy forward_auth preview session & org check")},
			"/v1/preview/handoff":              map[string]any{"get": op("Issue 30s single-use preview login ticket")},
			"/__lightr/callback":               map[string]any{"get": op("Exchange preview ticket for HttpOnly cookie")},
			"/v1/preview/domain":               map[string]any{"get": op("Get wildcard preview domain"), "put": op("Configure wildcard preview domain (owner)")},
			"/v1/services/{id}/preview":        map[string]any{"post": op("Create preview deployment")},
			"/v1/services/{id}/preview/{pid}":  map[string]any{"delete": op("Delete preview deployment")},
			"/v1/auth/status":                  map[string]any{"get": op("Initialization & node mode status")},
			"/v1/auth/capabilities":            map[string]any{"get": op("Public BYOK auth capabilities discovery")},
			"/v1/auth/setup":                   map[string]any{"post": op("Atomic first-time owner, org & project setup")},
			"/v1/auth/login":                   map[string]any{"post": op("Email/username + Argon2id + TOTP login")},
			"/v1/auth/logout":                  map[string]any{"post": op("Revoke active session")},
			"/v1/auth/me":                      map[string]any{"get": op("Current principal profile")},
			"/v1/auth/sessions":                map[string]any{"get": op("List own active sessions")},
			"/v1/auth/sessions/{id}":           map[string]any{"delete": op("Revoke session")},
			"/v1/auth/password":                map[string]any{"post": op("Change password")},
			"/v1/auth/invites":                 map[string]any{"post": op("Create platform invite (owner)")},
			"/v1/auth/register":                map[string]any{"post": op("Redeem single-use invite token")},
			"/v1/auth/totp/setup":              map[string]any{"post": op("Setup or re-auth reset TOTP secret")},
			"/v1/auth/totp/enable":             map[string]any{"post": op("Enable TOTP and issue 80-bit recovery codes")},
			"/v1/auth/totp/disable":            map[string]any{"post": op("Disable TOTP")},
			"/v1/auth/bridge/redeem":           map[string]any{"post": op("Bridge-authenticated single-prompt login redemption")},
			"/v1/auth/login-url":               map[string]any{"post": op("Issue single-use passwordless login URL")},
			"/v1/auth/methods":                 map[string]any{"get": op("List active login methods for current user")},
			"/v1/auth/password-mode":           map[string]any{"put": op("Toggle password login with anti-lockout guard")},
			"/v1/auth/switch-org":              map[string]any{"post": op("Switch active session organization")},
			"/v1/auth/passkeys":                map[string]any{"get": op("List registered passkeys")},
			"/v1/auth/passkey/register/options": map[string]any{"post": op("Start passkey registration")},
			"/v1/auth/passkey/register/verify":  map[string]any{"post": op("Verify passkey registration")},
			"/v1/auth/passkeys/{id}":           map[string]any{"delete": op("Delete passkey")},
			"/v1/auth/passkey/login/options":   map[string]any{"post": op("Start discoverable passkey login")},
			"/v1/auth/passkey/login/verify":    map[string]any{"post": op("Verify passkey assertion")},
			"/v1/auth/providers":               map[string]any{"get": op("List BYOK auth providers (owner)")},
			"/v1/auth/providers/{kind}":        map[string]any{"put": op("Upsert BYOK auth provider"), "patch": op("Update BYOK auth provider"), "delete": op("Delete BYOK auth provider")},
			"/v1/auth/providers/{kind}/test":   map[string]any{"post": op("Live SSRF-safe OIDC/OAuth provider test")},
			"/v1/auth/identities":              map[string]any{"get": op("List linked OAuth/OIDC identities")},
			"/v1/auth/identities/{id}":         map[string]any{"delete": op("Unlink OAuth/OIDC identity")},
			"/v1/auth/oauth/{kind}/start":      map[string]any{"post": op("Start PKCE OAuth/OIDC flow")},
			"/v1/auth/oauth/{kind}/link":       map[string]any{"post": op("Start authenticated identity linking flow")},
			"/v1/auth/oauth/{kind}/callback":   map[string]any{"post": op("Complete OAuth/OIDC callback")},
			"/v1/users":                        map[string]any{"get": op("List platform users (owner)")},
			"/v1/users/{id}":                   map[string]any{"patch": op("Update user role/status (owner)"), "delete": op("Delete user (owner)")},
			"/v1/orgs":                         map[string]any{"get": op("List organizations"), "post": op("Create organization")},
			"/v1/orgs/{id}":                    map[string]any{"get": op("Get organization"), "patch": op("Update organization"), "delete": op("Delete organization")},
			"/v1/orgs/{id}/transfer":           map[string]any{"post": op("Transfer organization ownership")},
			"/v1/orgs/{id}/audits":             map[string]any{"get": op("List organization-scoped audit logs")},
			"/v1/orgs/{id}/members":            map[string]any{"get": op("List organization members")},
			"/v1/orgs/{id}/members/{uid}":      map[string]any{"patch": op("Update member role"), "delete": op("Remove member (last-owner protected)")},
			"/v1/orgs/{id}/leave":              map[string]any{"post": op("Leave organization (last-owner protected)")},
			"/v1/orgs/{id}/invites":            map[string]any{"get": op("List org invites"), "post": op("Create org invite")},
			"/v1/orgs/{id}/invites/{hash}":     map[string]any{"delete": op("Revoke org invite")},
			"/v1/keys":                         map[string]any{"get": op("List API keys"), "post": op("Create scoped API key")},
			"/v1/keys/{id}":                    map[string]any{"delete": op("Delete API key")},
			"/v1/nodes":                        map[string]any{"get": op("List cluster nodes"), "post": op("Attach worker node")},
			"/v1/nodes/provision":              map[string]any{"post": op("One-time SSH worker bootstrap")},
			"/v1/nodes/join-command":           map[string]any{"get": op("Worker join command template")},
			"/v1/nodes/{id}/test":              map[string]any{"post": op("Test worker connectivity")},
			"/v1/nodes/{id}/doctor":            map[string]any{"post": op("Run worker diagnostics")},
			"/v1/nodes/{id}":                   map[string]any{"delete": op("Delete worker node")},
			"/v1/events/stream":                map[string]any{"get": op("Stream 5: Live org-scoped workspace state event bus (NDJSON)")},
			"/v1/system/stream":                map[string]any{"get": op("Stream 4: Live 2s telemetry & monitoring snapshots (NDJSON)")},
			"/v1/system/logs":                  map[string]any{"get": op("Stream 8: Host lightr/caddy service logs (owner, text stream)")},
			"/v1/system/info":                  map[string]any{"get": op("Daemon version & uptime")},
			"/v1/system/metrics":               map[string]any{"get": op("Current host metrics snapshot")},
			"/v1/system/metrics/history":       map[string]any{"get": op("Raw 24h & rollup 7d metrics history")},
			"/v1/system/prune":                 map[string]any{"post": op("Prune unused Docker resources")},
			"/v1/system/janitor":               map[string]any{"post": op("Run cleanup janitor job")},
			"/v1/system/cleanup":               map[string]any{"get": op("Inspect reclaimable cache/disk usage & policy"), "put": op("Update cache retention policy (owner)"), "post": op("Trigger tracked cleanup job")},
			"/v1/security/ai":                  map[string]any{"get": op("Get masked platform BYOK AI config (owner)"), "put": op("Save encrypted BYOK AI config (owner)"), "delete": op("Delete BYOK AI config (owner)")},
			"/v1/security/ai/test":             map[string]any{"post": op("Test platform BYOK AI provider (owner)")},
			"/v1/security/scans":               map[string]any{"get": op("List security audit scans"), "post": op("Trigger local + optional AI security scan (owner)")},
			"/v1/security/warnings":            map[string]any{"get": op("List active security warnings")},
			"/v1/security/warnings/{id}":       map[string]any{"patch": op("Acknowledge or dismiss security warning")},
			"/v1/system/doctor":                map[string]any{"get": op("Host & runtime diagnostics")},
			"/v1/system/update":                   map[string]any{"post": op("Manual signed self-update")},
			"/v1/system/update/status":            map[string]any{"get": op("Manual update posture and rollback availability")},
			"/v1/system/update/rollback":          map[string]any{"post": op("Manual rollback to retained previous binary")},
			"/v1/release/handshake":               map[string]any{"get": op("Authenticated frontend release compatibility handshake")},
			"/v1/release/prebuild":                map[string]any{"get": op("Pairing-authenticated zero-auto-deploy pre-build gate"), "post": op("Pairing-authenticated zero-auto-deploy pre-build gate")},
			"/v1/release/status":                  map[string]any{"get": op("Paired release synchronization status")},
			"/v1/release/check":                   map[string]any{"post": op("Manual signed paired release manifest verification (owner)")},
			"/v1/release/lockstep":                map[string]any{"post": op("Single-action lockstep update orchestration (owner)")},
			"/v1/release/rollback":                map[string]any{"post": op("Rollback paired backend and frontend release gate (owner)")},
			"/v1/release/hook":                    map[string]any{"get": op("Get masked frontend deploy hook status (owner)"), "put": op("Store encrypted SSRF-guarded frontend deploy hook (owner)"), "delete": op("Remove frontend deploy hook (owner)")},
			"/v1/license":                         map[string]any{"get": op("Inspect enterprise license status DTO (owner)"), "post": op("Activate or rotate signed enterprise license key (owner)"), "delete": op("Remove enterprise license key and revert to community mode (owner)")},
			"/v1/enterprise/sso":                  map[string]any{"get": op("Get enterprise SSO and directory sync policy (owner, licensed)"), "put": op("Update enterprise SSO and directory sync policy (owner, licensed)")},
			"/v1/enterprise/rbac":                 map[string]any{"get": op("Get granular custom RBAC policy (owner, licensed)"), "put": op("Update granular custom RBAC policy (owner, licensed)")},
			"/v1/enterprise/compliance/export":    map[string]any{"get": op("Export structured compliance audit report (owner, licensed)")},
			"/v1/enterprise/siem":                 map[string]any{"get": op("Get masked external SIEM drain config (owner, licensed)"), "put": op("Save encrypted outbound-guarded SIEM drain config (owner, licensed)")},
			"/v1/enterprise/branding":             map[string]any{"get": op("Get configured panel branding"), "put": op("Update custom white-label branding (owner, licensed)")},
			"/v1/enterprise/quotas/{org}":         map[string]any{"get": op("Get organization resource quota (admin, licensed)"), "put": op("Set organization resource quota and approval gate (owner, licensed)")},
			"/v1/release/gate":                    map[string]any{"get": op("Get frontend release gate policy"), "put": op("Update frontend release gate policy")},
			"/v1/release/approve":                 map[string]any{"post": op("Explicitly permit a frontend release identifier")},
			"/v1/release/approve/{version}":       map[string]any{"delete": op("Revoke a permitted frontend release identifier")},
			"/v1/services/{id}/builds":            map[string]any{"get": op("List retained build history and retention policy")},
			"/v1/services/{id}/builds/{job}/activate": map[string]any{"post": op("Activate a prior retained build")},
			"/v1/services/{id}/builds/{job}/pin":  map[string]any{"post": op("Pin or unpin a build from pruning")},
			"/v1/services/{id}/builds/retention":  map[string]any{"patch": op("Configure automatic pruning and retention limit")},
			"/v1/system/export":                map[string]any{"get": op("Export metadata snapshot (owner)")},
			"/v1/system/import":                map[string]any{"post": op("Validate/import metadata snapshot (owner)")},
			"/v1/system/audits":                map[string]any{"get": op("List global audit logs (admin)")},
			"/v1/builders":                     map[string]any{"get": op("Builder engine availability status")},
			"/v1/builders/install":             map[string]any{"post": op("Install builder engine (owner)")},
			"/v1/caddy/status":                 map[string]any{"get": op("Reverse proxy status")},
			"/v1/caddy/config":                 map[string]any{"get": op("Redacted Caddy configuration (owner)")},
			"/v1/caddy/sync":                   map[string]any{"post": op("Force Caddy configuration sync")},
			"/v1/docker/overview":              map[string]any{"get": op("Docker system df overview")},
			"/v1/docker/containers":            map[string]any{"get": op("List Docker containers")},
			"/v1/docker/images":                map[string]any{"get": op("List Docker images")},
			"/v1/docker/volumes":               map[string]any{"get": op("List Docker volumes")},
			"/v1/docker/networks":              map[string]any{"get": op("List Docker networks")},
			"/v1/docker/prune":                 map[string]any{"post": op("Selective Docker prune job")},
			"/v1/projects":                     map[string]any{"get": op("List projects (paginated)"), "post": op("Create project")},
			"/v1/projects/{id}":                map[string]any{"get": op("Get project"), "patch": op("Update project"), "delete": op("Delete project")},
			"/v1/projects/{id}/move":           map[string]any{"post": op("Move project across orgs with preflight")},
			"/v1/services":                     map[string]any{"get": op("List services (paginated)"), "post": op("Create service")},
			"/v1/services/{id}":                map[string]any{"get": op("Get service DTO"), "patch": op("Update service"), "delete": op("Delete service")},
			"/v1/services/{id}/deploy":            map[string]any{"post": op("Queue serial deploy (no_cache supported)")},
			"/v1/services/{id}/upgrade/preflight": map[string]any{"post": op("Zero-data-loss upgrade preflight check")},
			"/v1/services/{id}/upgrade":           map[string]any{"post": op("Run zero-data-loss upgrade job")},
			"/v1/services/{id}/detect":         map[string]any{"post": op("Auto-detect runtime & build engine")},
			"/v1/services/{id}/start":          map[string]any{"post": op("Start service container")},
			"/v1/services/{id}/stop":           map[string]any{"post": op("Stop service container")},
			"/v1/services/{id}/restart":        map[string]any{"post": op("Restart service container")},
			"/v1/services/{id}/logs":           map[string]any{"get": op("Stream 2: Live demuxed container logs with seamless deploy handoff (NDJSON)")},
			"/v1/services/{id}/exec":           map[string]any{"get": op("Stream 6: Interactive container PTY terminal (WebSocket)")},
			"/v1/services/{id}/console":        map[string]any{"get": op("Stream 7: Interactive database CLI console (WebSocket)")},
			"/v1/services/{id}/stats":          map[string]any{"get": op("Live container stats snapshot")},
			"/v1/services/{id}/metrics":        map[string]any{"get": op("Historical per-service metrics series")},
			"/v1/services/{id}/query":          map[string]any{"post": op("Execute bounded non-interactive database query")},
			"/v1/services/{id}/backup":         map[string]any{"post": op("Trigger on-demand service backup")},
			"/v1/services/{id}/rollback/{job}": map[string]any{"post": op("Rollback service to previous job image")},
			"/v1/services/{id}/hook":           map[string]any{"post": op("Rotate scoped deploy webhook token")},
			"/v1/services/{id}/clone":          map[string]any{"post": op("Clone service with fresh AADs")},
			"/v1/services/{id}/move":           map[string]any{"post": op("Move service across projects/orgs with preflight")},
			"/v1/services/{id}/magicdomain":    map[string]any{"post": op("Assign instant magic domain")},
			"/v1/services/{id}/access":         map[string]any{"patch": op("Configure database external TCP access")},
			"/v1/services/{id}/workflow":       map[string]any{"get": op("Generate GitHub Actions workflow YAML")},
			"/v1/envs":                         map[string]any{"get": op("List envs (paginated)"), "post": op("Upsert encrypted/plain env")},
			"/v1/envs/bulk":                    map[string]any{"post": op("Bulk dotenv import")},
			"/v1/envs/{id}/reveal":             map[string]any{"get": op("Audited env secret reveal")},
			"/v1/envs/{id}":                    map[string]any{"delete": op("Delete env")},
			"/v1/domains":                      map[string]any{"get": op("List domains (paginated)"), "post": op("Create domain")},
			"/v1/domains/{id}":                 map[string]any{"get": op("Get domain"), "delete": op("Delete domain")},
			"/v1/domains/{id}/verify":          map[string]any{"post": op("Live DNS, CAA & TLS verification")},
			"/v1/domains/{id}/tls":             map[string]any{"post": op("Configure auto/custom/dns01 TLS")},
			"/v1/domains/{id}/logs":            map[string]any{"get": op("Stream 3: Live domain access logs (NDJSON)")},
			"/v1/dns/check":                    map[string]any{"post": op("Ad-hoc DNS, CAA & TLS probe")},
			"/v1/rules":                        map[string]any{"get": op("List rules/middlewares (paginated)"), "post": op("Create rule/middleware")},
			"/v1/rules/{id}":                   map[string]any{"put": op("Update rule/middleware"), "delete": op("Delete rule/middleware")},
			"/v1/rules/{id}/reveal":            map[string]any{"get": op("Audited rule config reveal")},
			"/v1/mounts":                       map[string]any{"get": op("List mounts (paginated)"), "post": op("Create mount")},
			"/v1/mounts/{id}":                  map[string]any{"delete": op("Delete mount")},
			"/v1/mounts/{id}/archive":          map[string]any{"get": op("Export volume tar.gz"), "post": op("Import volume tar.gz")},
			"/v1/files":                        map[string]any{"get": op("List sandboxed files (owner)"), "delete": op("Delete sandboxed file (owner)")},
			"/v1/files/content":                map[string]any{"get": op("Read sandboxed file (owner)"), "put": op("Write sandboxed file (owner)")},
			"/v1/files/chmod":                  map[string]any{"post": op("Update sandboxed file mode (owner)")},
			"/v1/providers":                    map[string]any{"get": op("List org providers (paginated)"), "post": op("Create provider")},
			"/v1/providers/{id}":               map[string]any{"get": op("Get provider view"), "patch": op("Update provider"), "delete": op("Delete provider")},
			"/v1/providers/{id}/reveal":        map[string]any{"get": op("Audited provider secret reveal")},
			"/v1/providers/{id}/test":          map[string]any{"post": op("Live provider connection test")},
			"/v1/email/config":                 map[string]any{"get": op("Get masked Resend email config"), "put": op("Update Resend email config")},
			"/v1/email/test":                   map[string]any{"post": op("Send live Resend test email")},
			"/v1/email/preferences":            map[string]any{"get": op("List email workflow preferences"), "put": op("Update email workflow preferences")},
			"/v1/email/logs":                   map[string]any{"get": op("List paginated email delivery logs")},
			"/v1/email/logs/{id}/retry":        map[string]any{"post": op("Retry failed email delivery")},
			"/v1/orgs/{id}/invites/{hash}/resend": map[string]any{"post": op("Resend org invite email with refreshed token")},
			"/v1/providers/{id}/repos":         map[string]any{"get": op("List remote Git repositories")},
			"/v1/providers/{id}/branches":      map[string]any{"get": op("List remote Git branches")},
			"/v1/git/github/manifest":          map[string]any{"post": op("Generate GitHub App manifest with CSRF state")},
			"/v1/git/github/callback":          map[string]any{"get": op("Complete GitHub App manifest callback")},
			"/v1/webhooks/git/{id}":            map[string]any{"post": op("HMAC-verified Git push webhook")},
			"/v1/hooks/{token}":                map[string]any{"post": op("Deploy webhook (supports repo-locked image/tag)")},
			"/v1/hooks/{token}/upload":         map[string]any{"post": op("Direct docker save tarball upload")},
			"/v1/blueprints/preview":           map[string]any{"post": op("Dry-run stateless compose blueprint")},
			"/v1/blueprints/deploy":            map[string]any{"post": op("Deploy stateless compose blueprint")},
			"/v1/monitor/overview":             map[string]any{"get": op("Monitoring overview")},
			"/v1/monitor/thresholds":           map[string]any{"get": op("Get global thresholds"), "put": op("Update global thresholds")},
			"/v1/monitor/uptime/{id}":          map[string]any{"get": op("Service uptime & p50/p95 latency (24h/7d)")},
			"/v1/monitor/alerts":               map[string]any{"get": op("Active alerts & state transitions")},
			"/v1/schedules":                    map[string]any{"get": op("List schedules (paginated)"), "post": op("Create schedule")},
			"/v1/schedules/{id}":               map[string]any{"patch": op("Update schedule"), "delete": op("Delete schedule")},
			"/v1/schedules/{id}/trigger":       map[string]any{"post": op("Manually trigger schedule")},
			"/v1/backups/schedules":            map[string]any{"get": op("List backup schedules"), "post": op("Create backup schedule")},
			"/v1/backups/schedules/{id}":       map[string]any{"delete": op("Delete backup schedule")},
			"/v1/backups/runs":                 map[string]any{"get": op("List backup runs (paginated)")},
			"/v1/backups/runs/{id}/restore":    map[string]any{"post": op("Restore backup with safety snapshot")},
			"/v1/backups/runs/{id}/verify":     map[string]any{"post": op("Non-destructive backup verification")},
			"/v1/backups/runs/{id}/download":   map[string]any{"get": op("Download local backup archive")},
			"/v1/backups/catalog":              map[string]any{"get": op("Auto-discovered local and remote structured backup catalog")},
			"/v1/backups/analyze":              map[string]any{"post": op("Dry-run pre-restore compatibility and integrity analyzer")},
			"/v1/backups/restore":              map[string]any{"post": op("Warning-gated safe backup restore")},
			"/v1/system/backups/policy":        map[string]any{"get": op("Get full-system backup schedule and retention policy (owner)"), "put": op("Update full-system backup schedule and retention policy (owner)")},
			"/v1/system/backups":               map[string]any{"get": op("Full-system backup timeline summary and history (owner)"), "post": op("Trigger manual full-system backup job (owner)")},
			"/v1/system/backups/{id}/pin":      map[string]any{"post": op("Pin or unpin full-system backup snapshot (owner)")},
			"/v1/system/backups/{id}/verify":   map[string]any{"post": op("Verify full-system backup digest and passphrase (owner)")},
			"/v1/system/backups/{id}":          map[string]any{"delete": op("Safely delete full-system backup snapshot (owner)")},
			"/v1/system/backups/{id}/analyze":  map[string]any{"post": op("Dry-run full-system pre-restore analyzer (owner)")},
			"/v1/system/backups/{id}/restore":  map[string]any{"post": op("Same-server point-in-time restore with auto-rollback (owner)")},
			"/v1/recovery/status":              map[string]any{"get": op("Fresh-server disaster recovery eligibility")},
			"/v1/recovery/discover":            map[string]any{"post": op("Discover remote full-system backups using temporary credentials")},
			"/v1/recovery/upload":              map[string]any{"post": op("Fresh-server disaster recovery via direct archive upload")},
			"/v1/recovery/restore":             map[string]any{"post": op("Fresh-server disaster recovery via remote object storage")},
			"/v1/migrate/status":               map[string]any{"get": op("Fresh-instance migration eligibility and status")},
			"/v1/migrate/receive":              map[string]any{"post": op("Fresh-server pinned-TLS full-instance migration receive")},
			"/v1/migrate/resume":               map[string]any{"post": op("Resume quiesced workloads after aborted migration (owner)")},
			"/v1/shield/status":                map[string]any{"get": op("Host firewall posture and deadman state (owner)")},
			"/v1/shield/policy":                map[string]any{"get": op("Get host firewall and DDoS policy (owner)"), "put": op("Update policy with lockout guard and deadman timer (owner)")},
			"/v1/shield/confirm":               map[string]any{"post": op("Confirm pending firewall policy and disarm deadman timer (owner)")},
			"/v1/shield/rules":                 map[string]any{"get": op("List firewall port rules (owner)"), "post": op("Create firewall port rule (owner)")},
			"/v1/shield/rules/{id}":            map[string]any{"patch": op("Update firewall port rule (owner)"), "delete": op("Delete firewall port rule (owner)")},
			"/v1/shield/bans":                  map[string]any{"get": op("List active brute-force bans (owner)"), "post": op("Manually ban an IP address (owner)")},
			"/v1/shield/bans/{ip}":             map[string]any{"delete": op("Unban an IP address (owner)")},
			"/v1/shield/lists":                 map[string]any{"get": op("Get permanent allowlist and denylist (owner)"), "put": op("Replace permanent allowlist and denylist (owner)")},
			"/v1/shield/ports":                 map[string]any{"get": op("Inspect active listening ports against firewall policy (owner)")},
			"/v1/shield/telemetry":             map[string]any{"get": op("Blocked packet, rate-limit, and ban telemetry (owner)")},
			"/v1/shield/protection":            map[string]any{"get": op("Get repeated-attempt protection policy (owner)"), "put": op("Update repeated-attempt protection policy (owner)")},
			"/v1/shield/lockouts":              map[string]any{"get": op("List locked accounts and banned source networks (owner)")},
			"/v1/shield/lockouts/unlock":       map[string]any{"post": op("Manually unlock an account or unban a source (owner)")},
			"/v1/shield/lockouts/{target}":     map[string]any{"delete": op("Manually unlock an account or unban a source (owner)")},
			"/v1/shield/ssh-failure":           map[string]any{"post": op("Ingest host SSH login failure into brute-force protection (owner)")},
			"/v1/jobs":                         map[string]any{"get": op("List jobs by service/org (paginated)")},
			"/v1/jobs/{id}":                    map[string]any{"get": op("Get job DTO")},
			"/v1/jobs/{id}/stream":             map[string]any{"get": op("Stream 1: Live deployment/job NDJSON stream with replay & stage timing")},
			"/v1/jobs/{id}/cancel":             map[string]any{"post": op("Cancel queued or running job")},
			"/v1/jobs/{id}/restore":            map[string]any{"post": op("Restore backup job")},
			"/v1/jobs/{id}/verify":             map[string]any{"post": op("Verify backup job")},
		},
	}
	writeJSON(w, http.StatusOK, spec)
}

func op(summary string) map[string]any {
	return map[string]any{"summary": summary}
}
