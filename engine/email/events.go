package email

import (
	"net/mail"
	"strings"
)

// Canonical workflow event identifiers.
const (
	EventTest            = "system.test"
	EventTeamInvite      = "team.invite"
	EventTeamRoleUpdated = "team.role_updated"
	EventTeamRemoved     = "team.member_removed"

	EventAuthPasswordReset = "auth.password_reset"
	EventAuthVerification  = "auth.verification"
	EventAuthMFAChanged    = "auth.mfa_changed"
	EventAuthBruteForce    = "auth.bruteforce"

	EventDeployFailed     = "deploy.failed"
	EventDeploySucceeded  = "deploy.succeeded"
	EventContainerCrashed = "container.crashed"

	EventBackupFailed    = "backup.failed"
	EventBackupSucceeded = "backup.succeeded"
	EventDBLifecycle     = "database.lifecycle"

	EventTLSFailed   = "tls.failed"
	EventTLSExpiring = "tls.expiring"
	EventDNSMismatch = "dns.mismatch"

	EventHostResourceHigh = "host.resource_high"
	EventFirewallRollback = "firewall.rollback"
	EventMigrationStatus  = "migration.status"
)

type EventDefinition struct {
	EventType      string `json:"event_type"`
	Category       string `json:"category"`
	Label          string `json:"label"`
	Description    string `json:"description"`
	DefaultEnabled bool   `json:"default_enabled"`
}

var eventCatalog = []EventDefinition{
	// Team
	{EventType: EventTeamInvite, Category: "Team", Label: "Member invites", Description: "Email accept links when inviting members.", DefaultEnabled: true},
	{EventType: EventTeamRoleUpdated, Category: "Team", Label: "Role updated", Description: "Notify members when their org role changes.", DefaultEnabled: true},
	{EventType: EventTeamRemoved, Category: "Team", Label: "Member removed", Description: "Notify members when removed from an org.", DefaultEnabled: true},

	// Auth
	{EventType: EventAuthPasswordReset, Category: "Auth", Label: "Password reset", Description: "Account recovery and password reset links.", DefaultEnabled: true},
	{EventType: EventAuthVerification, Category: "Auth", Label: "Email verification", Description: "Verification and magic sign-in links.", DefaultEnabled: true},
	{EventType: EventAuthMFAChanged, Category: "Auth", Label: "MFA and passkey changes", Description: "Alert when 2FA or passkeys are added or removed.", DefaultEnabled: true},
	{EventType: EventAuthBruteForce, Category: "Auth", Label: "Brute-force lockouts", Description: "Alert on account cooldowns and bans.", DefaultEnabled: true},

	// Workloads
	{EventType: EventDeployFailed, Category: "Workloads", Label: "Deployment failed", Description: "Failure summary with direct log link.", DefaultEnabled: true},
	{EventType: EventDeploySucceeded, Category: "Workloads", Label: "Deployment succeeded", Description: "Confirmation when a deploy finishes.", DefaultEnabled: false},
	{EventType: EventContainerCrashed, Category: "Workloads", Label: "Container crashed", Description: "Unexpected container exit, restart, or OOM.", DefaultEnabled: true},

	// Backups
	{EventType: EventBackupFailed, Category: "Backups", Label: "Backup failed", Description: "Alert when backup or verification fails.", DefaultEnabled: true},
	{EventType: EventBackupSucceeded, Category: "Backups", Label: "Backup succeeded", Description: "Summary after backup completion.", DefaultEnabled: false},
	{EventType: EventDBLifecycle, Category: "Backups", Label: "Restore and upgrades", Description: "Database restore or major version upgrade status.", DefaultEnabled: true},

	// Domains
	{EventType: EventTLSFailed, Category: "Domains", Label: "TLS issuance failed", Description: "Certificate issuance or renewal errors.", DefaultEnabled: true},
	{EventType: EventTLSExpiring, Category: "Domains", Label: "TLS expiring soon", Description: "Warning before certificate expiration.", DefaultEnabled: true},
	{EventType: EventDNSMismatch, Category: "Domains", Label: "DNS or CAA mismatch", Description: "Domain verification or CAA policy blocks.", DefaultEnabled: true},

	// Host
	{EventType: EventHostResourceHigh, Category: "Host", Label: "Resource thresholds", Description: "High CPU, memory, or disk warnings.", DefaultEnabled: true},
	{EventType: EventFirewallRollback, Category: "Host", Label: "Firewall rollback", Description: "Unconfirmed firewall deadman revert alerts.", DefaultEnabled: true},
	{EventType: EventMigrationStatus, Category: "Host", Label: "Live migration", Description: "Server migration completion or failure.", DefaultEnabled: true},
}

var eventIndex = func() map[string]EventDefinition {
	m := make(map[string]EventDefinition, len(eventCatalog))
	for _, ev := range eventCatalog {
		m[ev.EventType] = ev
	}
	return m
}()

func Catalog() []EventDefinition {
	out := make([]EventDefinition, len(eventCatalog))
	copy(out, eventCatalog)
	return out
}

func LookupEvent(eventType string) (EventDefinition, bool) {
	ev, ok := eventIndex[eventType]
	return ev, ok
}

func DefaultEnabled(eventType string) bool {
	if ev, ok := eventIndex[eventType]; ok {
		return ev.DefaultEnabled
	}
	return false
}

func MaskAPIKey(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if len(s) <= 8 {
		return "••••••••"
	}
	prefix := s[:6]
	suffix := s[len(s)-4:]
	return prefix + "••••" + suffix
}

func NormalizeEmail(raw string) (string, bool) {
	s := strings.TrimSpace(raw)
	if s == "" || strings.ContainsAny(s, "\r\n\x00") {
		return "", false
	}
	addr, err := mail.ParseAddress(s)
	if err != nil || !strings.Contains(addr.Address, "@") {
		return "", false
	}
	return strings.ToLower(addr.Address), true
}

func FormatFrom(fromName, fromEmail string) string {
	email, ok := NormalizeEmail(fromEmail)
	if !ok {
		return ""
	}
	name := strings.TrimSpace(strings.NewReplacer("\r", " ", "\n", " ", `"`, "", "<", "", ">", "").Replace(fromName))
	if name == "" {
		return email
	}
	return name + " <" + email + ">"
}
