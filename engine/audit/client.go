package audit

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"engine/crypto"
)

// AIReport holds structured severity-ranked warnings produced by the owner's BYOK LLM.
type AIReport struct {
	Summary  string    `json:"summary"`
	Warnings []Finding `json:"warnings"`
}

// Client executes SSRF-safe requests against OpenAI-compatible, Anthropic, Gemini, or custom endpoints.
type Client struct {
	cfg             Config
	http            *http.Client
	customTransport bool
}

func NewClient(cfg Config) *Client {
	return &Client{
		cfg: cfg,
		http: &http.Client{
			Timeout:       45 * time.Second,
			Transport:     crypto.SafeTransport(cfg.AllowLocal),
			CheckRedirect: crypto.SafeCheckRedirect(cfg.AllowLocal),
		},
	}
}

// SetTransport overrides outbound HTTP transport (used by unit tests targeting mock endpoints).
func (c *Client) SetTransport(rt http.RoundTripper) {
	if rt != nil {
		c.http.Transport = rt
		c.customTransport = true
	}
}

// Test verifies endpoint reachability and credentials without exposing any secret values.
func (c *Client) Test(ctx context.Context) error {
	if c.cfg.Endpoint == "" {
		return errors.New("ai endpoint is not configured")
	}
	if !c.customTransport {
		if err := crypto.CheckURL(ctx, c.cfg.Endpoint, c.cfg.AllowLocal); err != nil {
			return err
		}
	}
	_, err := c.Analyze(ctx, []byte(`{"total_services":0,"total_domains":0,"findings":[],"services":[]}`))
	return err
}

// Analyze sends ONLY sanitized secret-free metadata to the owner's configured AI provider
// and parses structured security warnings.
func (c *Client) Analyze(ctx context.Context, sanitizedJSON []byte) (AIReport, error) {
	if c.cfg.Endpoint == "" || c.cfg.Model == "" {
		return AIReport{}, errors.New("ai provider endpoint and model are required")
	}
	if !c.customTransport {
		if err := crypto.CheckURL(ctx, c.cfg.Endpoint, c.cfg.AllowLocal); err != nil {
			return AIReport{}, err
		}
	}
	sysPrompt := `You are a defensive infrastructure security auditor. Analyze the sanitized JSON findings and return STRICT JSON matching {"summary":"...","warnings":[{"severity":"critical|high|medium|low","category":"...","title":"...","impact":"...","remediation":"...","service_id":"..."}]}. Do not invent secrets.`
	userMsg := "Sanitized infrastructure audit snapshot:\n" + string(sanitizedJSON)

	var reqURL string
	var body []byte
	headers := map[string]string{"Content-Type": "application/json"}

	switch strings.ToLower(c.cfg.Provider) {
	case "anthropic":
		reqURL = strings.TrimRight(c.cfg.Endpoint, "/") + "/messages"
		headers["x-api-key"] = c.cfg.APIKey
		headers["anthropic-version"] = "2023-06-01"
		body, _ = json.Marshal(map[string]any{
			"model":      c.cfg.Model,
			"max_tokens": 1024,
			"system":     sysPrompt,
			"messages":   []map[string]string{{"role": "user", "content": userMsg}},
		})
	default:
		// OpenAI, Gemini OpenAI-compat, and custom OpenAI-compatible (Ollama/vLLM/etc.)
		reqURL = strings.TrimRight(c.cfg.Endpoint, "/") + "/chat/completions"
		if c.cfg.APIKey != "" {
			headers["Authorization"] = "Bearer " + c.cfg.APIKey
		}
		body, _ = json.Marshal(map[string]any{
			"model":           c.cfg.Model,
			"temperature":     0.1,
			"response_format": map[string]string{"type": "json_object"},
			"messages": []map[string]string{
				{"role": "system", "content": sysPrompt},
				{"role": "user", "content": userMsg},
			},
		})
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, reqURL, bytes.NewReader(body))
	if err != nil {
		return AIReport{}, err
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return AIReport{}, fmt.Errorf("ai request failed: %w", err)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return AIReport{}, err
	}
	if resp.StatusCode >= 300 {
		return AIReport{}, fmt.Errorf("ai provider returned HTTP %d", resp.StatusCode)
	}

	content, err := extractContent(c.cfg.Provider, respBody)
	if err != nil {
		return AIReport{}, err
	}
	content = strings.TrimSpace(content)
	content = strings.TrimPrefix(content, "```json")
	content = strings.TrimPrefix(content, "```")
	content = strings.TrimSuffix(content, "```")
	content = strings.TrimSpace(content)

	var rep AIReport
	if err := json.Unmarshal([]byte(content), &rep); err != nil {
		return AIReport{}, fmt.Errorf("parse ai JSON report: %w", err)
	}
	for i := range rep.Warnings {
		switch strings.ToLower(strings.TrimSpace(rep.Warnings[i].Severity)) {
		case "critical", "high", "medium", "low":
			rep.Warnings[i].Severity = strings.ToLower(strings.TrimSpace(rep.Warnings[i].Severity))
		default:
			rep.Warnings[i].Severity = "medium"
		}
		if rep.Warnings[i].Category == "" {
			rep.Warnings[i].Category = "ai_review"
		}
		rep.Warnings[i].Fingerprint = fingerprint(rep.Warnings[i].ServiceID, "ai", rep.Warnings[i].Title)
	}
	return rep, nil
}

func extractContent(provider string, raw []byte) (string, error) {
	if strings.ToLower(provider) == "anthropic" {
		var r struct {
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		}
		if err := json.Unmarshal(raw, &r); err != nil {
			return "", err
		}
		if len(r.Content) == 0 {
			return "", errors.New("empty anthropic content")
		}
		return r.Content[0].Text, nil
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &r); err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("empty ai choices")
	}
	return r.Choices[0].Message.Content, nil
}
