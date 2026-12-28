package api

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"engine/auth"
	"engine/build"
	"engine/caddy"
	"engine/cluster"
	"engine/config"
	"engine/core"
	"engine/cron"
	"engine/crypto"
	"engine/dns"
	"engine/docker"
	"engine/email"
	"engine/enterprise"
	"engine/files"
	"engine/jobs"
	"engine/monitor"
	"engine/notify"
	"engine/router"
	"engine/shield"
	"engine/system"
)

type Deps struct {
	Version    string
	Config     *config.Config
	DB         *core.DB
	Cipher     *crypto.Cipher
	Runner     *jobs.Runner
	Queue      *jobs.Queue
	Docker     *docker.Client
	Loader     docker.ImageLoader
	Caddy      *caddy.Client
	Router     *router.Router
	DNS        *dns.Verifier
	Cron       *cron.Engine
	Notify     *notify.Dispatcher
	Email      *email.Service
	Files      *files.Sandbox
	Metrics    *system.Collector
	Monitor    *monitor.Engine
	Janitor    *system.Janitor
	BuildSem    *build.Semaphore
	Cluster     *cluster.Proxy
	OAuth       *auth.OAuthManager
	AIRoundTrip          http.RoundTripper
	ReleasePubKey        ed25519.PublicKey
	ReleaseOrigins       []string
	ReleaseTransport     http.RoundTripper
	AllowLoopbackRelease bool
	UpdateTarget         string
	LicensePubKey        ed25519.PublicKey
	HookRPM              int
	ConfigPath           string
}

type Server struct {
	d          Deps
	started    time.Time
	hookLim    *Limiter
	tickets    *ticketStore
	wsTickets  *wsTicketStore
	challenges *auth.Challenges
	oauth      *auth.OAuthManager
	bus        *EventBus
	jail       *shield.Jail
	guard      *shield.Guard
	deadman    *shield.Deadman
	license    *enterprise.Manager
	mig        *migrateState
	mux        *http.ServeMux
	handler    http.Handler
}

func NewServer(d Deps) *Server {
	rpm := d.HookRPM
	if rpm <= 0 {
		rpm = 30
	}
	oa := d.OAuth
	if oa == nil {
		oa = auth.NewOAuthManager()
	}
	bus := NewEventBus()
	initPol := shield.LoadPolicy(context.Background(), d.DB)
	jail := shield.NewJail(initPol)
	protPol := shield.LoadProtectionPolicy(context.Background(), d.DB)
	guard := shield.NewGuard(d.DB, jail, protPol, caddy.CloudflareTrustedCIDRs)
	lic := enterprise.NewManager(d.DB, d.Cipher)
	if len(d.LicensePubKey) == ed25519.PublicKeySize {
		lic.SetPublicKey(d.LicensePubKey)
	}
	s := &Server{
		d: d, started: time.Now().UTC(), hookLim: NewLimiter(rpm),
		tickets: newTicketStore(d.Cipher), wsTickets: newWSTicketStore(), challenges: auth.NewChallenges(), oauth: oa, bus: bus,
		jail: jail, guard: guard, license: lic, mig: &migrateState{}, mux: http.NewServeMux(),
	}
	if d.Queue != nil {
		d.Queue.SetRebuilder(s.rebuildDeployJob)
		d.Queue.SetConfig(s.loadQueueConfig(context.Background()))
	}
	lic.SetEventHook(func(kind, msg string, meta map[string]any) {
		s.publishShieldEvent(context.Background(), kind, kind, msg, meta)
		if d.Notify != nil {
			if kind == "license.rejected" || kind == "license.revoked" {
				d.Notify.Emit(notify.LicenseAlert, "License alert", msg, meta)
			} else {
				d.Notify.Emit(notify.LicenseUpdated, "License updated", msg, meta)
			}
		}
	})
	guard.SetEventHook(func(eventType, kind, target, surface string, attempts int, until time.Time) {
		meta := map[string]any{
			"kind":     kind,
			"target":   target,
			"surface":  surface,
			"attempts": attempts,
		}
		if !until.IsZero() {
			meta["locked_until"] = until.Format(time.RFC3339)
		}
		s.publishShieldEvent(context.Background(), eventType, kind, surface+" protection triggered", meta)
		if d.Notify != nil {
			if eventType == "security.account_locked" {
				d.Notify.Emit(notify.AccountLocked, "Account cooldown triggered", surface+" attempts exceeded threshold", meta)
			} else if eventType == "security.bruteforce" {
				d.Notify.Emit(notify.BruteForce, "Sustained brute-force detected", surface+" source escalated to ban", meta)
			}
		}
	})
	s.deadman = shield.NewDeadman(initPol, func(prev shield.Policy) {
		if saved, err := shield.SavePolicy(context.Background(), d.DB, prev); err == nil {
			s.jail.SetPolicy(saved)
		} else {
			s.jail.SetPolicy(prev)
		}
		s.publishShieldEvent(context.Background(), "shield.revert", "reverted", "unconfirmed firewall policy reverted automatically", nil)
		s.queueAlertEmails(context.Background(), "", email.EventFirewallRollback, "Firewall policy rolled back automatically", email.TemplateData{
			Title:   "Firewall deadman rollback triggered",
			Summary: "An unconfirmed firewall policy change expired and was automatically reverted to the last known-good policy.",
			Details: []email.DetailRow{{Label: "Action", Value: "automatic revert"}},
		}, s.recipientEmailsForOrg(context.Background(), "", "owner"))
	})
	if d.Notify != nil {
		d.Notify.SetEventHook(s.handleNotifyForEmail)
	}
	jail.SetEventHook(func(kind, ip, reason string) {
		s.publishShieldEvent(context.Background(), "shield."+kind, kind, reason, map[string]any{"ip": ip})
	})
	if d.Runner != nil {
		d.Runner.SetEventHook(func(eventType string, job core.Job) {
			orgID := s.orgIDForService(context.Background(), job.ServiceID)
			if orgID == "" {
				return
			}
			ev := BusEvent{
				OrgID:      orgID,
				Type:       eventType,
				Resource:   "jobs",
				ResourceID: job.ID,
				Status:     job.Status,
				Message:    job.Kind + " " + job.Status,
				Meta:       map[string]any{"service_id": job.ServiceID, "kind": job.Kind},
			}
			s.bus.Publish(ev)
			if eventType == "job.finished" && (job.Kind == "backup" || job.Kind == "state" || job.Kind == "restore") {
				s.bus.Publish(BusEvent{
					OrgID: orgID, Type: "backup.finished", Resource: "jobs", ResourceID: job.ID,
					Status: job.Status, Message: job.Kind + " " + job.Status,
					Meta: map[string]any{"service_id": job.ServiceID},
				})
			}
		})
	}
	s.routes()
	s.handler = s.cors(s.releaseGate(s.audit(s.mux)))
	return s
}

func (s *Server) Bus() *EventBus { return s.bus }

func (s *Server) Jail() *shield.Jail { return s.jail }

func (s *Server) Guard() *shield.Guard { return s.guard }

func (s *Server) License() *enterprise.Manager { return s.license }

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) routes() {
	s.mux.HandleFunc("GET /health", s.healthz)
	s.mux.HandleFunc("GET /healthz", s.healthz)
	s.mux.HandleFunc("GET /v1/system/hostname", s.getSystemHostname)
	s.mux.HandleFunc("POST /v1/system/hostname", s.setSystemHostname)
	s.mux.HandleFunc("GET /v1/release/manifest", s.requireRole("admin", s.getReleaseManifest))
	s.mux.HandleFunc("GET /v1/public/status", s.publicStatus)
	s.mux.HandleFunc("GET /v1/openapi.json", s.openAPISpec)
	s.mux.HandleFunc("GET /v1/migrate/status", s.migrateStatus)
	s.mux.HandleFunc("POST /v1/migrate/receive", s.rateLimit(s.migrateReceive))
	s.mux.HandleFunc("POST /v1/migrate/resume", s.requireRole("owner", s.migrateResume))
	s.mux.HandleFunc("GET /v1/recovery/status", s.recoveryStatus)
	s.mux.HandleFunc("POST /v1/recovery/discover", s.rateLimit(s.recoveryDiscover))
	s.mux.HandleFunc("POST /v1/recovery/upload", s.rateLimit(s.recoveryUpload))
	s.mux.HandleFunc("POST /v1/recovery/restore", s.rateLimit(s.recoveryRemoteRestore))
	s.mux.HandleFunc("GET /v1/system/backups/policy", s.requireRole("owner", s.getSystemBackupPolicy))
	s.mux.HandleFunc("PUT /v1/system/backups/policy", s.requireRole("owner", s.putSystemBackupPolicy))
	s.mux.HandleFunc("GET /v1/system/backups", s.requireRole("owner", s.listSystemBackups))
	s.mux.HandleFunc("POST /v1/system/backups", s.requireRole("owner", s.triggerSystemBackup))
	s.mux.HandleFunc("POST /v1/system/backups/{id}/pin", s.requireRole("owner", s.pinSystemBackup))
	s.mux.HandleFunc("POST /v1/system/backups/{id}/verify", s.requireRole("owner", s.verifySystemBackup))
	s.mux.HandleFunc("DELETE /v1/system/backups/{id}", s.requireRole("owner", s.deleteSystemBackup))
	s.mux.HandleFunc("POST /v1/system/backups/{id}/analyze", s.requireRole("owner", s.analyzeSystemBackup))
	s.mux.HandleFunc("POST /v1/system/backups/{id}/restore", s.requireRole("owner", s.restoreSystemBackup))

	s.mux.HandleFunc("GET /internal/caddy/ask", s.caddyAsk)
	s.mux.HandleFunc("GET /internal/caddy/preview-auth", s.caddyPreviewAuth)
	s.mux.HandleFunc("GET /v1/preview/ask", s.rateLimit(s.previewAsk))
	s.mux.HandleFunc("GET /v1/preview/auth", s.previewAuth)
	s.mux.HandleFunc("GET /v1/preview/handoff", s.previewHandoff)
	s.mux.HandleFunc("GET /__lightr/callback", s.previewCallback)
	s.mux.HandleFunc("GET /__lightr_preview_cb", s.previewCallback)
	s.mux.HandleFunc("GET /v1/domains/database", s.auth(s.getDatabaseDomain))
	s.mux.HandleFunc("PUT /v1/domains/database", s.auth(s.setDatabaseDomain))
	s.mux.HandleFunc("GET /v1/preview/domain", s.requireRole("admin", s.getPreviewDomain))
	s.mux.HandleFunc("PUT /v1/preview/domain", s.requireRole("owner", s.setPreviewDomain))
	s.mux.HandleFunc("POST /v1/services/{id}/preview", s.requireRole("admin", s.createPreview))
	s.mux.HandleFunc("DELETE /v1/services/{id}/preview/{pid}", s.requireRole("admin", s.deletePreview))

	s.mux.HandleFunc("GET /v1/auth/status", s.authStatus)
	s.mux.HandleFunc("GET /v1/auth/capabilities", s.authCapabilities)
	s.mux.HandleFunc("POST /v1/auth/setup", s.rateLimit(s.authSetup))
	s.mux.HandleFunc("POST /v1/auth/login", s.rateLimit(s.authLogin))
	s.mux.HandleFunc("POST /v1/auth/logout", s.auth(s.authLogout))
	s.mux.HandleFunc("GET /v1/auth/me", s.auth(s.authMe))
	s.mux.HandleFunc("PATCH /v1/auth/me", s.auth(s.updateMe))
	s.mux.HandleFunc("POST /v1/auth/me/avatar", s.auth(s.uploadMyAvatar))
	s.mux.HandleFunc("DELETE /v1/auth/me/avatar", s.auth(s.deleteMyAvatar))
	s.mux.HandleFunc("POST /v1/auth/ws-ticket", s.auth(s.issueWSTicket))
	s.mux.HandleFunc("GET /v1/media/{kind}/{id}", s.serveMedia)
	s.mux.HandleFunc("GET /v1/auth/sessions", s.auth(s.listSessions))
	s.mux.HandleFunc("DELETE /v1/auth/sessions/{id}", s.auth(s.deleteSession))
	s.mux.HandleFunc("POST /v1/auth/password", s.auth(s.authChangePassword))
	s.mux.HandleFunc("POST /v1/auth/invites", s.requireRole("owner", s.createInvite))
	s.mux.HandleFunc("POST /v1/auth/register", s.rateLimit(s.registerWithInvite))
	s.mux.HandleFunc("POST /v1/auth/totp/setup", s.auth(s.totpSetup))
	s.mux.HandleFunc("POST /v1/auth/totp/enable", s.auth(s.totpEnable))
	s.mux.HandleFunc("POST /v1/auth/totp/disable", s.auth(s.totpDisable))

	s.mux.HandleFunc("POST /v1/auth/bridge/redeem", s.rateLimit(s.requireBridge(s.bridgeRedeem)))
	s.mux.HandleFunc("POST /v1/auth/login-url", s.requireRole("admin", s.issueLoginURL))
	s.mux.HandleFunc("GET /v1/auth/methods", s.auth(s.loginMethods))
	s.mux.HandleFunc("PUT /v1/auth/password-mode", s.auth(s.setPasswordMode))

	s.mux.HandleFunc("GET /v1/auth/passkeys", s.auth(s.listPasskeys))
	s.mux.HandleFunc("POST /v1/auth/passkey/register/options", s.auth(s.passkeyRegisterOptions))
	s.mux.HandleFunc("POST /v1/auth/passkey/register/verify", s.auth(s.passkeyRegisterVerify))
	s.mux.HandleFunc("DELETE /v1/auth/passkeys/{id}", s.auth(s.deletePasskey))
	s.mux.HandleFunc("POST /v1/auth/passkey/login/options", s.rateLimit(s.passkeyLoginOptions))
	s.mux.HandleFunc("POST /v1/auth/passkey/login/verify", s.rateLimit(s.passkeyLoginVerify))

	s.mux.HandleFunc("GET /v1/auth/providers", s.requireRole("owner", s.listAuthProviders))
	s.mux.HandleFunc("PUT /v1/auth/providers/{kind}", s.requireRole("owner", s.upsertAuthProvider))
	s.mux.HandleFunc("PATCH /v1/auth/providers/{kind}", s.requireRole("owner", s.upsertAuthProvider))
	s.mux.HandleFunc("POST /v1/auth/providers/{kind}/test", s.requireRole("owner", s.testAuthProvider))
	s.mux.HandleFunc("DELETE /v1/auth/providers/{kind}", s.requireRole("owner", s.deleteAuthProvider))
	s.mux.HandleFunc("GET /v1/auth/identities", s.auth(s.listIdentities))
	s.mux.HandleFunc("DELETE /v1/auth/identities/{id}", s.auth(s.deleteIdentity))
	s.mux.HandleFunc("POST /v1/auth/oauth/{kind}/start", s.rateLimit(s.oauthStart))
	s.mux.HandleFunc("POST /v1/auth/oauth/{kind}/link", s.auth(s.oauthLinkStart))
	s.mux.HandleFunc("POST /v1/auth/oauth/{kind}/callback", s.rateLimit(s.oauthCallback))

	s.mux.HandleFunc("GET /v1/users", s.requireRole("owner", s.listUsers))
	s.mux.HandleFunc("PATCH /v1/users/{id}", s.requireRole("owner", s.updateUser))
	s.mux.HandleFunc("DELETE /v1/users/{id}", s.requireRole("owner", s.deleteUser))

	s.mux.HandleFunc("GET /v1/orgs", s.auth(s.listOrgs))
	s.mux.HandleFunc("POST /v1/orgs", s.auth(s.createOrg))
	s.mux.HandleFunc("POST /v1/auth/switch-org", s.auth(s.switchOrg))
	s.mux.HandleFunc("GET /v1/orgs/{id}", s.auth(s.getOrg))
	s.mux.HandleFunc("PATCH /v1/orgs/{id}", s.auth(s.updateOrg))
	s.mux.HandleFunc("POST /v1/orgs/{id}/logo", s.auth(s.uploadOrgLogo))
	s.mux.HandleFunc("DELETE /v1/orgs/{id}/logo", s.auth(s.deleteOrgLogo))
	s.mux.HandleFunc("DELETE /v1/orgs/{id}", s.auth(s.deleteOrg))
	s.mux.HandleFunc("POST /v1/orgs/{id}/transfer", s.auth(s.transferOrg))
	s.mux.HandleFunc("GET /v1/orgs/{id}/audits", s.auth(s.listOrgAudits))
	s.mux.HandleFunc("GET /v1/orgs/{id}/members", s.auth(s.listMembers))
	s.mux.HandleFunc("PATCH /v1/orgs/{id}/members/{uid}", s.auth(s.updateMemberRole))
	s.mux.HandleFunc("DELETE /v1/orgs/{id}/members/{uid}", s.auth(s.removeMember))
	s.mux.HandleFunc("POST /v1/orgs/{id}/leave", s.auth(s.leaveOrg))
	s.mux.HandleFunc("GET /v1/orgs/{id}/invites", s.auth(s.listOrgInvites))
	s.mux.HandleFunc("POST /v1/orgs/{id}/invites", s.auth(s.createOrgInvite))
	s.mux.HandleFunc("POST /v1/orgs/{id}/invites/{hash}/resend", s.auth(s.resendOrgInvite))
	s.mux.HandleFunc("DELETE /v1/orgs/{id}/invites/{hash}", s.auth(s.revokeOrgInvite))

	s.mux.HandleFunc("GET /v1/nodes", s.requireRole("admin", s.listNodes))
	s.mux.HandleFunc("POST /v1/nodes", s.requireRole("owner", s.createNode))
	s.mux.HandleFunc("POST /v1/nodes/provision", s.requireRole("owner", s.provisionNode))
	s.mux.HandleFunc("GET /v1/nodes/join-command", s.requireRole("admin", s.joinCommand))
	s.mux.HandleFunc("POST /v1/nodes/{id}/test", s.requireRole("admin", s.testNode))
	s.mux.HandleFunc("POST /v1/nodes/{id}/doctor", s.requireRole("admin", s.doctorNode))
	s.mux.HandleFunc("GET /v1/nodes/{id}/exec", s.wsAuth("node", "id", s.nodeExec))
	s.mux.HandleFunc("DELETE /v1/nodes/{id}", s.requireRole("owner", s.deleteNode))

	s.mux.HandleFunc("GET /v1/system/info", s.requireRole("admin", s.systemInfo))
	s.mux.HandleFunc("GET /v1/system/metrics", s.requireRole("admin", s.systemMetrics))
	s.mux.HandleFunc("GET /v1/system/metrics/history", s.requireRole("admin", s.metricsHistory))
	s.mux.HandleFunc("GET /v1/system/stream", s.auth(s.systemStream))
	s.mux.HandleFunc("GET /v1/events/stream", s.auth(s.streamEvents))
	s.mux.HandleFunc("GET /v1/system/logs", s.requireRole("owner", s.systemLogs))
	s.mux.HandleFunc("POST /v1/system/prune", s.requireRole("admin", s.systemPrune))
	s.mux.HandleFunc("POST /v1/system/janitor", s.requireRole("admin", s.systemJanitor))
	s.mux.HandleFunc("GET /v1/system/cleanup", s.requireRole("admin", s.getCleanup))
	s.mux.HandleFunc("PUT /v1/system/cleanup", s.requireRole("owner", s.putCleanup))
	s.mux.HandleFunc("POST /v1/system/cleanup", s.requireRole("admin", s.systemJanitor))
	s.mux.HandleFunc("GET /v1/security/ai", s.requireRole("owner", s.getAIConfig))
	s.mux.HandleFunc("PUT /v1/security/ai", s.requireRole("owner", s.putAIConfig))
	s.mux.HandleFunc("POST /v1/security/ai/test", s.requireRole("owner", s.testAIConfig))
	s.mux.HandleFunc("DELETE /v1/security/ai", s.requireRole("owner", s.deleteAIConfig))
	s.mux.HandleFunc("POST /v1/security/scans", s.requireRole("owner", s.triggerSecurityScan))
	s.mux.HandleFunc("GET /v1/security/scans", s.requireRole("admin", s.listSecurityScans))
	s.mux.HandleFunc("GET /v1/security/warnings", s.requireRole("admin", s.listSecurityWarnings))
	s.mux.HandleFunc("PATCH /v1/security/warnings/{id}", s.requireRole("admin", s.updateSecurityWarning))
	s.mux.HandleFunc("GET /v1/system/doctor", s.requireRole("admin", s.systemDoctor))
	s.mux.HandleFunc("POST /v1/system/update", s.requireRole("owner", s.systemUpdate))
	s.mux.HandleFunc("GET /v1/system/update/status", s.requireRole("admin", s.updateStatus))
	s.mux.HandleFunc("POST /v1/system/update/rollback", s.requireRole("owner", s.updateRollback))
	s.mux.HandleFunc("GET /v1/release/handshake", s.auth(s.releaseHandshake))
	s.mux.HandleFunc("GET /v1/release/prebuild", s.requireBridge(s.releasePrebuild))
	s.mux.HandleFunc("POST /v1/release/prebuild", s.requireBridge(s.releasePrebuild))
	s.mux.HandleFunc("GET /v1/release/status", s.requireRole("admin", s.getReleaseStatus))
	s.mux.HandleFunc("POST /v1/release/check", s.requireRole("owner", s.checkPairedRelease))
	s.mux.HandleFunc("POST /v1/release/lockstep", s.requireRole("owner", s.runLockstepUpdate))
	s.mux.HandleFunc("POST /v1/release/rollback", s.requireRole("owner", s.rollbackPairedRelease))
	s.mux.HandleFunc("GET /v1/release/hook", s.requireRole("owner", s.getDeployHook))
	s.mux.HandleFunc("PUT /v1/release/hook", s.requireRole("owner", s.putDeployHook))
	s.mux.HandleFunc("DELETE /v1/release/hook", s.requireRole("owner", s.deleteDeployHook))
	s.mux.HandleFunc("GET /v1/release/gate", s.requireRole("admin", s.getReleaseGate))
	s.mux.HandleFunc("GET /v1/license", s.requireRole("owner", s.getLicense))
	s.mux.HandleFunc("POST /v1/license", s.requireRole("owner", s.activateLicense))
	s.mux.HandleFunc("DELETE /v1/license", s.requireRole("owner", s.removeLicense))
	s.mux.HandleFunc("GET /v1/enterprise/sso", s.requireRole("owner", s.getEnterpriseSSO))
	s.mux.HandleFunc("PUT /v1/enterprise/sso", s.requireRole("owner", s.putEnterpriseSSO))
	s.mux.HandleFunc("GET /v1/enterprise/rbac", s.requireRole("owner", s.getEnterpriseRBAC))
	s.mux.HandleFunc("PUT /v1/enterprise/rbac", s.requireRole("owner", s.putEnterpriseRBAC))
	s.mux.HandleFunc("GET /v1/enterprise/compliance/export", s.requireRole("owner", s.exportComplianceAudits))
	s.mux.HandleFunc("GET /v1/enterprise/siem", s.requireRole("owner", s.getEnterpriseSIEM))
	s.mux.HandleFunc("PUT /v1/enterprise/siem", s.requireRole("owner", s.putEnterpriseSIEM))
	s.mux.HandleFunc("GET /v1/enterprise/branding", s.auth(s.getEnterpriseBranding))
	s.mux.HandleFunc("PUT /v1/enterprise/branding", s.requireRole("owner", s.putEnterpriseBranding))
	s.mux.HandleFunc("GET /v1/enterprise/quotas/{org}", s.requireRole("admin", s.getEnterpriseQuota))
	s.mux.HandleFunc("PUT /v1/enterprise/quotas/{org}", s.requireRole("owner", s.putEnterpriseQuota))
	s.mux.HandleFunc("PUT /v1/release/gate", s.requireRole("owner", s.putReleaseGate))
	s.mux.HandleFunc("POST /v1/release/approve", s.requireRole("owner", s.approveRelease))
	s.mux.HandleFunc("DELETE /v1/release/approve/{version}", s.requireRole("owner", s.revokeRelease))
	s.mux.HandleFunc("GET /v1/system/export", s.requireRole("owner", s.systemExport))
	s.mux.HandleFunc("POST /v1/system/import", s.requireRole("owner", s.systemImport))
	s.mux.HandleFunc("GET /v1/system/audits", s.requireRole("admin", s.listAudits))
	s.mux.HandleFunc("GET /v1/builders", s.requireRole("admin", s.buildersStatus))
	s.mux.HandleFunc("POST /v1/builders/install", s.requireRole("owner", s.buildersInstall))
	s.mux.HandleFunc("GET /v1/caddy/status", s.requireRole("admin", s.caddyStatus))
	s.mux.HandleFunc("GET /v1/caddy/config", s.requireRole("owner", s.caddyConfig))
	s.mux.HandleFunc("POST /v1/caddy/sync", s.requireRole("admin", s.caddySync))

	s.mux.HandleFunc("GET /v1/keys", s.auth(s.listKeys))
	s.mux.HandleFunc("POST /v1/keys", s.auth(s.createKey))
	s.mux.HandleFunc("DELETE /v1/keys/{id}", s.auth(s.deleteKey))

	s.mux.HandleFunc("GET /v1/providers", s.auth(s.listProviders))
	s.mux.HandleFunc("POST /v1/providers", s.auth(s.createProvider))
	s.mux.HandleFunc("GET /v1/providers/{id}", s.auth(s.getProvider))
	s.mux.HandleFunc("PATCH /v1/providers/{id}", s.auth(s.updateProvider))
	s.mux.HandleFunc("GET /v1/providers/{id}/reveal", s.auth(s.revealProvider))
	s.mux.HandleFunc("DELETE /v1/providers/{id}", s.auth(s.deleteProvider))
	s.mux.HandleFunc("POST /v1/providers/{id}/test", s.auth(s.testProvider))
	s.mux.HandleFunc("GET /v1/providers/{id}/repos", s.auth(s.providerRepos))
	s.mux.HandleFunc("GET /v1/providers/{id}/branches", s.auth(s.providerBranches))
	s.mux.HandleFunc("POST /v1/git/github/manifest", s.auth(s.githubManifest))
	s.mux.HandleFunc("GET /v1/git/github/callback", s.githubCallback)
	s.mux.HandleFunc("POST /v1/webhooks/git/{id}", s.rateLimit(s.gitWebhook))
	s.mux.HandleFunc("POST /v1/hooks/{token}", s.rateLimit(s.deployHook))
	s.mux.HandleFunc("POST /v1/hooks/{token}/upload", s.rateLimit(s.uploadHook))

	s.mux.HandleFunc("GET /v1/docker/overview", s.requireRole("admin", s.dockerOverview))
	s.mux.HandleFunc("GET /v1/docker/containers", s.requireRole("admin", s.dockerContainers))
	s.mux.HandleFunc("GET /v1/docker/images", s.requireRole("admin", s.dockerImages))
	s.mux.HandleFunc("GET /v1/docker/volumes", s.requireRole("admin", s.dockerVolumes))
	s.mux.HandleFunc("GET /v1/docker/networks", s.requireRole("admin", s.dockerNetworks))
	s.mux.HandleFunc("POST /v1/docker/prune", s.requireRole("admin", s.dockerPrune))

	s.mux.HandleFunc("POST /v1/blueprints/preview", s.auth(s.previewBlueprint))
	s.mux.HandleFunc("POST /v1/blueprints/deploy", s.auth(s.deployBlueprint))

	s.mux.HandleFunc("GET /v1/monitor/overview", s.requireRole("admin", s.monitorOverview))
	s.mux.HandleFunc("GET /v1/monitor/thresholds", s.requireRole("admin", s.getThresholds))
	s.mux.HandleFunc("PUT /v1/monitor/thresholds", s.requireRole("admin", s.putThresholds))
	s.mux.HandleFunc("GET /v1/monitor/uptime/{id}", s.auth(s.monitorUptime))
	s.mux.HandleFunc("GET /v1/monitor/alerts", s.requireRole("admin", s.monitorAlerts))

	s.mux.HandleFunc("GET /v1/services", s.auth(s.listServices))
	s.mux.HandleFunc("POST /v1/services", s.auth(s.createService))
	s.mux.HandleFunc("GET /v1/services/{id}", s.auth(s.getService))
	s.mux.HandleFunc("PATCH /v1/services/{id}", s.auth(s.updateService))
	s.mux.HandleFunc("DELETE /v1/services/{id}", s.auth(s.deleteService))
	s.mux.HandleFunc("POST /v1/services/{id}/deploy", s.auth(s.deployService))
	s.mux.HandleFunc("POST /v1/services/{id}/upgrade/preflight", s.auth(s.upgradePreflight))
	s.mux.HandleFunc("POST /v1/services/{id}/upgrade", s.auth(s.upgradeService))
	s.mux.HandleFunc("POST /v1/services/{id}/detect", s.auth(s.detectService))
	s.mux.HandleFunc("POST /v1/services/{id}/start", s.auth(s.serviceAction("start")))
	s.mux.HandleFunc("POST /v1/services/{id}/stop", s.auth(s.serviceAction("stop")))
	s.mux.HandleFunc("POST /v1/services/{id}/restart", s.auth(s.serviceAction("restart")))
	s.mux.HandleFunc("GET /v1/databases/versions", s.auth(s.listDatabaseVersions))
	s.mux.HandleFunc("GET /v1/services/{id}/connection", s.auth(s.serviceConnection))
	s.mux.HandleFunc("PATCH /v1/services/{id}/access", s.auth(s.updateServiceAccess))
	s.mux.HandleFunc("PATCH /v1/services/{id}/database-domain", s.auth(s.updateDatabaseDomain))
	s.mux.HandleFunc("DELETE /v1/services/{id}/database-domain", s.auth(s.deleteDatabaseDomain))
	s.mux.HandleFunc("GET /v1/services/{id}/logs", s.auth(s.serviceLogs))
	s.mux.HandleFunc("/v1/services/{id}/preview-proxy", s.auth(s.servicePreviewProxy))
	s.mux.HandleFunc("/v1/services/{id}/preview-proxy/{rest...}", s.auth(s.servicePreviewProxy))
	s.mux.HandleFunc("POST /v1/projects/{id}/deploy", s.auth(s.deployService))
	s.mux.HandleFunc("POST /v1/projects/{id}/start", s.auth(s.serviceAction("start")))
	s.mux.HandleFunc("POST /v1/projects/{id}/stop", s.auth(s.serviceAction("stop")))
	s.mux.HandleFunc("POST /v1/projects/{id}/restart", s.auth(s.serviceAction("restart")))
	s.mux.HandleFunc("GET /v1/projects/{id}/logs", s.auth(s.serviceLogs))
	s.mux.HandleFunc("GET /v1/services/{id}/exec", s.wsAuth("exec", "id", s.serviceExec))
	s.mux.HandleFunc("GET /v1/services/{id}/console", s.wsAuth("console", "id", s.serviceConsole))
	s.mux.HandleFunc("GET /v1/services/{id}/stats", s.auth(s.serviceStats))
	s.mux.HandleFunc("GET /v1/services/{id}/metrics", s.auth(s.serviceMetrics))
	s.mux.HandleFunc("POST /v1/services/{id}/query", s.auth(s.serviceQuery))
	s.mux.HandleFunc("POST /v1/services/{id}/backup", s.auth(s.backupService))
	s.mux.HandleFunc("POST /v1/services/{id}/rollback/{job}", s.auth(s.rollbackService))
	s.mux.HandleFunc("GET /v1/services/{id}/builds", s.auth(s.listServiceBuilds))
	s.mux.HandleFunc("POST /v1/services/{id}/builds/{job}/activate", s.auth(s.activateServiceBuild))
	s.mux.HandleFunc("POST /v1/services/{id}/builds/{job}/pin", s.auth(s.pinServiceBuild))
	s.mux.HandleFunc("PATCH /v1/services/{id}/builds/retention", s.auth(s.updateBuildRetention))
	s.mux.HandleFunc("POST /v1/services/{id}/hook", s.auth(s.rotateHook))
	s.mux.HandleFunc("POST /v1/services/{id}/clone", s.auth(s.cloneService))
	s.mux.HandleFunc("POST /v1/services/{id}/move", s.auth(s.moveService))
	s.mux.HandleFunc("POST /v1/services/{id}/magicdomain", s.auth(s.assignMagicDomain))
	s.mux.HandleFunc("GET /v1/services/{id}/workflow", s.auth(s.serviceWorkflow))

	s.mux.HandleFunc("GET /v1/envs", s.auth(s.listEnvs))
	s.mux.HandleFunc("POST /v1/envs", s.auth(s.upsertEnv))
	s.mux.HandleFunc("POST /v1/envs/bulk", s.auth(s.bulkEnvs))
	s.mux.HandleFunc("GET /v1/envs/{id}/reveal", s.auth(s.revealEnv))
	s.mux.HandleFunc("DELETE /v1/envs/{id}", s.auth(s.deleteEnv))

	s.mux.HandleFunc("GET /v1/domains", s.auth(s.listDomains))
	s.mux.HandleFunc("POST /v1/domains", s.auth(s.createDomain))
	s.mux.HandleFunc("GET /v1/domains/{id}", s.auth(s.getDomain))
	s.mux.HandleFunc("DELETE /v1/domains/{id}", s.auth(s.deleteDomain))
	s.mux.HandleFunc("POST /v1/domains/{id}/verify", s.auth(s.verifyDomain))
	s.mux.HandleFunc("POST /v1/domains/{id}/tls", s.auth(s.updateDomainTLS))
	s.mux.HandleFunc("POST /v1/domains/{id}/tls/retry", s.auth(s.retryDomainTLS))
	s.mux.HandleFunc("POST /v1/dns/check", s.requireRole("developer", s.dnsCheck))
	s.mux.HandleFunc("GET /v1/domains/{id}/logs", s.auth(s.domainLogs))

	s.mux.HandleFunc("GET /v1/rules", s.auth(s.listRules))
	s.mux.HandleFunc("POST /v1/rules", s.auth(s.createRule))
	s.mux.HandleFunc("PUT /v1/rules/{id}", s.auth(s.updateRule))
	s.mux.HandleFunc("GET /v1/rules/{id}/reveal", s.auth(s.revealRule))
	s.mux.HandleFunc("DELETE /v1/rules/{id}", s.auth(s.deleteRule))

	s.mux.HandleFunc("GET /v1/mounts", s.auth(s.listMounts))
	s.mux.HandleFunc("POST /v1/mounts", s.auth(s.createMount))
	s.mux.HandleFunc("DELETE /v1/mounts/{id}", s.auth(s.deleteMount))
	s.mux.HandleFunc("GET /v1/mounts/{id}/archive", s.auth(s.exportMountArchive))
	s.mux.HandleFunc("POST /v1/mounts/{id}/archive", s.auth(s.importMountArchive))
	s.mux.HandleFunc("GET /v1/files", s.requireRole("owner", s.listFiles))
	s.mux.HandleFunc("GET /v1/files/content", s.requireRole("owner", s.readFile))
	s.mux.HandleFunc("PUT /v1/files/content", s.requireRole("owner", s.writeFile))
	s.mux.HandleFunc("DELETE /v1/files", s.requireRole("owner", s.deleteFile))
	s.mux.HandleFunc("POST /v1/files/chmod", s.requireRole("owner", s.chmodFile))

	s.mux.HandleFunc("GET /v1/schedules", s.auth(s.listSchedules))
	s.mux.HandleFunc("POST /v1/schedules", s.auth(s.createSchedule))
	s.mux.HandleFunc("PATCH /v1/schedules/{id}", s.auth(s.updateSchedule))
	s.mux.HandleFunc("DELETE /v1/schedules/{id}", s.auth(s.deleteSchedule))
	s.mux.HandleFunc("POST /v1/schedules/{id}/trigger", s.auth(s.triggerSchedule))

	s.mux.HandleFunc("GET /v1/backups/schedules", s.auth(s.listBackupSchedules))
	s.mux.HandleFunc("POST /v1/backups/schedules", s.auth(s.createSchedule))
	s.mux.HandleFunc("DELETE /v1/backups/schedules/{id}", s.auth(s.deleteSchedule))
	s.mux.HandleFunc("GET /v1/backups/runs", s.auth(s.listBackupRuns))
	s.mux.HandleFunc("GET /v1/backups/catalog", s.requireRole("admin", s.backupCatalog))
	s.mux.HandleFunc("POST /v1/backups/analyze", s.requireRole("admin", s.backupAnalyze))
	s.mux.HandleFunc("POST /v1/backups/restore", s.requireRole("admin", s.backupRestoreSafe))
	s.mux.HandleFunc("GET /v1/shield/status", s.requireRole("owner", s.shieldStatus))
	s.mux.HandleFunc("GET /v1/shield/policy", s.requireRole("owner", s.getShieldPolicy))
	s.mux.HandleFunc("PUT /v1/shield/policy", s.requireRole("owner", s.putShieldPolicy))
	s.mux.HandleFunc("POST /v1/shield/confirm", s.requireRole("owner", s.confirmShieldPolicy))
	s.mux.HandleFunc("GET /v1/shield/rules", s.requireRole("owner", s.listShieldRules))
	s.mux.HandleFunc("POST /v1/shield/rules", s.requireRole("owner", s.createShieldRule))
	s.mux.HandleFunc("PATCH /v1/shield/rules/{id}", s.requireRole("owner", s.updateShieldRule))
	s.mux.HandleFunc("DELETE /v1/shield/rules/{id}", s.requireRole("owner", s.deleteShieldRule))
	s.mux.HandleFunc("GET /v1/shield/bans", s.requireRole("owner", s.listShieldBans))
	s.mux.HandleFunc("POST /v1/shield/bans", s.requireRole("owner", s.createShieldBan))
	s.mux.HandleFunc("DELETE /v1/shield/bans/{ip}", s.requireRole("owner", s.deleteShieldBan))
	s.mux.HandleFunc("GET /v1/shield/lists", s.requireRole("owner", s.getShieldLists))
	s.mux.HandleFunc("PUT /v1/shield/lists", s.requireRole("owner", s.putShieldLists))
	s.mux.HandleFunc("GET /v1/shield/ports", s.requireRole("owner", s.shieldPorts))
	s.mux.HandleFunc("GET /v1/shield/telemetry", s.requireRole("owner", s.shieldTelemetry))
	s.mux.HandleFunc("GET /v1/shield/protection", s.requireRole("owner", s.getShieldProtection))
	s.mux.HandleFunc("PUT /v1/shield/protection", s.requireRole("owner", s.putShieldProtection))
	s.mux.HandleFunc("GET /v1/shield/lockouts", s.requireRole("owner", s.listShieldLockouts))
	s.mux.HandleFunc("POST /v1/shield/lockouts/unlock", s.requireRole("owner", s.unlockShieldTarget))
	s.mux.HandleFunc("DELETE /v1/shield/lockouts/{target}", s.requireRole("owner", s.deleteShieldLockout))
	s.mux.HandleFunc("POST /v1/shield/ssh-failure", s.requireRole("owner", s.recordSSHFailure))
	s.mux.HandleFunc("GET /v1/jobs", s.auth(s.listJobs))
	s.mux.HandleFunc("GET /v1/jobs/config", s.requireRole("admin", s.getJobsConfig))
	s.mux.HandleFunc("PUT /v1/jobs/config", s.requireRole("owner", s.putJobsConfig))
	s.mux.HandleFunc("GET /v1/jobs/{id}", s.auth(s.getJob))
	s.mux.HandleFunc("GET /v1/jobs/{id}/logs", s.auth(s.getJobLogs))
	s.mux.HandleFunc("POST /v1/jobs/{id}/retry", s.auth(s.retryJob))
	s.mux.HandleFunc("GET /v1/jobs/{id}/stream", s.auth(s.streamJob))
	s.mux.HandleFunc("POST /v1/jobs/{id}/cancel", s.auth(s.cancelJob))
	s.mux.HandleFunc("POST /v1/jobs/{id}/restore", s.auth(s.restoreJob))
	s.mux.HandleFunc("POST /v1/jobs/{id}/verify", s.auth(s.verifyJob))
	s.mux.HandleFunc("POST /v1/backups/runs/{id}/restore", s.auth(s.restoreJob))
	s.mux.HandleFunc("POST /v1/backups/runs/{id}/verify", s.auth(s.verifyJob))
	s.mux.HandleFunc("GET /v1/backups/runs/{id}/download", s.auth(s.downloadBackupRun))

	s.mux.HandleFunc("GET /v1/email/config", s.auth(s.getEmailConfig))
	s.mux.HandleFunc("PUT /v1/email/config", s.auth(s.putEmailConfig))
	s.mux.HandleFunc("POST /v1/email/test", s.auth(s.sendTestEmail))
	s.mux.HandleFunc("GET /v1/email/preferences", s.auth(s.getEmailPreferences))
	s.mux.HandleFunc("PUT /v1/email/preferences", s.auth(s.putEmailPreferences))
	s.mux.HandleFunc("GET /v1/email/logs", s.auth(s.listEmailLogs))
	s.mux.HandleFunc("POST /v1/email/logs/{id}/retry", s.auth(s.retryEmailLog))
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	return json.NewDecoder(http.MaxBytesReader(w, r.Body, 2<<20)).Decode(dst)
}

func delResp(w http.ResponseWriter, err error) {
	if errors.Is(err, core.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "internal server error", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
