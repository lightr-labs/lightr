package dns

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-co-op/gocron/v2"

	"engine/caddy"
	"engine/core"
	"engine/crypto"
)

type Result struct {
	Hostname          string   `json:"hostname"`
	Status            string   `json:"status"` // verified, cloudflare_proxied, mismatch, nxdomain, caa_blocked
	ExpectedIPv4      string   `json:"expected_ipv4,omitempty"`
	ExpectedIPv6      string   `json:"expected_ipv6,omitempty"`
	ActualIPs         []string `json:"actual_ips,omitempty"`
	CNAME             string   `json:"cname,omitempty"`
	CAARecords        []string `json:"caa_records,omitempty"`
	CloudflareProxied bool     `json:"cloudflare_proxied"`
	SSLStatus         string   `json:"ssl_status"`
	SSLIssuer         string   `json:"ssl_issuer,omitempty"`
	SSLExpiry         string   `json:"ssl_expiry,omitempty"`
	Error             string   `json:"error,omitempty"`
	CheckedAt         string   `json:"checked_at"`
}

func Classify(hostname, expV4, expV6 string, actual []net.IP, caa []string, lookupErr error) Result {
	res := Result{Hostname: hostname, ExpectedIPv4: expV4, ExpectedIPv6: expV6, CAARecords: caa, SSLStatus: "pending", CheckedAt: core.NowUTC()}
	if lookupErr != nil && len(actual) == 0 {
		res.Status = "nxdomain"
		var de *net.DNSError
		if errors.As(lookupErr, &de) {
			res.Error = de.Error()
		} else {
			res.Error = lookupErr.Error()
		}
		return res
	}
	if len(actual) == 0 {
		res.Status = "nxdomain"
		return res
	}
	for _, ip := range actual {
		res.ActualIPs = append(res.ActualIPs, ip.String())
		if IsCloudflare(ip) {
			res.CloudflareProxied = true
		}
	}
	if !CAAPermits(caa) {
		res.Status = "caa_blocked"
		return res
	}
	if res.CloudflareProxied {
		res.Status = "cloudflare_proxied"
		return res
	}
	for _, ip := range actual {
		s := ip.String()
		if (expV4 != "" && s == expV4) || (expV6 != "" && s == expV6) {
			res.Status = "verified"
			return res
		}
	}
	if expV4 == "" && expV6 == "" {
		for _, ip := range actual {
			if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
				res.Status = "mismatch"
				return res
			}
		}
		res.Status = "verified"
		return res
	}
	res.Status = "mismatch"
	return res
}

func CAAPermits(records []string) bool {
	if len(records) == 0 {
		return true
	}
	hasIssue := false
	for _, raw := range records {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 3 {
			continue
		}
		tag := strings.ToLower(fields[1])
		if tag != "issue" && tag != "issuewild" {
			continue
		}
		hasIssue = true
		val := strings.Trim(strings.Join(fields[2:], " "), `"`)
		if idx := strings.IndexByte(val, ';'); idx >= 0 {
			val = val[:idx]
		}
		ca := strings.ToLower(strings.TrimSpace(val))
		if ca == "letsencrypt.org" {
			return true
		}
	}
	return !hasIssue
}

type Verifier struct {
	db         *core.DB
	caddy      *caddy.Client
	overrideV4 string
	overrideV6 string
	mu         sync.Mutex
	cachedV4   string
	cachedV6   string
	cacheUntil time.Time
	scheduler  gocron.Scheduler
}

func NewVerifier(db *core.DB, c *caddy.Client, v4, v6 string) (*Verifier, error) {
	s, err := gocron.NewScheduler()
	if err != nil {
		return nil, err
	}
	return &Verifier{db: db, caddy: c, overrideV4: v4, overrideV6: v6, scheduler: s}, nil
}

func (v *Verifier) Start(ctx context.Context) {
	_, _ = v.scheduler.NewJob(gocron.DurationJob(2*time.Minute), gocron.NewTask(func() { v.VerifyPending(ctx) }))
	v.scheduler.Start()
}

func (v *Verifier) Stop() {
	if v.scheduler != nil {
		_ = v.scheduler.Shutdown()
	}
}

func (v *Verifier) VerifyPending(ctx context.Context) {
	pending, err := v.db.ListPendingDomains(ctx)
	if err != nil || len(pending) == 0 {
		return
	}
	synced := false
	for _, d := range pending {
		if res, err := v.VerifyDomain(ctx, d.ID); err == nil && (res.Status == "verified" || res.Status == "cloudflare_proxied") {
			synced = true
		}
	}
	if synced && v.caddy != nil {
		if err := v.caddy.Sync(ctx); err != nil {
			slog.Warn("caddy sync after dns verify failed", "err", err)
		}
	}
}

func (v *Verifier) PublicIPs(ctx context.Context) (string, string) {
	if v.overrideV4 != "" || v.overrideV6 != "" {
		return v.overrideV4, v.overrideV6
	}
	v.mu.Lock()
	if time.Now().Before(v.cacheUntil) {
		a, b := v.cachedV4, v.cachedV6
		v.mu.Unlock()
		return a, b
	}
	v.mu.Unlock()
	a := fetchIP(ctx, "https://api4.ipify.org")
	b := fetchIP(ctx, "https://api6.ipify.org")
	v.mu.Lock()
	v.cachedV4, v.cachedV6, v.cacheUntil = a, b, time.Now().Add(15*time.Minute)
	v.mu.Unlock()
	return a, b
}

func (v *Verifier) Check(ctx context.Context, hostname string) Result {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	v4, v6 := v.PublicIPs(ctx)
	var ips []net.IP
	var lerr error
	for _, addr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "udp", addr) }}
		found, err := r.LookupIPAddr(ctx, host)
		if err == nil {
			for _, a := range found {
				ips = append(ips, a.IP)
			}
			lerr = nil
			break
		}
		lerr = err
	}
	res := Classify(host, v4, v6, ips, nil, lerr)
	if res.Status == "verified" || res.Status == "cloudflare_proxied" {
		res.SSLIssuer, res.SSLExpiry, res.SSLStatus = ProbeTLS(ctx, host)
	}
	return res
}

func (v *Verifier) VerifyDomain(ctx context.Context, domainID string) (Result, error) {
	dom, err := v.db.GetDomain(ctx, domainID)
	if err != nil {
		return Result{}, err
	}
	res := v.Check(ctx, dom.Hostname)
	raw, _ := json.Marshal(res)
	dom.DNSStatus, dom.DNSJSON, dom.SSLStatus, dom.SSLExpiry = res.Status, string(raw), res.SSLStatus, res.SSLExpiry
	if err := v.db.UpdateDomain(ctx, dom); err != nil {
		return res, err
	}
	if (res.Status == "verified" || res.Status == "cloudflare_proxied") && v.caddy != nil {
		_ = v.caddy.Sync(ctx)
	}
	return res, nil
}

func fetchIP(ctx context.Context, url string) string {
	c, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(c, http.MethodGet, url, nil)
	if err != nil {
		return ""
	}
	cli := &http.Client{
		Timeout:       3 * time.Second,
		Transport:     crypto.SafeTransport(false),
		CheckRedirect: crypto.SafeCheckRedirect(false),
	}
	resp, err := cli.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 128))
	s := strings.TrimSpace(string(b))
	if net.ParseIP(s) == nil {
		return ""
	}
	return s
}
