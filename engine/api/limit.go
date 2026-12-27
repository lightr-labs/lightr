package api

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"engine/caddy"
)

const maxLimiterBuckets = 16384

var cfNets []*net.IPNet

func init() {
	for _, c := range caddy.CloudflareTrustedCIDRs {
		if _, ipn, err := net.ParseCIDR(c); err == nil {
			cfNets = append(cfNets, ipn)
		}
	}
}

func isTrustedCF(ip net.IP) bool {
	if ip == nil {
		return false
	}
	for _, n := range cfNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

type bucket struct {
	tokens float64
	last   time.Time
}

// Limiter is a lightweight in-memory per-IP token bucket for hooks, webhooks, and auth failures.
type Limiter struct {
	mu      sync.Mutex
	rate    float64 // tokens per second
	burst   float64
	buckets map[string]*bucket
}

func NewLimiter(perMinute int) *Limiter {
	if perMinute <= 0 {
		perMinute = 30
	}
	return &Limiter{
		rate:    float64(perMinute) / 60.0,
		burst:   float64(perMinute),
		buckets: make(map[string]*bucket),
	}
}

func (l *Limiter) Allow(ip string) (bool, int) {
	now := time.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.buckets) > 4096 {
		for k, b := range l.buckets {
			if now.Sub(b.last) > 10*time.Minute {
				delete(l.buckets, k)
			}
		}
	}
	b := l.buckets[ip]
	if b == nil {
		if len(l.buckets) >= maxLimiterBuckets {
			var oldestK string
			var oldestT time.Time
			for k, cand := range l.buckets {
				if oldestK == "" || cand.last.Before(oldestT) {
					oldestK, oldestT = k, cand.last
				}
			}
			if oldestK != "" {
				delete(l.buckets, oldestK)
			}
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[ip] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.last = now
	b.tokens += elapsed * l.rate
	if b.tokens > l.burst {
		b.tokens = l.burst
	}
	if b.tokens >= 1 {
		b.tokens -= 1
		return true, 0
	}
	wait := int((1-b.tokens)/l.rate) + 1
	return false, max(wait, 1)
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(strings.TrimSpace(host))
	if peer != nil && isTrustedCF(peer) {
		if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" && net.ParseIP(cf) != nil {
			return cf
		}
	}
	if peer != nil && peer.IsLoopback() {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if net.ParseIP(first) != nil {
				return first
			}
		}
	}
	return host
}

func (s *Server) rateLimit(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if s.hookLim != nil {
			if ok, retry := s.hookLim.Allow(clientIP(r)); !ok {
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				writeErr(w, http.StatusTooManyRequests, "rate limit exceeded")
				return
			}
		}
		next(w, r)
	}
}
