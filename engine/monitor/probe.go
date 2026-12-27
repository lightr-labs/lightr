package monitor

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

// ProbeResult captures a single HTTP/TCP health probe outcome.
type ProbeResult struct {
	ServiceID string  `json:"service_id"`
	Name      string  `json:"name"`
	Healthy   bool    `json:"healthy"`
	LatencyMS float64 `json:"latency_ms"`
	Status    int     `json:"status,omitempty"`
	Detail    string  `json:"detail,omitempty"`
	CheckedAt string  `json:"checked_at"`
}

// DomainSSL captures TLS expiry countdown state for a verified domain.
type DomainSSL struct {
	DomainID  string  `json:"domain_id"`
	Hostname  string  `json:"hostname"`
	Healthy   bool    `json:"healthy"`
	LatencyMS float64 `json:"latency_ms"`
	Status    int     `json:"status,omitempty"`
	DaysLeft  int     `json:"days_left"`
	SSLExpiry string  `json:"ssl_expiry,omitempty"`
}

func ProbeService(ctx context.Context, sv core.Service) ProbeResult {
	res := ProbeResult{ServiceID: sv.ID, Name: sv.Name, CheckedAt: core.NowUTC()}
	if sv.ContainerIP == "" || net.ParseIP(sv.ContainerIP) == nil || sv.Port <= 0 || sv.Port > 65535 {
		res.Detail = "missing or invalid container endpoint"
		return res
	}
	addr := net.JoinHostPort(sv.ContainerIP, strconv.Itoa(sv.Port))
	start := time.Now()
	if sv.Kind == "database" {
		conn, err := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, "tcp", addr)
		res.LatencyMS = float64(time.Since(start).Microseconds()) / 1000.0
		if err != nil {
			res.Detail = err.Error()
			return res
		}
		_ = conn.Close()
		res.Healthy = true
		return res
	}
	var sp core.AppSpec
	_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
	path := strings.TrimSpace(sp.HealthcheckPath)
	if path == "" {
		path = "/"
	} else if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	if strings.HasPrefix(path, "//") || strings.ContainsAny(path, " \t\r\n@\\") {
		res.Detail = "invalid healthcheck path"
		return res
	}
	parsedPath, err := url.ParseRequestURI(path)
	if err != nil || parsedPath.Scheme != "" || parsedPath.Host != "" || parsedPath.User != nil {
		res.Detail = "invalid healthcheck path"
		return res
	}
	probeURL := url.URL{Scheme: "http", Host: addr, Path: parsedPath.Path, RawQuery: parsedPath.RawQuery}
	pCtx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, probeURL.String(), nil)
	if err != nil {
		res.Detail = err.Error()
		return res
	}
	cl := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := cl.Do(req)
	res.LatencyMS = float64(time.Since(start).Microseconds()) / 1000.0
	if err != nil {
		res.Detail = err.Error()
		return res
	}
	_ = resp.Body.Close()
	res.Status = resp.StatusCode
	if path != "" {
		res.Healthy = resp.StatusCode >= 200 && resp.StatusCode < 400
	} else {
		res.Healthy = resp.StatusCode >= 100 && resp.StatusCode < 600
	}
	if !res.Healthy {
		res.Detail = fmt.Sprintf("http %d", resp.StatusCode)
	}
	return res
}

func ProbeDomain(ctx context.Context, d core.Domain) DomainSSL {
	out := DomainSSL{DomainID: d.ID, Hostname: d.Hostname, DaysLeft: -1}
	start := time.Now()
	pCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second, Control: crypto.SafeControl(false)},
		Config:    &tls.Config{ServerName: d.Hostname, MinVersion: tls.VersionTLS12},
	}
	conn, err := dialer.DialContext(pCtx, "tcp", net.JoinHostPort(d.Hostname, "443"))
	if err == nil {
		st := conn.(*tls.Conn).ConnectionState()
		if len(st.PeerCertificates) > 0 {
			exp := st.PeerCertificates[0].NotAfter.UTC()
			out.SSLExpiry = exp.Format(time.RFC3339)
			out.DaysLeft = int(time.Until(exp).Hours() / 24)
		}
		_ = conn.Close()
	}
	req, err := http.NewRequestWithContext(pCtx, http.MethodGet, (&url.URL{Scheme: "https", Host: d.Hostname, Path: "/"}).String(), nil)
	if err != nil {
		return out
	}
	cl := &http.Client{
		Timeout:       5 * time.Second,
		Transport:     crypto.SafeTransport(false),
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := cl.Do(req)
	out.LatencyMS = float64(time.Since(start).Microseconds()) / 1000.0
	if err == nil {
		out.Status = resp.StatusCode
		out.Healthy = resp.StatusCode >= 100 && resp.StatusCode < 500
		_ = resp.Body.Close()
	}
	return out
}
