package tests

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"engine/api"
	"engine/config"
	"engine/core"
	"engine/crypto"
	"engine/docker"
	"engine/router"
)

func mustSelfSignedCert(t *testing.T, hosts ...string) tls.Certificate {
	t.Helper()
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	serial, _ := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 62))
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: hosts[0]},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageKeyEncipherment | x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     hosts,
	}
	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &priv.PublicKey, priv)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	pair, err := tls.X509KeyPair(
		pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}),
		pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}),
	)
	if err != nil {
		t.Fatal(err)
	}
	return pair
}

func startTagBackend(t *testing.T, tag string) (addr string, closeFn func()) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(conn net.Conn) {
				defer conn.Close()
				buf := make([]byte, 1024)
				n, _ := conn.Read(buf)
				_, _ = conn.Write([]byte(tag + ":" + string(buf[:n])))
			}(c)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }
}

func buildPGStartup(dbName, user string) []byte {
	var body bytes.Buffer
	body.WriteString("user\x00" + user + "\x00")
	body.WriteString("database\x00" + dbName + "\x00")
	body.WriteByte(0)
	hdr := make([]byte, 8)
	binary.BigEndian.PutUint32(hdr[0:4], uint32(8+body.Len()))
	binary.BigEndian.PutUint32(hdr[4:8], 196608)
	return append(hdr, body.Bytes()...)
}

func TestL4RouterPostgresSNIAndStartupMessage(t *testing.T) {
	addrA, closeA := startTagBackend(t, "DB_A")
	defer closeA()
	addrB, closeB := startTagBackend(t, "DB_B")
	defer closeB()

	cert := mustSelfSignedCert(t, "alpha.pre.example.com", "beta.pre.example.com")
	rt := router.New(nil, nil, t.TempDir())
	rt.SetBindAddr("127.0.0.1")
	rt.CertStore().SetOverride(func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert, nil })
	defer rt.Close()

	if err := rt.SetRoutes([]router.Route{
		{ServiceID: "svc-a", OrgID: "org-a", Engine: "postgres", Hostname: "alpha.pre.example.com", Database: "alpha_db", UpstreamAddr: addrA, ExternalEnabled: true},
		{ServiceID: "svc-b", OrgID: "org-b", Engine: "pgvector", Hostname: "beta.pre.example.com", Database: "beta_db", UpstreamAddr: addrB, ExternalEnabled: true},
	}); err != nil {
		// If default 5432 is unavailable in test env, start ephemeral listener directly.
		t.Logf("note: default port 5432 unavailable (%v); using ephemeral port for test", err)
	}
	port, err := rt.StartFamily("postgres", 0)
	if err != nil {
		t.Fatalf("start postgres listener: %v", err)
	}
	target := net.JoinHostPort("127.0.0.1", strconvItoa(port))

	// 1. SSLRequest + TLS SNI routes alpha -> DB_A and beta -> DB_B on the exact same port.
	dialPGSSL := func(sni, payload string) string {
		c, err := net.DialTimeout("tcp", target, 2*time.Second)
		if err != nil {
			t.Fatalf("dial: %v", err)
		}
		defer c.Close()
		sslReq := make([]byte, 8)
		binary.BigEndian.PutUint32(sslReq[0:4], 8)
		binary.BigEndian.PutUint32(sslReq[4:8], 80877103)
		if _, err := c.Write(sslReq); err != nil {
			t.Fatalf("write SSLRequest: %v", err)
		}
		reply := make([]byte, 1)
		if _, err := io.ReadFull(c, reply); err != nil || reply[0] != 'S' {
			t.Fatalf("expected 'S' reply, got %q err=%v", reply, err)
		}
		tc := tls.Client(c, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		if err := tc.Handshake(); err != nil {
			t.Fatalf("TLS handshake (%s): %v", sni, err)
		}
		_, _ = tc.Write([]byte(payload))
		_ = tc.SetReadDeadline(time.Now().Add(2 * time.Second))
		out, _ := io.ReadAll(tc)
		return string(out)
	}

	if got := dialPGSSL("alpha.pre.example.com", "hi"); !strings.HasPrefix(got, "DB_A:hi") {
		t.Fatalf("expected alpha SNI -> DB_A, got %q", got)
	}
	if got := dialPGSSL("beta.pre.example.com", "yo"); !strings.HasPrefix(got, "DB_B:yo") {
		t.Fatalf("expected beta SNI -> DB_B, got %q", got)
	}

	// 2. Plaintext StartupMessage routes by unique database name and replays exact bytes.
	dialPGPlain := func(dbName string) string {
		c, err := net.DialTimeout("tcp", target, 2*time.Second)
		if err != nil {
			t.Fatalf("dial plain: %v", err)
		}
		defer c.Close()
		pkt := buildPGStartup(dbName, "postgres")
		if _, err := c.Write(pkt); err != nil {
			t.Fatalf("write startup: %v", err)
		}
		_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
		out, _ := io.ReadAll(c)
		return string(out)
	}

	if got := dialPGPlain("alpha_db"); !strings.HasPrefix(got, "DB_A:") || !strings.Contains(got, "alpha_db") {
		t.Fatalf("expected plain alpha_db -> DB_A with replayed StartupMessage, got %q", got)
	}
	if got := dialPGPlain("beta_db"); !strings.HasPrefix(got, "DB_B:") || !strings.Contains(got, "beta_db") {
		t.Fatalf("expected plain beta_db -> DB_B with replayed StartupMessage, got %q", got)
	}
}

func TestL4RouterRedisMongoSNIAndNonSNIGuard(t *testing.T) {
	addrR1, closeR1 := startTagBackend(t, "REDIS_1")
	defer closeR1()
	addrR2, closeR2 := startTagBackend(t, "REDIS_2")
	defer closeR2()

	cert := mustSelfSignedCert(t, "r1.pre.example.com", "r2.pre.example.com")
	rt := router.New(nil, nil, t.TempDir())
	rt.SetBindAddr("127.0.0.1")
	rt.CertStore().SetOverride(func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert, nil })
	defer rt.Close()

	_ = rt.SetRoutes([]router.Route{
		{ServiceID: "r1", OrgID: "org-a", Engine: "redis", Hostname: "r1.pre.example.com", UpstreamAddr: addrR1, ExternalEnabled: true},
		{ServiceID: "r2", OrgID: "org-b", Engine: "valkey", Hostname: "r2.pre.example.com", UpstreamAddr: addrR2, ExternalEnabled: true},
	})
	port, err := rt.StartFamily("redis", 0)
	if err != nil {
		t.Fatalf("start redis listener: %v", err)
	}
	target := net.JoinHostPort("127.0.0.1", strconvItoa(port))

	dialTLS := func(sni string) string {
		tc, err := tls.Dial("tcp", target, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		if err != nil {
			t.Fatalf("tls dial (%s): %v", sni, err)
		}
		defer tc.Close()
		_, _ = tc.Write([]byte("PING"))
		_ = tc.SetReadDeadline(time.Now().Add(2 * time.Second))
		out, _ := io.ReadAll(tc)
		return string(out)
	}
	if got := dialTLS("r1.pre.example.com"); !strings.HasPrefix(got, "REDIS_1:PING") {
		t.Fatalf("expected r1 -> REDIS_1, got %q", got)
	}
	if got := dialTLS("r2.pre.example.com"); !strings.HasPrefix(got, "REDIS_2:PING") {
		t.Fatalf("expected r2 -> REDIS_2, got %q", got)
	}

	// Non-SNI plaintext connection MUST be rejected when multiple external DBs share the port.
	plain, err := net.DialTimeout("tcp", target, 2*time.Second)
	if err == nil {
		_, _ = plain.Write([]byte("PING"))
		_ = plain.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		out, _ := io.ReadAll(plain)
		_ = plain.Close()
		if len(out) > 0 {
			t.Fatalf("non-SNI plaintext must be rejected with multiple DBs, got %q", string(out))
		}
	}
}

func TestMySQLSingleExternalConstraintAndDomainOnlyURIs(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, err := core.Open(ctx, filepath.Join(dir, "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	cipher, err := crypto.GenerateKeyFile(filepath.Join(dir, "master.key"))
	if err != nil {
		t.Fatal(err)
	}
	rawKey, _ := crypto.NewToken()
	_ = db.CreateKey(ctx, &core.Key{ID: "root", Hash: crypto.HashToken(rawKey), Name: "root", Scope: "owner"})
	_ = db.CreateOrg(ctx, &core.Org{ID: "org1", Name: "Acme", Slug: "acme"})
	_, _ = db.SetSetting(ctx, "preview_wildcard_domain", "pre.example.com")
	_, _ = db.SetSetting(ctx, "preview_wildcard_verified", "true")

	_ = db.CreateService(ctx, &core.Service{ID: "my1", OrgID: "org1", Kind: "database", Engine: "mysql", Name: "my-one", Code: "my-one-abc", Port: 3306, SpecJSON: `{}`})
	_ = db.CreateService(ctx, &core.Service{ID: "my2", OrgID: "org1", Kind: "database", Engine: "mariadb", Name: "my-two", Code: "my-two-def", Port: 3306, SpecJSON: `{}`})

	srv := api.NewServer(api.Deps{Version: "test", Config: &config.Config{DataDir: dir}, DB: db, Cipher: cipher})
	h := srv.Handler()

	// 1. First MySQL external access succeeds on default port 3306 with auto-assigned domain.
	r1 := httptest.NewRequest(http.MethodPatch, "/v1/services/my1/access", bytes.NewBufferString(`{"expose_external":true}`))
	r1.Header.Set("Authorization", "Bearer "+rawKey)
	r1.Header.Set("Content-Type", "application/json")
	rec1 := httptest.NewRecorder()
	h.ServeHTTP(rec1, r1)
	if rec1.Code != http.StatusOK || !strings.Contains(rec1.Body.String(), `"external_port":3306`) || strings.Contains(rec1.Body.String(), "20000") {
		t.Fatalf("expected first MySQL external access on :3306, got %d (%s)", rec1.Code, rec1.Body.String())
	}

	// 2. Second MySQL/MariaDB external access MUST fail clearly with 409 (never :20000).
	r2 := httptest.NewRequest(http.MethodPatch, "/v1/services/my2/access", bytes.NewBufferString(`{"expose_external":true}`))
	r2.Header.Set("Authorization", "Bearer "+rawKey)
	r2.Header.Set("Content-Type", "application/json")
	rec2 := httptest.NewRecorder()
	h.ServeHTTP(rec2, r2)
	if rec2.Code != http.StatusConflict || !strings.Contains(rec2.Body.String(), "3306") {
		t.Fatalf("expected 409 for second external MySQL/MariaDB on :3306, got %d (%s)", rec2.Code, rec2.Body.String())
	}

	// 3. Default external ports match specification across all 8 engines.
	wantPorts := map[string]int{
		"postgres": 5432, "pgvector": 5432,
		"mysql": 3306, "mariadb": 3306,
		"redis": 6379, "valkey": 6379,
		"mongo": 27017, "clickhouse": 9440,
	}
	for eng, want := range wantPorts {
		if got := docker.DBExternalPort(eng); got != want {
			t.Fatalf("%s default external port: want %d, got %d", eng, want, got)
		}
	}
}

func TestZeroSharedDBNetworkAndStrictAntiCrosstalk(t *testing.T) {
	// 1. Databases must NEVER attach to lightr-edge or any shared cross-org DB network (e.g. lightr-db-edge).
	dbNets := docker.ServiceExtraNetworks("database", []string{docker.EdgeNetwork, "lightr-db-edge", "custom-db-edge"})
	if len(dbNets) != 0 {
		t.Fatalf("database must never attach to edge or shared DB networks, got %v", dbNets)
	}

	// 2. L4 router rejects unknown SNI, disabled external DBs, ambiguous duplicate plaintext DB names,
	//    and refreshes bridge IP cleanly after a simulated container IP change.
	addrNew, closeNew := startTagBackend(t, "REFRESHED")
	defer closeNew()

	// Pick a guaranteed-closed stale address.
	staleLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	staleAddr := staleLn.Addr().String()
	_ = staleLn.Close()

	cert := mustSelfSignedCert(t, "ok.pre.example.com", "off.pre.example.com", "dup1.pre.example.com", "dup2.pre.example.com")
	rt := router.New(nil, nil, t.TempDir())
	rt.SetBindAddr("127.0.0.1")
	rt.CertStore().SetOverride(func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return &cert, nil })
	rt.SetRefreshHook(func(_ context.Context, r router.Route) (string, error) {
		if r.ServiceID == "svc-ok" {
			return addrNew, nil
		}
		return "", nil
	})
	defer rt.Close()

	_ = rt.SetRoutes([]router.Route{
		{ServiceID: "svc-ok", OrgID: "org-1", Engine: "postgres", Hostname: "ok.pre.example.com", Database: "unique_db", UpstreamAddr: staleAddr, ExternalEnabled: true},
		{ServiceID: "svc-off", OrgID: "org-2", Engine: "postgres", Hostname: "off.pre.example.com", Database: "off_db", UpstreamAddr: addrNew, ExternalEnabled: false},
		{ServiceID: "svc-d1", OrgID: "org-1", Engine: "postgres", Hostname: "dup1.pre.example.com", Database: "shared_name", UpstreamAddr: addrNew, ExternalEnabled: true},
		{ServiceID: "svc-d2", OrgID: "org-2", Engine: "postgres", Hostname: "dup2.pre.example.com", Database: "shared_name", UpstreamAddr: addrNew, ExternalEnabled: true},
	})
	port, err := rt.StartFamily("postgres", 0)
	if err != nil {
		t.Fatalf("start postgres listener: %v", err)
	}
	target := net.JoinHostPort("127.0.0.1", strconvItoa(port))

	dialSNI := func(sni string) string {
		c, err := net.DialTimeout("tcp", target, 2*time.Second)
		if err != nil {
			return ""
		}
		defer c.Close()
		sslReq := make([]byte, 8)
		binary.BigEndian.PutUint32(sslReq[0:4], 8)
		binary.BigEndian.PutUint32(sslReq[4:8], 80877103)
		_, _ = c.Write(sslReq)
		reply := make([]byte, 1)
		if _, err := io.ReadFull(c, reply); err != nil || reply[0] != 'S' {
			return ""
		}
		tc := tls.Client(c, &tls.Config{ServerName: sni, InsecureSkipVerify: true})
		if err := tc.Handshake(); err != nil {
			return ""
		}
		_, _ = tc.Write([]byte("ping"))
		_ = tc.SetReadDeadline(time.Now().Add(600 * time.Millisecond))
		out, _ := io.ReadAll(tc)
		return string(out)
	}

	// Unknown SNI rejected.
	if got := dialSNI("unknown.pre.example.com"); got != "" {
		t.Fatalf("expected unknown SNI rejected, got %q", got)
	}
	// Disabled external DB rejected.
	if got := dialSNI("off.pre.example.com"); got != "" {
		t.Fatalf("expected disabled DB rejected, got %q", got)
	}
	// Transient dial failure triggers single-retry bridge IP refresh and succeeds.
	if got := dialSNI("ok.pre.example.com"); !strings.HasPrefix(got, "REFRESHED:ping") {
		t.Fatalf("expected bridge IP refresh retry to succeed, got %q", got)
	}

	// Ambiguous duplicate plaintext PostgreSQL database name rejected.
	c, err := net.DialTimeout("tcp", target, 2*time.Second)
	if err == nil {
		_, _ = c.Write(buildPGStartup("shared_name", "postgres"))
		_ = c.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		out, _ := io.ReadAll(c)
		_ = c.Close()
		if len(out) > 0 {
			t.Fatalf("expected ambiguous duplicate plaintext DB name rejected, got %q", string(out))
		}
	}
}

func strconvItoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
