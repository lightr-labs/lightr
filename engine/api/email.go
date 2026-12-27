package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/email"
	"engine/notify"
)

func (s *Server) emailSvc() *email.Service {
	return s.d.Email
}

func (s *Server) resolveEmailOrgScope(r *http.Request, requested string) (orgID string, ok bool) {
	p, _ := currentPrincipal(r.Context())
	oid := strings.TrimSpace(requested)
	if oid == "" {
		oid = strings.TrimSpace(r.URL.Query().Get("org_id"))
	}
	if oid == "" {
		if s.isPlatformOwner(p) {
			return "", true
		}
		if p.orgID != "" && s.hasOrgAccess(r.Context(), p, p.orgID, "admin") {
			return p.orgID, true
		}
		return "", false
	}
	if !s.hasOrgAccess(r.Context(), p, oid, "admin") {
		return "", false
	}
	return oid, true
}

func (s *Server) buildEmailConfigDTO(ctx context.Context, orgID string) (map[string]any, error) {
	es := s.emailSvc()
	if es == nil {
		return map[string]any{
			"provider":       "resend",
			"enabled":        false,
			"configured":     false,
			"has_api_key":    false,
			"api_key_masked": "",
			"from_name":      "lightr",
			"from_email":     "",
			"reply_to":       "",
			"org_id":         orgID,
		}, nil
	}
	rc, configured, err := es.EffectiveConfig(ctx, orgID)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"provider":       rc.Provider,
		"enabled":        rc.Enabled,
		"configured":     configured,
		"has_api_key":    rc.APIKey != "",
		"api_key_masked": email.MaskAPIKey(rc.APIKey),
		"from_name":      rc.FromName,
		"from_email":     rc.FromEmail,
		"reply_to":       rc.ReplyTo,
		"org_id":         orgID,
		"updated_at":     rc.UpdatedAt,
	}, nil
}

func (s *Server) getEmailConfig(w http.ResponseWriter, r *http.Request) {
	orgID, ok := s.resolveEmailOrgScope(r, "")
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	dto, err := s.buildEmailConfigDTO(r.Context(), orgID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load email config", err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) putEmailConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrgID     string `json:"org_id"`
		Enabled   bool   `json:"enabled"`
		APIKey    string `json:"api_key"`
		FromName  string `json:"from_name"`
		FromEmail string `json:"from_email"`
		ReplyTo   string `json:"reply_to"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	orgID, ok := s.resolveEmailOrgScope(r, req.OrgID)
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	fromEmail := ""
	if strings.TrimSpace(req.FromEmail) != "" {
		norm, valid := email.NormalizeEmail(req.FromEmail)
		if !valid {
			writeErr(w, http.StatusBadRequest, "invalid from_email address")
			return
		}
		fromEmail = norm
	}
	replyTo := ""
	if strings.TrimSpace(req.ReplyTo) != "" {
		norm, valid := email.NormalizeEmail(req.ReplyTo)
		if !valid {
			writeErr(w, http.StatusBadRequest, "invalid reply_to address")
			return
		}
		replyTo = norm
	}
	cfgID := core.EmailConfigIDForOrg(orgID)
	existing, err := s.d.DB.GetEmailConfigExact(r.Context(), cfgID)
	if err != nil && !errors.Is(err, core.ErrNotFound) {
		safeErr(w, http.StatusInternalServerError, "failed to read email config", err)
		return
	}
	apiKeyEnc := ""
	endpoint := ""
	createdAt := ""
	if existing != nil {
		apiKeyEnc = existing.APIKeyEnc
		endpoint = existing.Endpoint
		createdAt = existing.CreatedAt
	}
	if rawKey := strings.TrimSpace(req.APIKey); rawKey != "" {
		enc, encErr := s.d.Cipher.Encrypt(rawKey, crypto.AAD("email_configs", "api_key_enc", cfgID))
		if encErr != nil {
			safeErr(w, http.StatusInternalServerError, "failed to encrypt api key", encErr)
			return
		}
		apiKeyEnc = enc
	}
	if req.Enabled && (apiKeyEnc == "" || fromEmail == "") {
		writeErr(w, http.StatusBadRequest, "api_key and from_email are required when enabling email")
		return
	}
	fromName := strings.TrimSpace(req.FromName)
	if fromName == "" {
		fromName = "lightr"
	}
	cfg := &core.EmailConfig{
		ID:        cfgID,
		OrgID:     orgID,
		Provider:  "resend",
		APIKeyEnc: apiKeyEnc,
		FromName:  fromName,
		FromEmail: fromEmail,
		ReplyTo:   replyTo,
		Endpoint:  endpoint,
		Enabled:   req.Enabled,
		CreatedAt: createdAt,
	}
	if err := s.d.DB.UpsertEmailConfig(r.Context(), cfg); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save email config", err)
		return
	}
	dto, err := s.buildEmailConfigDTO(r.Context(), orgID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load email config", err)
		return
	}
	writeJSON(w, http.StatusOK, dto)
}

func (s *Server) sendTestEmail(w http.ResponseWriter, r *http.Request) {
	es := s.emailSvc()
	if es == nil {
		writeErr(w, http.StatusServiceUnavailable, "email service unavailable")
		return
	}
	var req struct {
		OrgID string `json:"org_id"`
		To    string `json:"to"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	orgID, ok := s.resolveEmailOrgScope(r, req.OrgID)
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	to, valid := email.NormalizeEmail(req.To)
	if !valid {
		writeErr(w, http.StatusBadRequest, "valid recipient email is required")
		return
	}
	rc, configured, err := es.EffectiveConfig(r.Context(), orgID)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to load email config", err)
		return
	}
	if !configured {
		writeErr(w, http.StatusBadRequest, "save a Resend API key and from email before sending a test")
		return
	}
	orgName := "System"
	if orgID != "" {
		if org, oErr := s.d.DB.GetOrg(r.Context(), orgID); oErr == nil && org != nil {
			orgName = org.Name
		}
	}
	logRow, sendErr := es.SendNow(r.Context(), email.SendRequest{
		OrgID:       orgID,
		EventType:   email.EventTest,
		To:          to,
		Subject:     "lightr test email",
		BypassPrefs: true,
		Template: email.TemplateData{
			OrgName:     orgName,
			Preheader:   "Resend email delivery is working.",
			Title:       "Test email delivered",
			Summary:     "Your Resend integration is configured and able to deliver transactional emails from lightr.",
			ActionLabel: "Open panel",
			ActionURL:   s.uiOrigin(r.Context()),
			Details: []email.DetailRow{
				{Label: "Provider", Value: rc.Provider},
				{Label: "From", Value: email.FormatFrom(rc.FromName, rc.FromEmail)},
				{Label: "Recipient", Value: to},
			},
		},
	})
	if sendErr != nil {
		writeJSON(w, http.StatusBadGateway, map[string]any{
			"status":     "failed",
			"error":      sendErr.Error(),
			"log":        logRow,
		})
		return
	}
	status := "failed"
	msgID := ""
	lastErr := ""
	if logRow != nil {
		status = logRow.Status
		msgID = logRow.ProviderMessageID
		lastErr = logRow.LastError
	}
	code := http.StatusOK
	if status != "sent" {
		code = http.StatusBadGateway
	}
	writeJSON(w, code, map[string]any{
		"status":     status,
		"message_id": msgID,
		"error":      lastErr,
		"log":        logRow,
	})
}

func (s *Server) getEmailPreferences(w http.ResponseWriter, r *http.Request) {
	orgID, ok := s.resolveEmailOrgScope(r, "")
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	es := s.emailSvc()
	prefMap := map[string]bool{}
	if es != nil {
		if rc, _, err := es.EffectiveConfig(r.Context(), orgID); err == nil {
			prefMap = rc.Prefs
		}
	}
	cat := email.Catalog()
	events := make([]map[string]any, 0, len(cat))
	for _, ev := range cat {
		en := ev.DefaultEnabled
		if v, exists := prefMap[ev.EventType]; exists {
			en = v
		}
		events = append(events, map[string]any{
			"event_type":      ev.EventType,
			"category":        ev.Category,
			"label":           ev.Label,
			"description":     ev.Description,
			"default_enabled": ev.DefaultEnabled,
			"enabled":         en,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"org_id": orgID, "events": events})
}

func (s *Server) putEmailPreferences(w http.ResponseWriter, r *http.Request) {
	var req struct {
		OrgID       string          `json:"org_id"`
		Preferences map[string]bool `json:"preferences"`
	}
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid json")
		return
	}
	orgID, ok := s.resolveEmailOrgScope(r, req.OrgID)
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	clean := make(map[string]bool, len(req.Preferences))
	for k, v := range req.Preferences {
		if _, known := email.LookupEvent(k); !known {
			writeErr(w, http.StatusBadRequest, "unknown event type: "+k)
			return
		}
		clean[k] = v
	}
	cfgID := core.EmailConfigIDForOrg(orgID)
	if _, err := s.d.DB.GetEmailConfigExact(r.Context(), cfgID); errors.Is(err, core.ErrNotFound) {
		seed := &core.EmailConfig{
			ID:       cfgID,
			OrgID:    orgID,
			Provider: "resend",
			FromName: "lightr",
			Enabled:  false,
		}
		if err := s.d.DB.UpsertEmailConfig(r.Context(), seed); err != nil {
			safeErr(w, http.StatusInternalServerError, "failed to initialize email config", err)
			return
		}
	}
	if err := s.d.DB.UpsertEmailPreferences(r.Context(), cfgID, clean); err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to save email preferences", err)
		return
	}
	s.getEmailPreferences(w, r)
}

func (s *Server) listEmailLogs(w http.ResponseWriter, r *http.Request) {
	orgID, ok := s.resolveEmailOrgScope(r, "")
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	pp := ParsePage(r, 25, map[string]bool{"created_at": true}, "created_at")
	offset := (pp.Page - 1) * pp.Limit
	rows, total, err := s.d.DB.ListEmailLogs(r.Context(), orgID, pp.Status, pp.Query, pp.Limit, offset)
	if err != nil {
		safeErr(w, http.StatusInternalServerError, "failed to list email logs", err)
		return
	}
	if rows == nil {
		rows = []core.EmailLog{}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"logs":  rows,
		"total": total,
		"pagination": map[string]any{
			"page":  pp.Page,
			"limit": pp.Limit,
			"total": total,
		},
	})
}

func (s *Server) retryEmailLog(w http.ResponseWriter, r *http.Request) {
	es := s.emailSvc()
	if es == nil {
		writeErr(w, http.StatusServiceUnavailable, "email service unavailable")
		return
	}
	orgID, ok := s.resolveEmailOrgScope(r, "")
	if !ok {
		writeErr(w, http.StatusForbidden, "admin role required")
		return
	}
	row, err := es.RetryLog(r.Context(), orgID, r.PathValue("id"))
	if errors.Is(err, core.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "email log not found")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, row)
}

// --- Workflow dispatch helpers (never fail parent actions) ---

func (s *Server) orgInviteURL(ctx context.Context, rawToken, targetEmail string) string {
	base := strings.TrimRight(s.uiOrigin(ctx), "/")
	q := url.Values{}
	q.Set("invite", rawToken)
	if strings.TrimSpace(targetEmail) != "" {
		q.Set("email", strings.TrimSpace(targetEmail))
	}
	return base + "/login?" + q.Encode()
}

func (s *Server) sendOrgInviteEmail(ctx context.Context, orgID, recipient, role, inviterName, rawToken, expiresAt string) (status, errMsg, logID string) {
	es := s.emailSvc()
	if es == nil || strings.TrimSpace(recipient) == "" {
		return "skipped", "", ""
	}
	orgName := "lightr"
	if org, err := s.d.DB.GetOrg(ctx, orgID); err == nil && org != nil {
		orgName = org.Name
	}
	acceptURL := s.orgInviteURL(ctx, rawToken, recipient)
	row, err := es.SendNow(ctx, email.SendRequest{
		OrgID:      orgID,
		EventType:  email.EventTeamInvite,
		To:         recipient,
		Subject:    fmt.Sprintf("You are invited to join %s on lightr", orgName),
		LogSkipped: true,
		Template: email.TemplateData{
			OrgName:     orgName,
			Preheader:   fmt.Sprintf("Join %s as %s.", orgName, role),
			Title:       fmt.Sprintf("Join %s", orgName),
			Summary:     fmt.Sprintf("%s invited you to join %s on lightr.", inviterName, orgName),
			ActionLabel: "Accept invite",
			ActionURL:   acceptURL,
			Details: []email.DetailRow{
				{Label: "Organization", Value: orgName},
				{Label: "Role", Value: role},
				{Label: "Invited by", Value: inviterName},
				{Label: "Expires", Value: expiresAt},
			},
			FooterNote: "If you were not expecting this invitation, you can safely ignore this email.",
		},
	})
	if row != nil {
		return row.Status, row.LastError, row.ID
	}
	if err != nil {
		return "failed", err.Error(), ""
	}
	return "skipped", "", ""
}

func (s *Server) recipientEmailsForOrg(ctx context.Context, orgID string, minRole string) []string {
	seen := map[string]struct{}{}
	var out []string
	add := func(raw string) {
		em, ok := email.NormalizeEmail(raw)
		if !ok {
			return
		}
		if _, dup := seen[em]; dup {
			return
		}
		seen[em] = struct{}{}
		out = append(out, em)
	}
	if orgID != "" {
		if members, err := s.d.DB.ListMembers(ctx, orgID); err == nil {
			for _, m := range members {
				if roleRank(m.Role) >= roleRank(minRole) {
					add(m.Email)
				}
			}
		}
	}
	if len(out) == 0 {
		if users, err := s.d.DB.ListUsers(ctx); err == nil {
			for _, u := range users {
				if u.Role == "owner" && !u.Disabled {
					add(u.Email)
				}
			}
		}
	}
	return out
}

func (s *Server) queueAlertEmails(ctx context.Context, orgID, eventType, subject string, tmpl email.TemplateData, recipients []string) {
	es := s.emailSvc()
	if es == nil || len(recipients) == 0 {
		return
	}
	for _, to := range recipients {
		_, _ = es.Enqueue(ctx, email.SendRequest{
			OrgID:     orgID,
			EventType: eventType,
			To:        to,
			Subject:   subject,
			Template:  tmpl,
		})
	}
}

func (s *Server) handleNotifyForEmail(evt notify.Event) {
	es := s.emailSvc()
	if es == nil {
		return
	}
	ctx := context.Background()
	orgID := ""
	svcID := ""
	if evt.Meta != nil {
		if v, ok := evt.Meta["org_id"].(string); ok {
			orgID = v
		}
		if v, ok := evt.Meta["service_id"].(string); ok {
			svcID = v
		}
	}
	if orgID == "" && svcID != "" {
		orgID = s.orgIDForService(ctx, svcID)
	}
	emailType := ""
	switch evt.Type {
	case notify.DeployFailed:
		if strings.HasPrefix(evt.Title, "Major upgrade") {
			emailType = email.EventDBLifecycle
		} else {
			emailType = email.EventDeployFailed
		}
	case notify.DeploySuccess:
		if strings.HasPrefix(evt.Title, "Major upgrade") {
			emailType = email.EventDBLifecycle
		} else {
			emailType = email.EventDeploySucceeded
		}
	case notify.ContainerCrashed, notify.ContainerOOM:
		emailType = email.EventContainerCrashed
	case notify.BackupFailed:
		emailType = email.EventBackupFailed
	case notify.BackupSuccess:
		emailType = email.EventBackupSucceeded
	case notify.DiskHigh, "threshold.breach":
		emailType = email.EventHostResourceHigh
	case "ssl.expiring":
		emailType = email.EventTLSExpiring
	case notify.BruteForce, notify.AccountLocked:
		emailType = email.EventAuthBruteForce
	default:
		return
	}
	recipients := s.recipientEmailsForOrg(ctx, orgID, "admin")
	if len(recipients) == 0 {
		return
	}
	var actionURL, actionLabel string
	base := strings.TrimRight(s.uiOrigin(ctx), "/")
	if base != "" {
		actionURL = base
		actionLabel = "Open lightr"
		if svcID != "" && orgID != "" {
			if org, err := s.d.DB.GetOrg(ctx, orgID); err == nil && org != nil {
				actionURL = base + "/" + org.Slug + "/workloads/" + svcID
				actionLabel = "View logs"
			}
		}
	}
	details := []email.DetailRow{{Label: "Event", Value: emailType}}
	if evt.Message != "" {
		details = append(details, email.DetailRow{Label: "Detail", Value: evt.Message})
	}
	if svcID != "" {
		details = append(details, email.DetailRow{Label: "Service ID", Value: svcID})
	}
	s.queueAlertEmails(ctx, orgID, emailType, evt.Title, email.TemplateData{
		Title:       evt.Title,
		Summary:     evt.Message,
		Details:     details,
		ActionLabel: actionLabel,
		ActionURL:   actionURL,
	}, recipients)
}
