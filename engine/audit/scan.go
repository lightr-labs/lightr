package audit

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

// Finding is a deterministic, secret-free local security or version finding.
type Finding struct {
	ServiceID   string `json:"service_id,omitempty"`
	ServiceCode string `json:"service_code,omitempty"`
	ServiceKind string `json:"service_kind,omitempty"`
	Engine      string `json:"engine,omitempty"`
	Version     string `json:"version,omitempty"`
	Severity    string `json:"severity"` // critical | high | medium | low
	Category    string `json:"category"` // eol_version | leaked_secret | plain_secret | tls | resource_limit | db_exposure | healthcheck
	Title       string `json:"title"`
	Impact      string `json:"impact"`
	Remediation string `json:"remediation"`
	Fingerprint string `json:"fingerprint"`
}

// SanitizedPayload is the strictly secret-free structure permitted to be sent to an external AI model.
type SanitizedPayload struct {
	TotalServices int              `json:"total_services"`
	TotalDomains  int              `json:"total_domains"`
	Findings      []Finding        `json:"findings"`
	Services      []SanitizedSvc   `json:"services"`
}

type SanitizedSvc struct {
	Code       string `json:"code"`
	Kind       string `json:"kind"`
	Engine     string `json:"engine"`
	Version    string `json:"version,omitempty"`
	State      string `json:"state"`
	HasLimits  bool   `json:"has_limits"`
	AutoPort   bool   `json:"auto_port"`
}

var (
	secretKeyNameRe = regexp.MustCompile(`(?i)(secret|token|password|passwd|api_?key|private_?key|auth|credential|dsn|bearer)`)
	secretValRe     = regexp.MustCompile(`(sk-[A-Za-z0-9_-]{16,}|ghp_[A-Za-z0-9]{20,}|AKIA[0-9A-Z]{16}|xox[baprs]-[A-Za-z0-9-]{10,}|-----BEGIN [A-Z ]+PRIVATE KEY-----)`)
)

// Minimum recommended major database versions before EOL/outdated warnings trigger.
var minDBMajor = map[string]int{
	"postgres":   15,
	"pgvector":   15,
	"mysql":      8,
	"mariadb":    10,
	"redis":      7,
	"valkey":     7,
	"mongo":      6,
	"clickhouse": 23,
}

func shannonEntropy(s string) float64 {
	if len(s) == 0 {
		return 0
	}
	counts := make(map[rune]float64)
	for _, r := range s {
		counts[r]++
	}
	n := float64(len(s))
	var ent float64
	for _, c := range counts {
		p := c / n
		ent -= p * math.Log2(p)
	}
	return ent
}

func fingerprint(parts ...string) string {
	h := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return hex.EncodeToString(h[:])[:16]
}

// ScanLocal inspects services, versions, envs, domains, TLS states, and database configs
// without exposing or returning any raw secret values.
func ScanLocal(ctx context.Context, db *core.DB, redactorOut *crypto.Redactor) ([]Finding, SanitizedPayload, error) {
	svcs, err := db.ListServices(ctx, "", "")
	if err != nil {
		return nil, SanitizedPayload{}, err
	}
	doms, err := db.ListDomains(ctx, "")
	if err != nil {
		return nil, SanitizedPayload{}, err
	}
	var findings []Finding
	payload := SanitizedPayload{
		TotalServices: len(svcs),
		TotalDomains:  len(doms),
		Services:      make([]SanitizedSvc, 0, len(svcs)),
	}
	add := func(f Finding) {
		if f.Fingerprint == "" {
			f.Fingerprint = fingerprint(f.ServiceID, f.Category, f.Title)
		}
		findings = append(findings, f)
	}

	for _, sv := range svcs {
		ss := SanitizedSvc{Code: sv.Code, Kind: sv.Kind, Engine: sv.Engine, State: sv.State, AutoPort: sv.AutoPort}
		switch sv.Kind {
		case "database":
			var dsp core.DBSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &dsp)
			ver := dsp.Version
			if ver == "" {
				if spec, ok := docker.LookupDB(sv.Engine); ok {
					ver = spec.DefaultVer
				}
			}
			ss.Version = ver
			ss.HasLimits = dsp.MemoryMB > 0 || dsp.CPULimit > 0
			if dsp.PasswordPlain != "" && redactorOut != nil {
				redactorOut.Add(dsp.PasswordPlain)
			}
			if minMaj, ok := minDBMajor[strings.ToLower(sv.Engine)]; ok {
				if maj, parsed := docker.ParseMajor(ver); parsed && maj < minMaj {
					add(Finding{
						ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind, Engine: sv.Engine, Version: ver,
						Severity:    "high",
						Category:    "eol_version",
						Title:       fmt.Sprintf("Outdated %s major version (%s)", sv.Engine, ver),
						Impact:      "Older major database versions may lack security patches and face end-of-life exposure.",
						Remediation: fmt.Sprintf("Schedule a zero-data-loss major upgrade to %s %d+ via POST /v1/services/%s/upgrade.", sv.Engine, minMaj, sv.ID),
					})
				}
			}
			if !dsp.Encrypted && dsp.PasswordPlain != "" {
				add(Finding{
					ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind, Engine: sv.Engine,
					Severity:    "critical",
					Category:    "plain_secret",
					Title:       fmt.Sprintf("Database %s password stored unencrypted", sv.Code),
					Impact:      "Database credentials are stored in plaintext instead of AES-256-GCM encrypted at rest.",
					Remediation: "Enable encryption for the database service credentials and rotate the password.",
				})
			}
			if dsp.ExposeExternal && !dsp.TLSEnabled {
				add(Finding{
					ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind, Engine: sv.Engine,
					Severity:    "critical",
					Category:    "db_exposure",
					Title:       fmt.Sprintf("Database %s exposed externally without TLS", sv.Code),
					Impact:      "Credentials and query data traverse external networks in plaintext.",
					Remediation: "Disable external exposure or enable TLS certificates on the database service.",
				})
			}
		case "app":
			var sp core.AppSpec
			_ = json.Unmarshal([]byte(sv.SpecJSON), &sp)
			ss.HasLimits = sp.MemoryMB > 0 || sp.CPULimit > 0
			ss.Version = sv.Image
			if !ss.HasLimits {
				add(Finding{
					ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind, Engine: sv.Engine,
					Severity:    "low",
					Category:    "resource_limit",
					Title:       fmt.Sprintf("Service %s has no memory/CPU limits", sv.Code),
					Impact:      "A runaway process or memory leak can degrade or OOM sibling services on the host.",
					Remediation: "Configure memory_limit_mb and cpu_limit on the service.",
				})
			}
		}
		payload.Services = append(payload.Services, ss)

		// Inspect environment variables strictly for unencrypted sensitive keys or high-entropy secrets.
		if envs, err := db.ListEnvs(ctx, sv.ID); err == nil {
			for _, e := range envs {
				if e.ValuePlain != "" && redactorOut != nil {
					redactorOut.Add(e.ValuePlain)
				}
				if !e.Encrypted && e.ValuePlain != "" {
					if secretValRe.MatchString(e.ValuePlain) {
						add(Finding{
							ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind,
							Severity:    "critical",
							Category:    "leaked_secret",
							Title:       fmt.Sprintf("Plaintext API key/private key pattern in env %s on %s", e.Key, sv.Code),
							Impact:      "Known credential signature stored unencrypted in service environment metadata.",
							Remediation: "Switch the environment variable to encrypted=true and rotate the exposed credential immediately.",
							Fingerprint: fingerprint(sv.ID, "leaked_env", e.Key),
						})
					} else if secretKeyNameRe.MatchString(e.Key) || (len(e.ValuePlain) >= 28 && shannonEntropy(e.ValuePlain) >= 4.2) {
						add(Finding{
							ServiceID: sv.ID, ServiceCode: sv.Code, ServiceKind: sv.Kind,
							Severity:    "high",
							Category:    "plain_secret",
							Title:       fmt.Sprintf("Sensitive or high-entropy env %s stored unencrypted on %s", e.Key, sv.Code),
							Impact:      "Secret values are stored in plaintext and visible in non-encrypted configuration views.",
							Remediation: "Enable AES-256-GCM encryption (encrypted=true) on env " + e.Key + ".",
							Fingerprint: fingerprint(sv.ID, "plain_env", e.Key),
						})
					}
				}
			}
		}
	}

	// Inspect domains for missing HTTPS, expiring TLS certificates, or broken DNS.
	for _, d := range doms {
		if !d.HTTPS {
			add(Finding{
				ServiceID:   d.ServiceID,
				Severity:    "high",
				Category:    "tls",
				Title:       fmt.Sprintf("Domain %s does not enforce HTTPS", d.Hostname),
				Impact:      "HTTP traffic can be intercepted or downgraded by network intermediaries.",
				Remediation: "Enable HTTPS enforcement (https=true) on domain " + d.Hostname + ".",
			})
		}
		if d.DNSStatus == "caa_blocked" || d.DNSStatus == "mismatch" || d.DNSStatus == "error" {
			add(Finding{
				ServiceID:   d.ServiceID,
				Severity:    "medium",
				Category:    "tls",
				Title:       fmt.Sprintf("Domain %s DNS status is %s", d.Hostname, d.DNSStatus),
				Impact:      "Automatic TLS certificate issuance or renewal may fail.",
				Remediation: "Verify DNS A/AAAA and CAA records for " + d.Hostname + ".",
			})
		}
		if d.SSLExpiry != "" {
			if exp, err := time.Parse(time.RFC3339, d.SSLExpiry); err == nil {
				if time.Until(exp) < 14*24*time.Hour {
					sev := "medium"
					if time.Now().After(exp) {
						sev = "critical"
					}
					add(Finding{
						ServiceID:   d.ServiceID,
						Severity:    sev,
						Category:    "tls",
						Title:       fmt.Sprintf("TLS certificate expiring soon for %s", d.Hostname),
						Impact:      "Clients will encounter TLS errors once the certificate expires.",
						Remediation: "Verify DNS/ACME or upload a renewed certificate via POST /v1/domains/" + d.ID + "/tls.",
					})
				}
			}
		}
	}

	payload.Findings = findings
	return findings, payload, nil
}

// SanitizeJSON serializes the sanitized payload and runs an extra redactor sweep so
// zero plaintext secrets or 64-hex tokens can ever leave the host in an AI prompt.
func SanitizeJSON(payload SanitizedPayload, red *crypto.Redactor) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	s := string(raw)
	s = secretValRe.ReplaceAllString(s, "[redacted]")
	if red != nil {
		s = red.Scrub(s)
	} else {
		s = crypto.NewRedactor().Scrub(s)
	}
	return []byte(s), nil
}
