package email

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"engine/crypto"
)

const DefaultResendEndpoint = "https://api.resend.com/emails"

type Message struct {
	From           string
	To             string
	ReplyTo        string
	Subject        string
	Text           string
	HTML           string
	IdempotencyKey string
}

type SendResult struct {
	MessageID  string
	StatusCode int
	Retryable  bool
}

type Mailer interface {
	Send(ctx context.Context, msg Message) (SendResult, error)
}

type ResendMailer struct {
	apiKey          string
	endpoint        string
	httpClient      *http.Client
	customTransport bool
}

func NewResendMailer(apiKey, endpoint string, rt http.RoundTripper) *ResendMailer {
	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		ep = DefaultResendEndpoint
	}
	transport := rt
	custom := rt != nil
	if transport == nil {
		transport = crypto.SafeTransport(false)
	}
	return &ResendMailer{
		apiKey:   strings.TrimSpace(apiKey),
		endpoint: ep,
		httpClient: &http.Client{
			Timeout:       10 * time.Second,
			Transport:     transport,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		customTransport: custom,
	}
}

func (m *ResendMailer) redact(errText string) string {
	if m.apiKey == "" || errText == "" {
		return errText
	}
	return strings.ReplaceAll(errText, m.apiKey, "[redacted]")
}

func hasControlChars(s string) bool {
	return strings.ContainsAny(s, "\r\n\x00")
}

func (m *ResendMailer) Send(ctx context.Context, msg Message) (SendResult, error) {
	if m.apiKey == "" {
		return SendResult{}, errors.New("resend api key is not configured")
	}
	if !m.customTransport && !strings.HasPrefix(strings.ToLower(m.endpoint), "https://") {
		return SendResult{}, errors.New("resend endpoint must use https://")
	}
	if hasControlChars(msg.From) || hasControlChars(msg.To) || hasControlChars(msg.ReplyTo) || hasControlChars(msg.Subject) {
		return SendResult{}, errors.New("invalid email header: control characters rejected")
	}
	if _, ok := NormalizeEmail(msg.To); !ok {
		return SendResult{}, fmt.Errorf("invalid recipient email address: %q", msg.To)
	}

	payload := map[string]any{
		"from":    msg.From,
		"to":      []string{msg.To},
		"subject": msg.Subject,
	}
	if msg.ReplyTo != "" {
		payload["reply_to"] = msg.ReplyTo
	}
	if msg.Text != "" {
		payload["text"] = msg.Text
	}
	if msg.HTML != "" {
		payload["html"] = msg.HTML
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return SendResult{}, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.endpoint, bytes.NewReader(body))
	if err != nil {
		return SendResult{}, errors.New(m.redact(err.Error()))
	}
	req.Header.Set("Authorization", "Bearer "+m.apiKey)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if key := strings.TrimSpace(msg.IdempotencyKey); key != "" {
		req.Header.Set("Idempotency-Key", key)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil {
		var ne net.Error
		retryable := errors.As(err, &ne) || errors.Is(err, context.DeadlineExceeded)
		return SendResult{Retryable: retryable}, errors.New(m.redact(err.Error()))
	}
	defer resp.Body.Close()

	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<10))
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		var okResp struct {
			ID string `json:"id"`
		}
		_ = json.Unmarshal(raw, &okResp)
		return SendResult{
			MessageID:  okResp.ID,
			StatusCode: resp.StatusCode,
		}, nil
	}

	retryable := resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500
	var errResp struct {
		Name    string `json:"name"`
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &errResp)
	detail := strings.TrimSpace(errResp.Message)
	if detail == "" {
		detail = strings.TrimSpace(string(raw))
	}
	if len(detail) > 300 {
		detail = detail[:300]
	}
	if detail == "" {
		detail = http.StatusText(resp.StatusCode)
	}
	return SendResult{
		StatusCode: resp.StatusCode,
		Retryable:  retryable,
	}, fmt.Errorf("resend HTTP %d: %s", resp.StatusCode, m.redact(detail))
}
