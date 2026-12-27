package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"regexp"
	"strconv"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

var tgTokenRe = regexp.MustCompile(`bot[0-9A-Za-z:_-]+`)

func stripCRLF(s string) string {
	return strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
}

// ValidateSMTPHeader rejects CR/LF header injection in SMTP headers and subjects.
func ValidateSMTPHeader(s string) error {
	if strings.ContainsAny(s, "\r\n\x00") {
		return fmt.Errorf("invalid header value: control characters rejected")
	}
	return nil
}

func validateMailAddr(raw string) (string, error) {
	if err := ValidateSMTPHeader(raw); err != nil {
		return "", err
	}
	addr, err := mail.ParseAddress(strings.TrimSpace(raw))
	if err != nil {
		return "", fmt.Errorf("invalid email address %q: %w", raw, err)
	}
	return addr.Address, nil
}

func redactTelegramErr(err error, token string) error {
	if err == nil {
		return nil
	}
	msg := tgTokenRe.ReplaceAllString(err.Error(), "bot[redacted]")
	if token != "" {
		msg = strings.ReplaceAll(msg, token, "[redacted]")
	}
	return fmt.Errorf("%s", msg)
}

func sendSMTPSafe(ctx context.Context, host string, port int, username, password, from, to, subject, body string) error {
	if err := ValidateSMTPHeader(host); err != nil {
		return err
	}
	fromAddr, err := validateMailAddr(from)
	if err != nil {
		return err
	}
	toAddr, err := validateMailAddr(to)
	if err != nil {
		return err
	}
	addr := net.JoinHostPort(strings.TrimSpace(host), strconv.Itoa(port))
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: crypto.SafeControl(false)}
	tlsCfg := &tls.Config{ServerName: strings.TrimSpace(host), MinVersion: tls.VersionTLS12}
	var conn net.Conn
	if port == 465 {
		conn, err = (&tls.Dialer{NetDialer: dialer, Config: tlsCfg}).DialContext(ctx, "tcp", addr)
	} else {
		conn, err = dialer.DialContext(ctx, "tcp", addr)
	}
	if err != nil {
		return err
	}
	c, err := smtp.NewClient(conn, strings.TrimSpace(host))
	if err != nil {
		_ = conn.Close()
		return err
	}
	defer c.Close()
	if port != 465 {
		ok, _ := c.Extension("STARTTLS")
		if !ok {
			return fmt.Errorf("smtp server %s does not advertise STARTTLS", addr)
		}
		if err := c.StartTLS(tlsCfg); err != nil {
			return err
		}
	}
	if username != "" {
		if err := c.Auth(smtp.PlainAuth("", username, password, strings.TrimSpace(host))); err != nil {
			return err
		}
	}
	if err := c.Mail(fromAddr); err != nil {
		return err
	}
	if err := c.Rcpt(toAddr); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	msg := fmt.Sprintf("From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n",
		fromAddr, toAddr, stripCRLF(subject), body)
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}

func Sign(secret string, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func (d *Dispatcher) Send(ctx context.Context, p core.Provider, evt Event) error {
	raw := p.ConfigPlain
	if p.Encrypted && p.ConfigEnc != "" {
		var err error
		raw, err = d.cipher.Decrypt(p.ConfigEnc, crypto.AAD("providers", "config_enc", p.ID))
		if err != nil {
			return err
		}
	}
	switch p.Driver {
	case "discord":
		var c struct {
			WebhookURL string `json:"webhook_url"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return err
		}
		b, _ := json.Marshal(map[string]any{"content": fmt.Sprintf("**[%s] %s**\n%s", evt.Type, evt.Title, evt.Message)})
		return d.post(ctx, c.WebhookURL, b, nil)
	case "slack":
		var c struct {
			WebhookURL string `json:"webhook_url"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return err
		}
		b, _ := json.Marshal(map[string]any{"text": fmt.Sprintf("*[%s] %s*\n%s", evt.Type, evt.Title, evt.Message)})
		return d.post(ctx, c.WebhookURL, b, nil)
	case "telegram":
		var c struct {
			BotToken string `json:"bot_token"`
			ChatID   string `json:"chat_id"`
			BaseURL  string `json:"base_url"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return err
		}
		base := strings.TrimRight(c.BaseURL, "/")
		if base == "" {
			base = "https://api.telegram.org"
		}
		b, _ := json.Marshal(map[string]any{"chat_id": c.ChatID, "text": fmt.Sprintf("[%s] %s\n%s", evt.Type, evt.Title, evt.Message)})
		if err := d.post(ctx, fmt.Sprintf("%s/bot%s/sendMessage", base, c.BotToken), b, nil); err != nil {
			return redactTelegramErr(err, c.BotToken)
		}
		return nil
	case "email":
		var c struct {
			APIKey   string `json:"api_key"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
			Username string `json:"username"`
			Password string `json:"password"`
			From     string `json:"from"`
			To       string `json:"to"`
			Endpoint string `json:"endpoint"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return err
		}
		if c.APIKey != "" {
			ep := c.Endpoint
			if ep == "" {
				ep = "https://api.resend.com/emails"
			}
			b, _ := json.Marshal(map[string]any{"from": c.From, "to": []string{c.To}, "subject": "[lightr] " + evt.Title, "text": evt.Message})
			return d.post(ctx, ep, b, map[string]string{"Authorization": "Bearer " + c.APIKey})
		}
		if c.Port == 0 {
			c.Port = 587
		}
		return sendSMTPSafe(ctx, c.Host, c.Port, c.Username, c.Password, c.From, c.To, "[lightr] "+evt.Title, evt.Message)
	case "webhook":
		var c struct {
			URL    string `json:"url"`
			Secret string `json:"secret"`
		}
		if err := json.Unmarshal([]byte(raw), &c); err != nil {
			return err
		}
		b, _ := json.Marshal(evt)
		h := map[string]string{"X-Lightr-Event": evt.Type}
		if c.Secret != "" {
			h["X-Lightr-Signature-256"] = Sign(c.Secret, b)
		}
		return d.post(ctx, c.URL, b, h)
	default:
		return fmt.Errorf("unsupported notify driver %q", p.Driver)
	}
}

func (d *Dispatcher) post(ctx context.Context, rawURL string, body []byte, headers map[string]string) error {
	if !d.customTransport && !strings.HasPrefix(strings.ToLower(strings.TrimSpace(rawURL)), "https://") {
		return fmt.Errorf("outbound notify URL must use https://")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rawURL, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := d.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("notify HTTP %d", resp.StatusCode)
	}
	return nil
}
