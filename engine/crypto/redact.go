package crypto

import (
	"net/url"
	"regexp"
	"strings"
	"sync"
)

var hex64Re = regexp.MustCompile(`\b[0-9a-fA-F]{64}\b`)

// Redactor scrubs known secret values, URL-encoded variants, Telegram bot tokens,
// and 64-character hex bearer/hook tokens from log lines before persistence or streaming.
type Redactor struct {
	mu      sync.RWMutex
	secrets []string
}

func NewRedactor(initial ...string) *Redactor {
	r := &Redactor{}
	r.Add(initial...)
	return r
}

func (r *Redactor) Add(values ...string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, v := range values {
		v = strings.TrimSpace(v)
		if len(v) < 6 {
			continue
		}
		r.secrets = append(r.secrets, v)
		if enc := url.QueryEscape(v); enc != v {
			r.secrets = append(r.secrets, enc)
		}
	}
}

func (r *Redactor) Scrub(line string) string {
	if line == "" {
		return ""
	}
	out := hex64Re.ReplaceAllString(line, "[redacted]")
	if r == nil {
		return out
	}
	r.mu.RLock()
	list := r.secrets
	r.mu.RUnlock()
	for _, s := range list {
		out = strings.ReplaceAll(out, s, "[redacted]")
	}
	return out
}
