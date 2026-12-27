package email

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
)

const (
	MaxAttempts = 4
)

var backoffSchedule = []time.Duration{
	5 * time.Second,
	20 * time.Second,
	60 * time.Second,
	120 * time.Second,
}

type RuntimeConfig struct {
	ConfigID  string
	OrgID     string
	Provider  string
	APIKey    string
	FromName  string
	FromEmail string
	ReplyTo   string
	Endpoint  string
	Enabled   bool
	Prefs     map[string]bool
	UpdatedAt string
}

type SendRequest struct {
	OrgID          string
	EventType      string
	To             string
	Subject        string
	Template       TemplateData
	IdempotencyKey string
	BypassPrefs    bool
	LogSkipped     bool
}

type Service struct {
	db        *core.DB
	cipher    *crypto.Cipher
	transport http.RoundTripper
	wake      chan struct{}
	ctx       context.Context
	cancel    context.CancelFunc
	wg        sync.WaitGroup
}

func NewService(db *core.DB, cipher *crypto.Cipher) *Service {
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{
		db:     db,
		cipher: cipher,
		wake:   make(chan struct{}, 16),
		ctx:    ctx,
		cancel: cancel,
	}
}

func (s *Service) SetTransport(rt http.RoundTripper) {
	s.transport = rt
}

func (s *Service) Start(ctx context.Context) {
	s.wg.Add(1)
	go s.loop(ctx)
}

func (s *Service) Close() {
	s.cancel()
	s.wg.Wait()
}

func (s *Service) loop(parent context.Context) {
	defer s.wg.Done()
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-parent.Done():
			return
		case <-s.ctx.Done():
			return
		case <-s.wake:
			s.ProcessPending(s.ctx)
		case <-ticker.C:
			s.ProcessPending(s.ctx)
		}
	}
}

func (s *Service) signal() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

func (s *Service) EffectiveConfig(ctx context.Context, orgID string) (RuntimeConfig, bool, error) {
	cfg, err := s.db.GetEmailConfig(ctx, orgID)
	if errors.Is(err, core.ErrNotFound) {
		return RuntimeConfig{
			ConfigID: core.EmailConfigIDForOrg(orgID),
			OrgID:    orgID,
			Provider: "resend",
			FromName: "lightr",
			Prefs:    defaultPrefMap(),
		}, false, nil
	}
	if err != nil {
		return RuntimeConfig{}, false, err
	}
	apiKey := ""
	if cfg.APIKeyEnc != "" && s.cipher != nil {
		dec, dErr := s.cipher.Decrypt(cfg.APIKeyEnc, crypto.AAD("email_configs", "api_key_enc", cfg.ID))
		if dErr != nil {
			slog.Warn("failed to decrypt email api key", "config_id", cfg.ID)
		} else {
			apiKey = dec
		}
	}
	prefs := defaultPrefMap()
	if rows, pErr := s.db.ListEmailPreferences(ctx, cfg.ID); pErr == nil {
		for _, p := range rows {
			if _, ok := LookupEvent(p.EventType); ok {
				prefs[p.EventType] = p.Enabled
			}
		}
	}
	rc := RuntimeConfig{
		ConfigID:  cfg.ID,
		OrgID:     cfg.OrgID,
		Provider:  cfg.Provider,
		APIKey:    apiKey,
		FromName:  cfg.FromName,
		FromEmail: cfg.FromEmail,
		ReplyTo:   cfg.ReplyTo,
		Endpoint:  cfg.Endpoint,
		Enabled:   cfg.Enabled,
		Prefs:     prefs,
		UpdatedAt: cfg.UpdatedAt,
	}
	configured := rc.APIKey != "" && rc.FromEmail != ""
	return rc, configured, nil
}

func (s *Service) EventEnabled(rc RuntimeConfig, eventType string) bool {
	if val, ok := rc.Prefs[eventType]; ok {
		return val
	}
	return DefaultEnabled(eventType)
}

func (s *Service) IsActive(ctx context.Context, orgID string) bool {
	rc, configured, err := s.EffectiveConfig(ctx, orgID)
	return err == nil && rc.Enabled && configured
}

func defaultPrefMap() map[string]bool {
	m := make(map[string]bool, len(eventCatalog))
	for _, ev := range eventCatalog {
		m[ev.EventType] = ev.DefaultEnabled
	}
	return m
}

func (s *Service) mailerFor(rc RuntimeConfig) Mailer {
	return NewResendMailer(rc.APIKey, rc.Endpoint, s.transport)
}

func (s *Service) prepareLog(ctx context.Context, req SendRequest) (*core.EmailLog, RuntimeConfig, string, error) {
	rc, configured, err := s.EffectiveConfig(ctx, req.OrgID)
	if err != nil {
		return nil, rc, "config_error", err
	}
	to, ok := NormalizeEmail(req.To)
	if !ok {
		return nil, rc, "invalid_recipient", fmt.Errorf("invalid recipient email: %q", req.To)
	}
	if !configured || (!rc.Enabled && !req.BypassPrefs) {
		reason := "email provider not configured"
		if configured && !rc.Enabled {
			reason = "email delivery is disabled"
		}
		if req.LogSkipped {
			id, _ := crypto.NewID()
			idem := req.IdempotencyKey
			if idem == "" {
				idem = id
			}
			row := &core.EmailLog{
				ID:             id,
				OrgID:          req.OrgID,
				EventType:      req.EventType,
				Recipient:      to,
				Subject:        req.Subject,
				IdempotencyKey: idem,
				Status:         "skipped",
				LastError:      reason,
			}
			_ = s.db.CreateEmailLog(ctx, row)
			return row, rc, "skipped", nil
		}
		return nil, rc, "skipped", nil
	}
	if !req.BypassPrefs && !s.EventEnabled(rc, req.EventType) {
		if req.LogSkipped {
			id, _ := crypto.NewID()
			idem := req.IdempotencyKey
			if idem == "" {
				idem = id
			}
			row := &core.EmailLog{
				ID:             id,
				OrgID:          req.OrgID,
				EventType:      req.EventType,
				Recipient:      to,
				Subject:        req.Subject,
				IdempotencyKey: idem,
				Status:         "skipped",
				LastError:      "event workflow disabled",
			}
			_ = s.db.CreateEmailLog(ctx, row)
			return row, rc, "skipped", nil
		}
		return nil, rc, "skipped", nil
	}

	if req.Template.OrgName == "" && req.OrgID != "" {
		if org, oErr := s.db.GetOrg(ctx, req.OrgID); oErr == nil && org != nil {
			req.Template.OrgName = org.Name
		}
	}
	htmlBody, textBody, err := Render(req.Template)
	if err != nil {
		return nil, rc, "render_error", err
	}
	id, _ := crypto.NewID()
	idem := strings.TrimSpace(req.IdempotencyKey)
	if idem == "" {
		idem = id
	}
	row := &core.EmailLog{
		ID:             id,
		OrgID:          req.OrgID,
		EventType:      req.EventType,
		Recipient:      to,
		Subject:        strings.TrimSpace(req.Subject),
		BodyText:       textBody,
		BodyHTML:       htmlBody,
		IdempotencyKey: idem,
		Status:         "queued",
	}
	if err := s.db.CreateEmailLog(ctx, row); err != nil {
		return nil, rc, "db_error", err
	}
	return row, rc, "ready", nil
}

// SendNow creates the delivery log row and delivers immediately via Resend.
func (s *Service) SendNow(ctx context.Context, req SendRequest) (*core.EmailLog, error) {
	row, rc, state, err := s.prepareLog(ctx, req)
	if err != nil {
		return row, err
	}
	if state == "skipped" || row == nil {
		return row, nil
	}
	return s.deliver(ctx, rc, row), nil
}

// Enqueue stores the email in the outbox and wakes the background worker.
func (s *Service) Enqueue(ctx context.Context, req SendRequest) (*core.EmailLog, error) {
	row, _, state, err := s.prepareLog(ctx, req)
	if err != nil {
		return row, err
	}
	if state == "skipped" || row == nil {
		return row, nil
	}
	s.signal()
	return row, nil
}

func (s *Service) RetryLog(ctx context.Context, orgID, logID string) (*core.EmailLog, error) {
	row, err := s.db.GetEmailLog(ctx, logID)
	if err != nil {
		return nil, err
	}
	if orgID != "" && row.OrgID != "" && row.OrgID != orgID {
		return nil, core.ErrNotFound
	}
	rc, configured, err := s.EffectiveConfig(ctx, row.OrgID)
	if err != nil {
		return nil, err
	}
	if !configured {
		return nil, errors.New("resend api key and from email must be configured")
	}
	return s.deliver(ctx, rc, row), nil
}

func (s *Service) ProcessPending(ctx context.Context) {
	nowISO := time.Now().UTC().Format(time.RFC3339)
	rows, err := s.db.ListRetryableEmailLogs(ctx, nowISO, 20)
	if err != nil || len(rows) == 0 {
		return
	}
	for i := range rows {
		row := &rows[i]
		rc, configured, cErr := s.EffectiveConfig(ctx, row.OrgID)
		if cErr != nil || !configured || !rc.Enabled {
			_ = s.db.UpdateEmailLogDelivery(ctx, row.ID, "skipped", "", row.Attempts, "email provider disabled or unconfigured", "", "")
			continue
		}
		_ = s.deliver(ctx, rc, row)
	}
}

func (s *Service) deliver(ctx context.Context, rc RuntimeConfig, row *core.EmailLog) *core.EmailLog {
	row.Attempts++
	msg := Message{
		From:           FormatFrom(rc.FromName, rc.FromEmail),
		To:             row.Recipient,
		ReplyTo:        rc.ReplyTo,
		Subject:        row.Subject,
		Text:           row.BodyText,
		HTML:           row.BodyHTML,
		IdempotencyKey: row.IdempotencyKey,
	}
	res, err := s.mailerFor(rc).Send(ctx, msg)
	if err == nil {
		row.Status = "sent"
		row.ProviderMessageID = res.MessageID
		row.LastError = ""
		row.NextAttemptAt = ""
		row.SentAt = core.NowUTC()
		_ = s.db.UpdateEmailLogDelivery(ctx, row.ID, row.Status, row.ProviderMessageID, row.Attempts, "", "", row.SentAt)
		return row
	}
	row.LastError = err.Error()
	if res.Retryable && row.Attempts < MaxAttempts {
		idx := row.Attempts - 1
		if idx >= len(backoffSchedule) {
			idx = len(backoffSchedule) - 1
		}
		row.Status = "queued"
		row.NextAttemptAt = time.Now().UTC().Add(backoffSchedule[idx]).Format(time.RFC3339)
		_ = s.db.UpdateEmailLogDelivery(ctx, row.ID, row.Status, "", row.Attempts, row.LastError, row.NextAttemptAt, "")
		return row
	}
	row.Status = "failed"
	row.NextAttemptAt = ""
	_ = s.db.UpdateEmailLogDelivery(ctx, row.ID, row.Status, "", row.Attempts, row.LastError, "", "")
	slog.Warn("email delivery failed", "id", row.ID, "event", row.EventType, "attempts", row.Attempts, "err", row.LastError)
	return row
}
