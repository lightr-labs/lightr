package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

type Domain struct {
	ID            string `json:"id"`
	ServiceID     string `json:"service_id"`
	Hostname      string `json:"hostname"`
	Kind          string `json:"kind"` // prod | preview
	Port          int    `json:"port"`
	HTTPS         bool   `json:"https"`
	DNSStatus     string `json:"dns_status"`
	SSLStatus     string `json:"ssl_status"`
	SSLExpiry     string `json:"ssl_expiry,omitempty"`
	TLSMode       string `json:"tls_mode"` // auto | custom | dns01
	CertEnc       string `json:"-"`
	KeyEnc        string `json:"-"`
	HasTLSCert    bool   `json:"has_tls_cert"`
	DNSProviderID string `json:"dns_provider_id,omitempty"`
	DNSJSON       string `json:"-"` // hydrated from domain_dns_checks/domain_dns_records
	CaddyJSON     string `json:"-"` // stored in rules (kind='custom_proxy')
	CreatedAt     string `json:"created_at"`
	UpdatedAt     string `json:"updated_at"`
}

const domainCols = `id, service_id, dns_provider_id, hostname, kind, port, https, tls_mode, cert_enc, key_enc, dns_status, ssl_status, ssl_expiry, created_at, updated_at`

func scanDomain(sc interface{ Scan(...any) error }) (*Domain, error) {
	var dom Domain
	var https int
	var dnsProv sql.NullString
	if err := sc.Scan(
		&dom.ID, &dom.ServiceID, &dnsProv, &dom.Hostname, &dom.Kind, &dom.Port, &https,
		&dom.TLSMode, &dom.CertEnc, &dom.KeyEnc, &dom.DNSStatus, &dom.SSLStatus, &dom.SSLExpiry,
		&dom.CreatedAt, &dom.UpdatedAt,
	); err != nil {
		return nil, err
	}
	dom.HTTPS = https != 0
	if dom.Kind == "" {
		dom.Kind = "prod"
	}
	if dom.TLSMode == "" {
		dom.TLSMode = "auto"
	}
	dom.HasTLSCert = dom.CertEnc != "" && dom.KeyEnc != ""
	dom.DNSProviderID = dnsProv.String
	dom.DNSJSON = "{}"
	return &dom, nil
}

func (d *DB) hydrateDomain(ctx context.Context, dom *Domain) {
	var status, expV4, expV6, cname, sslStatus, sslIssuer, sslExpiry, errMsg, checkedAt string
	var cf int
	err := d.sql.QueryRowContext(ctx, `
		SELECT status, expected_ipv4, expected_ipv6, cname, cloudflare_proxied, ssl_status, ssl_issuer, ssl_expiry, error, checked_at
		FROM domain_dns_checks WHERE domain_id = ?`, dom.ID).
		Scan(&status, &expV4, &expV6, &cname, &cf, &sslStatus, &sslIssuer, &sslExpiry, &errMsg, &checkedAt)
	if err == nil {
		var ips, caas []string
		rows, rErr := d.sql.QueryContext(ctx, `SELECT kind, value FROM domain_dns_records WHERE domain_id = ? ORDER BY kind ASC, value ASC`, dom.ID)
		if rErr == nil {
			for rows.Next() {
				var k, v string
				if rows.Scan(&k, &v) == nil {
					if k == "ip" {
						ips = append(ips, v)
					} else if k == "caa" {
						caas = append(caas, v)
					}
				}
			}
			_ = rows.Close()
		}
		b, _ := json.Marshal(map[string]any{
			"hostname":           dom.Hostname,
			"status":             status,
			"expected_ipv4":      expV4,
			"expected_ipv6":      expV6,
			"actual_ips":         ips,
			"cname":              cname,
			"caa_records":        caas,
			"cloudflare_proxied": cf != 0,
			"ssl_status":         sslStatus,
			"ssl_issuer":         sslIssuer,
			"ssl_expiry":         sslExpiry,
			"error":              errMsg,
			"checked_at":         checkedAt,
		})
		dom.DNSJSON = string(b)
	}
	var custom string
	if err := d.sql.QueryRowContext(ctx, `SELECT config_plain FROM rules WHERE domain_id = ? AND kind = 'custom_proxy' AND enabled = 1 ORDER BY priority ASC LIMIT 1`, dom.ID).Scan(&custom); err == nil {
		dom.CaddyJSON = custom
	}
}

func saveDomainExtrasConn(ctx context.Context, conn *sql.Conn, dom *Domain) error {
	if strings.TrimSpace(dom.DNSJSON) != "" && strings.TrimSpace(dom.DNSJSON) != "{}" {
		var dr struct {
			Status            string   `json:"status"`
			ExpectedIPv4      string   `json:"expected_ipv4"`
			ExpectedIPv6      string   `json:"expected_ipv6"`
			ActualIPs         []string `json:"actual_ips"`
			CNAME             string   `json:"cname"`
			CAARecords        []string `json:"caa_records"`
			CloudflareProxied bool     `json:"cloudflare_proxied"`
			SSLStatus         string   `json:"ssl_status"`
			SSLIssuer         string   `json:"ssl_issuer"`
			SSLExpiry         string   `json:"ssl_expiry"`
			Error             string   `json:"error"`
			CheckedAt         string   `json:"checked_at"`
		}
		if json.Unmarshal([]byte(dom.DNSJSON), &dr) == nil {
			if dr.Status == "" {
				dr.Status = dom.DNSStatus
			}
			if dr.SSLStatus == "" {
				dr.SSLStatus = dom.SSLStatus
			}
			if _, err := conn.ExecContext(ctx, `
				INSERT INTO domain_dns_checks (domain_id, status, expected_ipv4, expected_ipv6, cname, cloudflare_proxied, ssl_status, ssl_issuer, ssl_expiry, error, checked_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
				ON CONFLICT(domain_id) DO UPDATE SET
					status = excluded.status, expected_ipv4 = excluded.expected_ipv4, expected_ipv6 = excluded.expected_ipv6,
					cname = excluded.cname, cloudflare_proxied = excluded.cloudflare_proxied, ssl_status = excluded.ssl_status,
					ssl_issuer = excluded.ssl_issuer, ssl_expiry = excluded.ssl_expiry, error = excluded.error, checked_at = excluded.checked_at`,
				dom.ID, dr.Status, dr.ExpectedIPv4, dr.ExpectedIPv6, dr.CNAME, boolToInt(dr.CloudflareProxied), dr.SSLStatus, dr.SSLIssuer, dr.SSLExpiry, dr.Error, dr.CheckedAt,
			); err != nil {
				return err
			}
			if _, err := conn.ExecContext(ctx, `DELETE FROM domain_dns_records WHERE domain_id = ?`, dom.ID); err != nil {
				return err
			}
			for _, ip := range dr.ActualIPs {
				if ip != "" {
					_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO domain_dns_records (domain_id, kind, value) VALUES (?, 'ip', ?)`, dom.ID, ip)
				}
			}
			for _, caa := range dr.CAARecords {
				if caa != "" {
					_, _ = conn.ExecContext(ctx, `INSERT OR IGNORE INTO domain_dns_records (domain_id, kind, value) VALUES (?, 'caa', ?)`, dom.ID, caa)
				}
			}
		}
	}
	if strings.TrimSpace(dom.CaddyJSON) != "" {
		now := NowUTC()
		if _, err := conn.ExecContext(ctx, `DELETE FROM rules WHERE domain_id = ? AND kind = 'custom_proxy'`, dom.ID); err != nil {
			return err
		}
		if _, err := conn.ExecContext(ctx, `
			INSERT INTO rules (id, domain_id, kind, name, config_enc, config_plain, encrypted, priority, enabled, created_at, updated_at)
			VALUES (?, ?, 'custom_proxy', 'custom-proxy', NULL, ?, 0, 900, 1, ?, ?)`,
			migID(), dom.ID, dom.CaddyJSON, now, now,
		); err != nil {
			return err
		}
	}
	return nil
}

func (d *DB) CreateDomain(ctx context.Context, dom *Domain) error {
	now := NowUTC()
	if dom.CreatedAt == "" {
		dom.CreatedAt = now
	}
	if dom.UpdatedAt == "" {
		dom.UpdatedAt = now
	}
	if dom.DNSStatus == "" {
		dom.DNSStatus = "pending"
	}
	if dom.SSLStatus == "" {
		dom.SSLStatus = "pending"
	}
	if dom.TLSMode == "" {
		dom.TLSMode = "auto"
	}
	if dom.Kind == "" {
		dom.Kind = "prod"
	}
	dom.HasTLSCert = dom.CertEnc != "" && dom.KeyEnc != ""
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		if _, err := conn.ExecContext(ctx, `INSERT INTO domains (`+domainCols+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			dom.ID, dom.ServiceID, nullString(dom.DNSProviderID), dom.Hostname, dom.Kind, dom.Port, boolToInt(dom.HTTPS),
			dom.TLSMode, dom.CertEnc, dom.KeyEnc, dom.DNSStatus, dom.SSLStatus, dom.SSLExpiry, dom.CreatedAt, dom.UpdatedAt,
		); err != nil {
			return fmt.Errorf("create domain: %w", err)
		}
		return saveDomainExtrasConn(ctx, conn, dom)
	})
}

func (d *DB) GetDomain(ctx context.Context, id string) (*Domain, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+domainCols+` FROM domains WHERE id = ?`, id)
	dom, err := scanDomain(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydrateDomain(ctx, dom)
	return dom, nil
}

func (d *DB) GetDomainByHostname(ctx context.Context, hostname string) (*Domain, error) {
	row := d.sql.QueryRowContext(ctx, `SELECT `+domainCols+` FROM domains WHERE lower(hostname) = lower(?)`, hostname)
	dom, err := scanDomain(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.hydrateDomain(ctx, dom)
	return dom, nil
}

func (d *DB) ListDomains(ctx context.Context, serviceID string) ([]Domain, error) {
	q := `SELECT ` + domainCols + ` FROM domains`
	var args []any
	if serviceID != "" {
		q += ` WHERE service_id = ?`
		args = append(args, serviceID)
	}
	q += ` ORDER BY hostname ASC`
	rows, err := d.sql.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Domain{}
	for rows.Next() {
		dom, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *dom)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydrateDomain(ctx, &out[i])
	}
	return out, nil
}

func (d *DB) ListPendingDomains(ctx context.Context) ([]Domain, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+domainCols+` FROM domains WHERE dns_status = 'pending' ORDER BY hostname ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Domain{}
	for rows.Next() {
		dom, err := scanDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *dom)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i := range out {
		d.hydrateDomain(ctx, &out[i])
	}
	return out, nil
}

// UpdateDomain preserves existing cert_enc and key_enc when incoming values are empty.
func (d *DB) UpdateDomain(ctx context.Context, dom *Domain) error {
	dom.UpdatedAt = NowUTC()
	if dom.TLSMode == "" {
		dom.TLSMode = "auto"
	}
	return d.WithImmediateTx(ctx, func(conn *sql.Conn) error {
		res, err := conn.ExecContext(ctx, `
			UPDATE domains SET hostname = ?, port = ?, https = ?, dns_status = ?, ssl_status = ?,
			       ssl_expiry = ?, tls_mode = ?,
			       cert_enc = CASE WHEN ? != '' THEN ? ELSE cert_enc END,
			       key_enc = CASE WHEN ? != '' THEN ? ELSE key_enc END,
			       dns_provider_id = ?, updated_at = ? WHERE id = ?`,
			dom.Hostname, dom.Port, boolToInt(dom.HTTPS), dom.DNSStatus, dom.SSLStatus,
			dom.SSLExpiry, dom.TLSMode,
			dom.CertEnc, dom.CertEnc,
			dom.KeyEnc, dom.KeyEnc,
			nullString(dom.DNSProviderID), dom.UpdatedAt, dom.ID,
		)
		if err != nil {
			return err
		}
		if err := checkAffected(res, "update domain"); err != nil {
			return err
		}
		return saveDomainExtrasConn(ctx, conn, dom)
	})
}

// ClearDomainTLS clears custom cert/key when switching explicitly back to auto/dns01.
func (d *DB) ClearDomainTLS(ctx context.Context, domainID, mode, dnsProviderID string) error {
	res, err := d.sql.ExecContext(ctx, `
		UPDATE domains SET tls_mode = ?, cert_enc = '', key_enc = '', dns_provider_id = ?, updated_at = ? WHERE id = ?`,
		mode, nullString(dnsProviderID), NowUTC(), domainID)
	if err != nil {
		return err
	}
	return checkAffected(res, "clear domain tls")
}

func (d *DB) DeleteDomain(ctx context.Context, id string) error {
	res, err := d.sql.ExecContext(ctx, `DELETE FROM domains WHERE id = ?`, id)
	if err != nil {
		return err
	}
	return checkAffected(res, "delete domain")
}
