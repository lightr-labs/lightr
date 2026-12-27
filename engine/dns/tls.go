package dns

import (
	"context"
	"crypto/tls"
	"net"
	"time"

	"engine/crypto"
)

func ProbeTLS(ctx context.Context, host string) (issuer, expiry, status string) {
	d := &tls.Dialer{
		NetDialer: &net.Dialer{Timeout: 4 * time.Second, Control: crypto.SafeControl(false)},
		Config:    &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12},
	}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, "443"))
	if err != nil {
		return "", "", "pending"
	}
	defer conn.Close()
	tc, ok := conn.(*tls.Conn)
	if !ok {
		return "", "", "error"
	}
	st := tc.ConnectionState()
	if len(st.PeerCertificates) == 0 {
		return "", "", "error"
	}
	leaf := st.PeerCertificates[0]
	status = "active"
	if time.Now().After(leaf.NotAfter) {
		status = "error"
	}
	return leaf.Issuer.CommonName, leaf.NotAfter.UTC().Format(time.RFC3339), status
}
