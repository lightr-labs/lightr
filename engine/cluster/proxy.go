package cluster

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

// Proxy forwards HTTP, NDJSON/SSE streams, and WebSocket requests transparently over HTTPS
// to a remote worker node using its decrypted Bearer token with zero response buffering.
type Proxy struct {
	cipher          *crypto.Cipher
	transport       http.RoundTripper
	customTransport bool
}

func NewProxy(cipher *crypto.Cipher) *Proxy {
	return &Proxy{cipher: cipher, transport: crypto.SafeTransport(false)}
}

// SetTransport overrides the HTTP transport (used by tests targeting local TLS mocks).
func (p *Proxy) SetTransport(rt http.RoundTripper) {
	if rt != nil {
		p.transport = rt
		p.customTransport = true
	}
}

func (p *Proxy) DecryptToken(n *core.Node) (string, error) {
	if n.TokenEnc == "" || p.cipher == nil {
		return "", fmt.Errorf("node %s has no encrypted token", n.ID)
	}
	return p.cipher.Decrypt(n.TokenEnc, crypto.AAD("nodes", "token_enc", n.ID))
}

func (p *Proxy) BaseURL(n *core.Node) string {
	h := strings.TrimRight(strings.TrimSpace(n.Hostname), "/")
	if strings.HasPrefix(strings.ToLower(h), "https://") {
		return h
	}
	if strings.HasPrefix(strings.ToLower(h), "http://") {
		return "https://" + strings.TrimPrefix(strings.TrimPrefix(h, "http://"), "HTTP://")
	}
	return "https://" + h
}

func (p *Proxy) Forward(w http.ResponseWriter, r *http.Request, n *core.Node, targetPath string) error {
	tok, err := p.DecryptToken(n)
	if err != nil {
		return err
	}
	target, err := url.Parse(p.BaseURL(n))
	if err != nil {
		return err
	}
	if !strings.EqualFold(target.Scheme, "https") {
		return fmt.Errorf("cluster proxy requires https worker URL")
	}
	rp := &httputil.ReverseProxy{
		Transport:     p.transport,
		FlushInterval: -1, // Immediate flush for NDJSON/SSE streams.
		Director: func(req *http.Request) {
			req.URL.Scheme = "https"
			req.URL.Host = target.Host
			if targetPath != "" {
				req.URL.Path = targetPath
			}
			req.Host = target.Host
			req.Header.Set("Authorization", "Bearer "+tok)
			req.Header.Del("Cookie")
			req.Header.Del("Proxy-Authorization")
			req.Header.Del("X-Api-Key")
			for k := range req.Header {
				if strings.HasPrefix(strings.ToLower(k), "x-lightr-") {
					req.Header.Del(k)
				}
			}
		},
		ModifyResponse: func(resp *http.Response) error {
			resp.Header.Del("Set-Cookie")
			return nil
		},
		ErrorHandler: func(rw http.ResponseWriter, _ *http.Request, err error) {
			rw.Header().Set("Content-Type", "application/json")
			rw.WriteHeader(http.StatusBadGateway)
			msg, _ := json.Marshal(map[string]string{"error": "worker node unreachable: " + err.Error()})
			_, _ = rw.Write(msg)
		},
	}
	rp.ServeHTTP(w, r)
	return nil
}

func (p *Proxy) GetJSON(ctx context.Context, n *core.Node, path string) (*http.Response, error) {
	tok, err := p.DecryptToken(n)
	if err != nil {
		return nil, err
	}
	cctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, p.BaseURL(n)+path, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	cl := &http.Client{
		Transport:     p.transport,
		Timeout:       8 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := cl.Do(req)
	if err != nil {
		cancel()
		return nil, err
	}
	resp.Body = &cancelReadCloser{ReadCloser: resp.Body, cancel: cancel}
	return resp, nil
}

type cancelReadCloser struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (c *cancelReadCloser) Close() error {
	err := c.ReadCloser.Close()
	c.cancel()
	return err
}
