package dns

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strings"
	"time"

	"engine/crypto"
)

// ProbeTLS performs a live TLS handshake against host:443 and returns issuer, expiry, and status.
func ProbeTLS(ctx context.Context, host string) (issuer, expiry, status string) {
	issuer, expiry, status, _ = ProbeTLSDetail(ctx, host)
	return issuer, expiry, status
}

// ProbeTLSDetail performs a live TLS handshake against host:443 and returns a human-readable
// diagnostic reason whenever a valid certificate is not yet served.
func ProbeTLSDetail(ctx context.Context, host string) (issuer, expiry, status, detail string) {
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second, Control: crypto.SafeControl(false)},
		Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
	}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		msg := strings.TrimSpace(err.Error())
		low := strings.ToLower(msg)
		switch {
		case strings.Contains(low, "connection refused"):
			return "", "", "error", "Port 443 refused connection (verify Caddy is running and bound to :443)."
		case errors.Is(err, context.DeadlineExceeded) || strings.Contains(low, "timeout") || strings.Contains(low, "i/o timeout"):
			return "", "", "error", "Port 443 timed out (verify firewall allows TCP 80 and 443)."
		case strings.Contains(low, "tls: internal error") || strings.Contains(low, "unrecognized name") || strings.Contains(low, "no certificate"):
			return "", "", "pending", "Awaiting certificate issuance from ACME (" + msg + ")."
		case strings.Contains(low, "certificate") || strings.Contains(low, "x509"):
			return "", "", "error", "TLS certificate validation failed: " + msg
		default:
			return "", "", "pending", "Awaiting certificate issuance: " + msg
		}
	}
	defer conn.Close()
	tc, ok := conn.(*tls.Conn)
	if !ok {
		return "", "", "error", "TLS handshake did not return a valid TLS connection."
	}
	st := tc.ConnectionState()
	if len(st.PeerCertificates) == 0 {
		return "", "", "error", "Server presented no TLS certificate."
	}
	leaf := st.PeerCertificates[0]
	exp := leaf.NotAfter.UTC().Format(time.RFC3339)
	if time.Now().After(leaf.NotAfter) {
		return leaf.Issuer.CommonName, exp, "error", "Certificate expired on " + leaf.NotAfter.UTC().Format("2006-01-02") + "."
	}
	return leaf.Issuer.CommonName, exp, "active", ""
}
