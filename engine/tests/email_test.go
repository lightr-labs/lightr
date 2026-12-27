package tests

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"engine/api"
	"engine/config"
	"engine/core"
	"engine/crypto"
	"engine/email"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestEmailTemplateRenderAndSanitization(t *testing.T) {
	htmlOut, textOut, err := email.Render(email.TemplateData{
		OrgName:     "Acme <Inc>",
		Preheader:   "Accept your invite",
		Title:       "Join Acme",
		Summary:     "Click below to join.",
		ActionLabel: "Accept invite",
		ActionURL:   "https://panel.example.com/login?invite=abc123",
		Details: []email.DetailRow{
			{Label: "Role", Value: "developer"},
		},
	})
	if err != nil {
		t.Fatalf("render failed: %v", err)
	}
	if strings.Contains(htmlOut, "<Inc>") {
		t.Fatal("html output must escape org name")
	}
	if !strings.Contains(htmlOut, "Acme &lt;Inc&gt;") || !strings.Contains(htmlOut, "Accept invite") {
		t.Fatalf("unexpected html output: %s", htmlOut)
	}
	if strings.Contains(strings.ToLower(htmlOut), "<img ") {
		t.Fatal("template must not depend on external images")
	}
	if !strings.Contains(textOut, "Role: developer") || !strings.Contains(textOut, "https://panel.example.com/login?invite=abc123") {
		t.Fatalf("unexpected text output: %s", textOut)
	}

	jsHTML, jsText, err := email.Render(email.TemplateData{
		Title:       "Blocked link",
		ActionLabel: "Bad",
		ActionURL:   "javascript:alert(1)",
	})
	if err != nil {
		t.Fatalf("render js url failed: %v", err)
	}
	if strings.Contains(jsHTML, "javascript:") || strings.Contains(jsText, "javascript:") {
		t.Fatal("template must strip non-http action URLs")
	}
}

func TestResendMailerHeadersRedactionAndRetry(t *testing.T) {
	const apiKey = "re_test_secret_key_9999"
	var gotAuth, gotIdem string
	var gotBody map[string]any

	m := email.NewResendMailer(apiKey, "https://api.resend.com/emails", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		gotAuth = r.Header.Get("Authorization")
		gotIdem = r.Header.Get("Idempotency-Key")
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &gotBody)
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"id":"msg_abc123"}`)),
			Header:     make(http.Header),
		}, nil
	}))

	res, err := m.Send(context.Background(), email.Message{
		From:           email.FormatFrom("lightr", "noreply@example.com"),
		To:             "dev@example.com",
		ReplyTo:        "support@example.com",
		Subject:        "Deploy failed",
		Text:           "plain body",
		HTML:           "<p>html body</p>",
		IdempotencyKey: "idem-001",
	})
	if err != nil {
		t.Fatalf("send failed: %v", err)
	}
	if res.MessageID != "msg_abc123" || res.Retryable {
		t.Fatalf("unexpected result: %+v", res)
	}
	if gotAuth != "Bearer "+apiKey {
		t.Fatalf("unexpected auth header: %q", gotAuth)
	}
	if gotIdem != "idem-001" {
		t.Fatalf("unexpected idempotency key: %q", gotIdem)
	}
	if gotBody["reply_to"] != "support@example.com" || gotBody["subject"] != "Deploy failed" {
		t.Fatalf("unexpected payload: %+v", gotBody)
	}

	// Verify 429 is retryable and secret is redacted from errors.
	mErr := email.NewResendMailer(apiKey, "https://api.resend.com/emails", roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return &http.Response{
			StatusCode: http.StatusTooManyRequests,
			Body:       io.NopCloser(strings.NewReader(`{"message":"rate limit for ` + apiKey + `"}`)),
			Header:     make(http.Header),
		}, nil
	}))
	resErr, err := mErr.Send(context.Background(), email.Message{
		From:    "noreply@example.com",
		To:      "dev@example.com",
		Subject: "Test",
		Text:    "body",
	})
	if err == nil || !resErr.Retryable {
		t.Fatalf("expected retryable 429 error, got res=%+v err=%v", resErr, err)
	}
	if strings.Contains(err.Error(), apiKey) {
		t.Fatalf("api key leaked in error: %v", err)
	}
}

func TestEmailConfigEncryptionRetryAndInviteWorkflow(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	rawAPIKey, _ := crypto.NewToken()
	keyHash := crypto.HashToken(rawAPIKey)
	_ = db.CreateKey(ctx, &core.Key{ID: "root", Hash: keyHash, Name: "root", Scope: "owner"})

	org := &core.Org{ID: "org1", Name: "Acme", Slug: "acme"}
	if err := db.CreateOrg(ctx, org); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var calls int32
	var idemKeys []string
	var sentSubjects []string

	es := email.NewService(db, cipher)
	es.SetTransport(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		n := atomic.AddInt32(&calls, 1)
		var payload map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &payload)
		mu.Lock()
		idemKeys = append(idemKeys, r.Header.Get("Idempotency-Key"))
		if s, ok := payload["subject"].(string); ok {
			sentSubjects = append(sentSubjects, s)
		}
		mu.Unlock()
		if n == 2 {
			return &http.Response{
				StatusCode: http.StatusBadGateway,
				Body:       io.NopCloser(strings.NewReader(`{"message":"upstream timeout"}`)),
				Header:     make(http.Header),
			}, nil
		}
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(strings.NewReader(`{"id":"re_msg_` + string(rune('0'+n)) + `"}`)),
			Header:     make(http.Header),
		}, nil
	}))

	cfg := &config.Config{DataDir: dir, Hostname: "api.example.com", UIOrigin: "https://panel.example.com"}
	srv := api.NewServer(api.Deps{Version: "test", Config: cfg, DB: db, Cipher: cipher, Email: es})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	doReq := func(method, path string, body any) (*http.Response, []byte) {
		var rdr io.Reader
		if body != nil {
			b, _ := json.Marshal(body)
			rdr = bytes.NewReader(b)
		}
		req, _ := http.NewRequest(method, ts.URL+path, rdr)
		req.Header.Set("Authorization", "Bearer "+rawAPIKey)
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return resp, raw
	}

	// 1. Unconfigured invite must succeed gracefully with email_status=skipped.
	invResp, invRaw := doReq(http.MethodPost, "/v1/orgs/org1/invites", map[string]any{
		"email": "first@example.com",
		"role":  "developer",
	})
	if invResp.StatusCode != http.StatusCreated {
		t.Fatalf("unconfigured invite failed: %d %s", invResp.StatusCode, string(invRaw))
	}
	var invPayload map[string]any
	_ = json.Unmarshal(invRaw, &invPayload)
	if invPayload["email_status"] != "skipped" {
		t.Fatalf("expected skipped when unconfigured, got %+v", invPayload)
	}

	// 2. Save encrypted Resend config and confirm plaintext key is never returned or stored.
	const secretKey = "re_live_1234567890abcd"
	cfgResp, cfgRaw := doReq(http.MethodPut, "/v1/email/config", map[string]any{
		"org_id":     "org1",
		"enabled":    true,
		"api_key":    secretKey,
		"from_name":  "Acme Ops",
		"from_email": "ops@acme.example",
		"reply_to":   "help@acme.example",
	})
	if cfgResp.StatusCode != http.StatusOK {
		t.Fatalf("put email config failed: %d %s", cfgResp.StatusCode, string(cfgRaw))
	}
	if strings.Contains(string(cfgRaw), secretKey) {
		t.Fatal("API response leaked plaintext Resend API key")
	}
	stored, err := db.GetEmailConfigExact(ctx, "org1")
	if err != nil {
		t.Fatal(err)
	}
	if stored.APIKeyEnc == "" || strings.Contains(stored.APIKeyEnc, secretKey) {
		t.Fatal("Resend API key was not encrypted at rest")
	}

	// 3. Updating config with blank api_key preserves existing encrypted key.
	_, keepRaw := doReq(http.MethodPut, "/v1/email/config", map[string]any{
		"org_id":     "org1",
		"enabled":    true,
		"api_key":    "",
		"from_name":  "Acme Ops Updated",
		"from_email": "ops@acme.example",
	})
	var keepDTO map[string]any
	_ = json.Unmarshal(keepRaw, &keepDTO)
	if keepDTO["has_api_key"] != true || keepDTO["api_key_masked"] == "" {
		t.Fatalf("expected preserved masked key, got %+v", keepDTO)
	}

	// 4. Send test email (call #1 -> 200 sent).
	testResp, testRaw := doReq(http.MethodPost, "/v1/email/test", map[string]any{
		"org_id": "org1",
		"to":     "admin@acme.example",
	})
	if testResp.StatusCode != http.StatusOK {
		t.Fatalf("test email failed: %d %s", testResp.StatusCode, string(testRaw))
	}

	// 5. Create invite while enabled (call #2 -> 502 retryable -> queued).
	inv2Resp, inv2Raw := doReq(http.MethodPost, "/v1/orgs/org1/invites", map[string]any{
		"email": "second@example.com",
		"role":  "admin",
	})
	if inv2Resp.StatusCode != http.StatusCreated {
		t.Fatalf("invite failed: %d %s", inv2Resp.StatusCode, string(inv2Raw))
	}
	var inv2 map[string]any
	_ = json.Unmarshal(inv2Raw, &inv2)
	if inv2["email_status"] != "queued" {
		t.Fatalf("expected queued after transient 502, got %+v", inv2)
	}
	logID, _ := inv2["email_log_id"].(string)
	if logID == "" {
		t.Fatalf("expected email_log_id on invite response: %+v", inv2)
	}

	// 6. Manual retry reuses exact same Idempotency-Key (call #3 -> 200 sent).
	retryResp, retryRaw := doReq(http.MethodPost, "/v1/email/logs/"+logID+"/retry?org_id=org1", nil)
	if retryResp.StatusCode != http.StatusOK {
		t.Fatalf("retry failed: %d %s", retryResp.StatusCode, string(retryRaw))
	}
	var retryRow core.EmailLog
	_ = json.Unmarshal(retryRaw, &retryRow)
	if retryRow.Status != "sent" || retryRow.Attempts != 2 {
		t.Fatalf("unexpected retry row: %+v", retryRow)
	}
	mu.Lock()
	if len(idemKeys) < 3 || idemKeys[1] == "" || idemKeys[1] != idemKeys[2] {
		mu.Unlock()
		t.Fatalf("expected identical idempotency key on retry, got %v", idemKeys)
	}
	mu.Unlock()

	// 7. Toggle preferences and verify persistence.
	prefResp, prefRaw := doReq(http.MethodPut, "/v1/email/preferences", map[string]any{
		"org_id":      "org1",
		"preferences": map[string]bool{"deploy.succeeded": true, "deploy.failed": false},
	})
	if prefResp.StatusCode != http.StatusOK {
		t.Fatalf("put preferences failed: %d %s", prefResp.StatusCode, string(prefRaw))
	}
	if !strings.Contains(string(prefRaw), `"deploy.succeeded"`) {
		t.Fatalf("unexpected preferences response: %s", string(prefRaw))
	}

	// 8. Resend invite refreshes token and emails again (call #4 -> 200 sent).
	invObj := inv2["invite"].(map[string]any)
	hash := invObj["hash"].(string)
	rsResp, rsRaw := doReq(http.MethodPost, "/v1/orgs/org1/invites/"+hash+"/resend", nil)
	if rsResp.StatusCode != http.StatusOK {
		t.Fatalf("resend invite failed: %d %s", rsResp.StatusCode, string(rsRaw))
	}
	var rs map[string]any
	_ = json.Unmarshal(rsRaw, &rs)
	if rs["email_status"] != "sent" {
		t.Fatalf("expected resent invite email_status=sent, got %+v", rs)
	}
}
