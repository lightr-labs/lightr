package dns

import (
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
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

type RecordHint struct {
	Type    string `json:"type"`              // A | AAAA | CNAME
	Name    string `json:"name"`              // exact hostname or *.base
	Value   string `json:"value"`             // expected IPv4, IPv6, or target host
	Purpose string `json:"purpose,omitempty"` // primary | ipv6 | alias
}

type CheckItem struct {
	ID     string `json:"id"`     // dns | wildcard | caa | tls
	Label  string `json:"label"`  // human label
	Status string `json:"status"` // pass | warn | fail | pending
	Detail string `json:"detail"`
}

type Result struct {
	Hostname          string       `json:"hostname"`
	Status            string       `json:"status"` // verified, cloudflare_proxied, mismatch, nxdomain, caa_blocked
	ExpectedIPv4      string       `json:"expected_ipv4,omitempty"`
	ExpectedIPv6      string       `json:"expected_ipv6,omitempty"`
	TargetHostname    string       `json:"target_hostname,omitempty"`
	ActualIPs         []string     `json:"actual_ips,omitempty"`
	CNAME             string       `json:"cname,omitempty"`
	CAARecords        []string     `json:"caa_records,omitempty"`
	CAAAllowed        bool         `json:"caa_allowed"`
	CloudflareProxied bool         `json:"cloudflare_proxied"`
	Wildcard          bool         `json:"is_wildcard,omitempty"`
	WildcardProbeHost string       `json:"wildcard_probe_host,omitempty"`
	RequiredRecords   []RecordHint `json:"required_records,omitempty"`
	Checks            []CheckItem  `json:"checks,omitempty"`
	SSLStatus         string       `json:"ssl_status"`
	TLSMode           string       `json:"tls_mode,omitempty"` // dns01 | on_demand_http01
	SSLIssuer         string       `json:"ssl_issuer,omitempty"`
	SSLExpiry         string       `json:"ssl_expiry,omitempty"`
	TLSError          string       `json:"tls_error,omitempty"`
	Error             string       `json:"error,omitempty"`
	CheckedAt         string       `json:"checked_at"`
}

func BuildRequiredRecords(hostname, expV4, expV6, targetHost string, wildcard bool) []RecordHint {
	name := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	if wildcard && name != "" && !strings.HasPrefix(name, "*.") {
		name = "*." + name
	}
	if name == "" {
		return nil
	}
	var hints []RecordHint
	if expV4 != "" {
		hints = append(hints, RecordHint{
			Type:    "A",
			Name:    name,
			Value:   expV4,
			Purpose: "primary",
		})
	}
	if expV6 != "" {
		hints = append(hints, RecordHint{
			Type:    "AAAA",
			Name:    name,
			Value:   expV6,
			Purpose: "ipv6",
		})
	}
	th := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(targetHost)), ".")
	if th != "" && th != name && th != strings.TrimPrefix(name, "*.") {
		hints = append(hints, RecordHint{
			Type:    "CNAME",
			Name:    name,
			Value:   th,
			Purpose: "alias",
		})
	}
	return hints
}

func BuildChecks(res Result) []CheckItem {
	checks := make([]CheckItem, 0, 4)

	// 1. DNS resolution check
	dnsStatus := "pending"
	dnsDetail := "No DNS records returned."
	switch res.Status {
	case "verified":
		dnsStatus = "pass"
		if len(res.ActualIPs) > 0 {
			dnsDetail = "Resolved to " + strings.Join(res.ActualIPs, ", ")
		} else {
			dnsDetail = "Resolved to server."
		}
	case "cloudflare_proxied":
		dnsStatus = "warn"
		dnsDetail = "Proxied via CDN (" + strings.Join(res.ActualIPs, ", ") + ")."
	case "caa_blocked":
		dnsStatus = "pass"
		if len(res.ActualIPs) > 0 {
			dnsDetail = "Resolved to " + strings.Join(res.ActualIPs, ", ")
		} else {
			dnsDetail = "Record resolves."
		}
	case "mismatch":
		dnsStatus = "fail"
		exp := make([]string, 0, 2)
		if res.ExpectedIPv4 != "" {
			exp = append(exp, res.ExpectedIPv4)
		}
		if res.ExpectedIPv6 != "" {
			exp = append(exp, res.ExpectedIPv6)
		}
		if len(exp) > 0 {
			dnsDetail = fmt.Sprintf("Found %s; expected %s.", strings.Join(res.ActualIPs, ", "), strings.Join(exp, " / "))
		} else {
			dnsDetail = "Resolved to non-public address: " + strings.Join(res.ActualIPs, ", ")
		}
	case "nxdomain":
		dnsStatus = "fail"
		if res.Error != "" {
			dnsDetail = res.Error
		} else {
			dnsDetail = "No A, AAAA, or CNAME record found."
		}
	}
	checks = append(checks, CheckItem{
		ID:     "dns",
		Label:  "DNS resolution",
		Status: dnsStatus,
		Detail: dnsDetail,
	})

	// 2. Wildcard probe check (preview domains)
	if res.Wildcard {
		wcStatus := "fail"
		wcDetail := "Wildcard probe did not resolve to this server."
		if res.Status == "verified" || res.Status == "caa_blocked" {
			wcStatus = "pass"
			wcDetail = res.WildcardProbeHost + " matched server target."
		} else if res.Status == "cloudflare_proxied" {
			wcStatus = "warn"
			wcDetail = res.WildcardProbeHost + " resolved through CDN proxy."
		} else if res.WildcardProbeHost != "" {
			wcDetail = "Probe " + res.WildcardProbeHost + " failed: " + dnsDetail
		}
		checks = append(checks, CheckItem{
			ID:     "wildcard",
			Label:  "Wildcard record",
			Status: wcStatus,
			Detail: wcDetail,
		})
	}

	// 3. CAA record check for ACME / Let's Encrypt issuance
	caaStatus := "pass"
	caaDetail := "No blocking CAA records."
	if !res.CAAAllowed {
		caaStatus = "fail"
		caaDetail = "CAA blocks letsencrypt.org: " + strings.Join(res.CAARecords, "; ")
	} else if len(res.CAARecords) > 0 {
		caaDetail = "Permits letsencrypt.org (" + strings.Join(res.CAARecords, "; ") + ")."
	}
	checks = append(checks, CheckItem{
		ID:     "caa",
		Label:  "CAA issuance",
		Status: caaStatus,
		Detail: caaDetail,
	})

	// 4. TLS certificate check
	tlsStatus := "pending"
	tlsDetail := "Awaiting DNS verification."
	if res.Wildcard && res.TLSMode == "on_demand_http01" {
		if !res.CAAAllowed {
			tlsStatus = "fail"
			tlsDetail = "Blocked by CAA policy."
		} else if res.Status == "verified" || res.Status == "cloudflare_proxied" {
			tlsStatus = "pass"
			tlsDetail = "On-Demand HTTP-01 (per preview subdomain) ready for registered " + res.Hostname + " hosts."
		} else {
			tlsStatus = "pending"
			tlsDetail = "On-Demand HTTP-01 will activate once wildcard DNS resolves to this server."
		}
	} else {
		switch res.SSLStatus {
		case "active":
			tlsStatus = "pass"
			parts := make([]string, 0, 2)
			if res.SSLIssuer != "" {
				parts = append(parts, res.SSLIssuer)
			}
			if len(res.SSLExpiry) >= 10 {
				parts = append(parts, "expires "+res.SSLExpiry[:10])
			}
			if res.Wildcard && res.TLSMode == "dns01" {
				if len(parts) > 0 {
					tlsDetail = "Wildcard DNS-01 active (" + strings.Join(parts, ", ") + ")."
				} else {
					tlsDetail = "Wildcard DNS-01 certificate active."
				}
			} else if len(parts) > 0 {
				tlsDetail = "Active (" + strings.Join(parts, ", ") + ")."
			} else {
				tlsDetail = "Certificate active."
			}
		case "error":
			tlsStatus = "fail"
			if res.TLSError != "" {
				tlsDetail = res.TLSError
			} else {
				tlsDetail = "Certificate error or expired."
			}
		default:
			if res.Status == "verified" || res.Status == "cloudflare_proxied" {
				tlsStatus = "pending"
				if res.Wildcard && res.TLSMode == "dns01" {
					if res.TLSError != "" {
						tlsDetail = "Wildcard DNS-01 awaiting certificate issuance (" + res.TLSError + ")."
					} else {
						tlsDetail = "Wildcard DNS-01 configured — awaiting wildcard certificate issuance."
					}
				} else if res.TLSError != "" {
					tlsDetail = res.TLSError
				} else {
					tlsDetail = "Awaiting certificate issuance."
				}
			} else if !res.CAAAllowed {
				tlsStatus = "fail"
				tlsDetail = "Blocked by CAA policy."
			}
		}
	}
	checks = append(checks, CheckItem{
		ID:     "tls",
		Label:  "TLS certificate",
		Status: tlsStatus,
		Detail: tlsDetail,
	})

	return checks
}

func Classify(hostname, expV4, expV6 string, actual []net.IP, caa []string, lookupErr error) Result {
	return ClassifyFor(hostname, expV4, expV6, actual, caa, lookupErr, false)
}

func ClassifyFor(hostname, expV4, expV6 string, actual []net.IP, caa []string, lookupErr error, wildcard bool) Result {
	caaOK := CAAPermitsFor(caa, wildcard)
	res := Result{
		Hostname:        hostname,
		ExpectedIPv4:    expV4,
		ExpectedIPv6:    expV6,
		CAARecords:      caa,
		CAAAllowed:      caaOK,
		RequiredRecords: BuildRequiredRecords(hostname, expV4, expV6, "", false),
		SSLStatus:       "pending",
		CheckedAt:       core.NowUTC(),
	}
	if lookupErr != nil && len(actual) == 0 {
		res.Status = "nxdomain"
		var de *net.DNSError
		if errors.As(lookupErr, &de) {
			if de.IsNotFound {
				res.Error = "No A or AAAA record found for " + hostname + " (checked 1.1.1.1, 8.8.8.8)."
			} else if de.IsTimeout {
				res.Error = "DNS lookup timed out for " + hostname + " (checked 1.1.1.1, 8.8.8.8)."
			} else {
				res.Error = strings.TrimSpace(de.Err) + " for " + hostname + " (checked 1.1.1.1, 8.8.8.8)."
			}
		} else {
			res.Error = lookupErr.Error()
		}
		res.Checks = BuildChecks(res)
		return res
	}
	if len(actual) == 0 {
		res.Status = "nxdomain"
		res.Checks = BuildChecks(res)
		return res
	}
	for _, ip := range actual {
		res.ActualIPs = append(res.ActualIPs, ip.String())
		if IsCloudflare(ip) {
			res.CloudflareProxied = true
		}
	}
	if !caaOK {
		res.Status = "caa_blocked"
		res.Checks = BuildChecks(res)
		return res
	}
	if res.CloudflareProxied {
		res.Status = "cloudflare_proxied"
		res.Checks = BuildChecks(res)
		return res
	}
	for _, ip := range actual {
		s := ip.String()
		if (expV4 != "" && s == expV4) || (expV6 != "" && s == expV6) {
			res.Status = "verified"
			res.Checks = BuildChecks(res)
			return res
		}
	}
	if expV4 == "" && expV6 == "" {
		for _, ip := range actual {
			if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
				res.Status = "mismatch"
				res.Checks = BuildChecks(res)
				return res
			}
		}
		res.Status = "verified"
		res.Checks = BuildChecks(res)
		return res
	}
	res.Status = "mismatch"
	res.Checks = BuildChecks(res)
	return res
}

func CAAPermits(records []string) bool {
	return CAAPermitsFor(records, false)
}

// CAAPermitsFor evaluates RFC 8659 CAA records. When wildcard is true (DNS-01 *.base),
// issuewild takes precedence over issue whenever at least one issuewild tag exists.
func CAAPermitsFor(records []string, wildcard bool) bool {
	if len(records) == 0 {
		return true
	}
	var hasIssue, issueOK bool
	var hasWild, wildOK bool
	for _, raw := range records {
		fields := strings.Fields(strings.TrimSpace(raw))
		if len(fields) < 3 {
			continue
		}
		tag := strings.ToLower(fields[1])
		if tag != "issue" && tag != "issuewild" {
			continue
		}
		val := strings.Trim(strings.Join(fields[2:], " "), `"`)
		if idx := strings.IndexByte(val, ';'); idx >= 0 {
			val = val[:idx]
		}
		ca := strings.ToLower(strings.TrimSpace(val))
		ok := ca == "letsencrypt.org"
		if tag == "issuewild" {
			hasWild = true
			if ok {
				wildOK = true
			}
		} else {
			hasIssue = true
			if ok {
				issueOK = true
			}
		}
	}
	if wildcard && hasWild {
		return wildOK
	}
	if !hasIssue {
		return true
	}
	return issueOK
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
	return v.checkHost(ctx, hostname, true)
}

func (v *Verifier) checkHost(ctx context.Context, hostname string, probeTLS bool) Result {
	host := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(hostname)), ".")
	v4, v6 := v.PublicIPs(ctx)
	var ips []net.IP
	var lerr error
	var cname string
	for _, addr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		r := &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, _, _ string) (net.Conn, error) { return (&net.Dialer{Timeout: 4 * time.Second}).DialContext(ctx, "udp", addr) }}
		found, err := r.LookupIPAddr(ctx, host)
		if err == nil {
			for _, a := range found {
				ips = append(ips, a.IP)
			}
			lerr = nil
			if cn, cnErr := r.LookupCNAME(ctx, host); cnErr == nil {
				cnClean := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(cn)), ".")
				if cnClean != "" && cnClean != host {
					cname = cnClean
				}
			}
			break
		}
		lerr = err
	}
	caa := lookupCAA(ctx, host)
	res := Classify(host, v4, v6, ips, caa, lerr)
	res.CNAME = cname
	if probeTLS && (res.Status == "verified" || res.Status == "cloudflare_proxied") {
		res.SSLIssuer, res.SSLExpiry, res.SSLStatus, res.TLSError = ProbeTLSDetail(ctx, host)
	}
	res.Checks = BuildChecks(res)
	return res
}

func (v *Verifier) CheckWildcard(ctx context.Context, rawBase string) Result {
	return v.CheckWildcardWithMode(ctx, rawBase, "on_demand_http01")
}

// CheckWildcardWithMode verifies wildcard DNS resolution and reports TLS readiness according to
// the configured preview TLS mode: "dns01" (wildcard cert via DNS provider) or "on_demand_http01"
// (per-subdomain HTTP-01 via Caddy On-Demand TLS with strict ask allowlist).
func (v *Verifier) CheckWildcardWithMode(ctx context.Context, rawBase, tlsMode string) Result {
	base := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(rawBase)), ".")
	for strings.HasPrefix(base, "*.") {
		base = strings.TrimPrefix(base, "*.")
	}
	base = strings.TrimPrefix(base, ".")
	mode := strings.TrimSpace(strings.ToLower(tlsMode))
	if mode != "dns01" {
		mode = "on_demand_http01"
	}
	if base == "" {
		return Result{Hostname: "", Status: "nxdomain", CAAAllowed: true, SSLStatus: "pending", TLSMode: mode, CheckedAt: core.NowUTC()}
	}
	buf := make([]byte, 4)
	_, _ = rand.Read(buf)
	probeHost := "probe-" + hex.EncodeToString(buf) + "." + base
	res := v.checkHost(ctx, probeHost, mode == "dns01")
	res.Hostname = "*." + base
	res.Wildcard = true
	res.TLSMode = mode
	res.WildcardProbeHost = probeHost
	if mode == "dns01" {
		// Re-evaluate RFC 8659 issuewild precedence for true wildcard DNS-01 certs.
		res.CAAAllowed = CAAPermitsFor(res.CAARecords, true)
		if !res.CAAAllowed && len(res.ActualIPs) > 0 {
			res.Status = "caa_blocked"
			res.SSLStatus = "error"
			res.TLSError = "CAA issuewild blocks letsencrypt.org wildcard issuance."
		}
	} else {
		// Under Manual DNS, HTTP-01 cannot issue a wildcard cert and Caddy's ask allowlist
		// intentionally rejects random unregistered probe hosts. Report On-Demand HTTP-01
		// ready once wildcard DNS + CAA pass rather than showing a false tls: internal error.
		if !res.CAAAllowed {
			res.SSLStatus = "error"
			res.TLSError = "CAA blocks letsencrypt.org issuance."
		} else if res.Status == "verified" || res.Status == "cloudflare_proxied" {
			res.SSLStatus = "active"
			res.TLSError = ""
		} else {
			res.SSLStatus = "pending"
			res.TLSError = ""
		}
	}
	res.RequiredRecords = BuildRequiredRecords("*."+base, res.ExpectedIPv4, res.ExpectedIPv6, res.TargetHostname, true)
	res.Checks = BuildChecks(res)
	return res
}

// lookupCAA performs an RFC 8659 DNS CAA (TYPE 257) query, walking up parent
// labels when the queried host returns no explicit CAA records.
func lookupCAA(ctx context.Context, host string) []string {
	cur := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	for i := 0; i < 6; i++ {
		if strings.Count(cur, ".") < 1 {
			break
		}
		if recs := queryCAARecords(ctx, cur); len(recs) > 0 {
			return recs
		}
		idx := strings.IndexByte(cur, '.')
		if idx < 0 {
			break
		}
		cur = cur[idx+1:]
	}
	return nil
}

func queryCAARecords(ctx context.Context, name string) []string {
	msg, txID, err := buildDNSQuery(name, 257)
	if err != nil {
		return nil
	}
	for _, addr := range []string{"1.1.1.1:53", "8.8.8.8:53"} {
		d := net.Dialer{Timeout: 3 * time.Second}
		conn, err := d.DialContext(ctx, "udp", addr)
		if err != nil {
			continue
		}
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		_, wErr := conn.Write(msg)
		if wErr != nil {
			_ = conn.Close()
			continue
		}
		buf := make([]byte, 1500)
		n, rErr := conn.Read(buf)
		_ = conn.Close()
		if rErr != nil || n < 12 {
			continue
		}
		if recs, ok := parseCAAResponse(buf[:n], txID); ok {
			return recs
		}
	}
	return nil
}

func buildDNSQuery(name string, qtype uint16) ([]byte, uint16, error) {
	idBuf := make([]byte, 2)
	if _, err := rand.Read(idBuf); err != nil {
		return nil, 0, err
	}
	txID := binary.BigEndian.Uint16(idBuf)
	buf := make([]byte, 12, 64)
	binary.BigEndian.PutUint16(buf[0:2], txID)
	binary.BigEndian.PutUint16(buf[2:4], 0x0100) // recursion desired
	binary.BigEndian.PutUint16(buf[4:6], 1)      // QDCOUNT=1
	labels := strings.Split(strings.TrimSuffix(name, "."), ".")
	for _, lbl := range labels {
		if len(lbl) == 0 || len(lbl) > 63 {
			return nil, 0, errors.New("invalid dns label")
		}
		buf = append(buf, byte(len(lbl)))
		buf = append(buf, lbl...)
	}
	buf = append(buf, 0)
	tail := make([]byte, 4)
	binary.BigEndian.PutUint16(tail[0:2], qtype)
	binary.BigEndian.PutUint16(tail[2:4], 1) // QCLASS=IN
	buf = append(buf, tail...)
	return buf, txID, nil
}

func skipDNSName(msg []byte, offset int) (int, bool) {
	for i := 0; i < 64 && offset < len(msg); i++ {
		l := int(msg[offset])
		if l == 0 {
			return offset + 1, true
		}
		if l&0xC0 == 0xC0 {
			if offset+1 >= len(msg) {
				return 0, false
			}
			return offset + 2, true
		}
		if l > 63 || offset+1+l > len(msg) {
			return 0, false
		}
		offset += 1 + l
	}
	return 0, false
}

func parseCAAResponse(msg []byte, txID uint16) ([]string, bool) {
	if len(msg) < 12 {
		return nil, false
	}
	if binary.BigEndian.Uint16(msg[0:2]) != txID {
		return nil, false
	}
	qdCount := int(binary.BigEndian.Uint16(msg[4:6]))
	anCount := int(binary.BigEndian.Uint16(msg[6:8]))
	off := 12
	for i := 0; i < qdCount; i++ {
		next, ok := skipDNSName(msg, off)
		if !ok || next+4 > len(msg) {
			return nil, false
		}
		off = next + 4
	}
	var out []string
	for i := 0; i < anCount; i++ {
		next, ok := skipDNSName(msg, off)
		if !ok || next+10 > len(msg) {
			return out, true
		}
		rtype := binary.BigEndian.Uint16(msg[next : next+2])
		rdLen := int(binary.BigEndian.Uint16(msg[next+8 : next+10]))
		rStart := next + 10
		if rStart+rdLen > len(msg) {
			return out, true
		}
		if rtype == 257 && rdLen >= 2 {
			rdata := msg[rStart : rStart+rdLen]
			flags := rdata[0]
			tagLen := int(rdata[1])
			if 2+tagLen <= len(rdata) {
				tag := string(rdata[2 : 2+tagLen])
				val := string(rdata[2+tagLen:])
				out = append(out, fmt.Sprintf("%d %s %q", flags, tag, val))
			}
		}
		off = rStart + rdLen
	}
	return out, true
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
