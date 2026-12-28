package router

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

// Route describes one externally accessible database route inside the L4 router.
// Every database remains strictly isolated on lightr_net_<org_id>; the host router
// dials the container's private Docker bridge IP and internal port directly.
type Route struct {
	ServiceID       string
	OrgID           string
	ContainerID     string
	BridgeIP        string
	InternalPort    int
	Engine          string
	Hostname        string // normalized lowercase SNI hostname
	Database        string // unique PostgreSQL/pgvector database name for StartupMessage routing
	UpstreamAddr    string // internal <bridge_ip>:<internal_port>
	ExternalEnabled bool
}

// EngineFamily groups compatible database engines sharing one default host port.
func EngineFamily(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "postgres", "pgvector":
		return "postgres"
	case "mysql", "mariadb":
		return "mysql"
	case "redis", "valkey":
		return "redis"
	case "mongo":
		return "mongo"
	case "clickhouse":
		return "clickhouse"
	default:
		return ""
	}
}

// FamilyDefaultPort returns the standard external host port for an engine family.
func FamilyDefaultPort(family string) int {
	switch family {
	case "postgres":
		return 5432
	case "mysql":
		return 3306
	case "redis":
		return 6379
	case "mongo":
		return 27017
	case "clickhouse":
		return 9440
	default:
		return 0
	}
}

// EngineDefaultPort returns the standard external default port for a database engine.
func EngineDefaultPort(engine string) int {
	return FamilyDefaultPort(EngineFamily(engine))
}

func normalizeHost(raw string) string {
	h := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(raw)), ".")
	if h == "" || strings.ContainsAny(h, "* \t\r\n/\\:") {
		return ""
	}
	return h
}

// Router is a lightweight built-in L4 protocol and TLS-SNI TCP router that multiplexes
// multiple managed databases on standard default ports (5432, 6379, 27017, 9440, 3306)
// without binding Docker host ports 20000-29999.
type Router struct {
	db       *core.DB
	dkr      *docker.Client
	certs    *CertStore
	bindAddr string

	mu          sync.Mutex
	routes      []Route
	listeners   map[string]net.Listener
	ports       map[string]int // family -> bound port (defaults to FamilyDefaultPort)
	refreshHook func(ctx context.Context, rt Route) (string, error)
	wg          sync.WaitGroup
	closed      bool
}

// SetDocker attaches the Docker client used for live bridge IP inspection on dial retry.
func (r *Router) SetDocker(dkr *docker.Client) {
	r.mu.Lock()
	r.dkr = dkr
	r.mu.Unlock()
}

// SetRefreshHook overrides live container bridge IP inspection (used in unit tests).
func (r *Router) SetRefreshHook(fn func(ctx context.Context, rt Route) (string, error)) {
	r.mu.Lock()
	r.refreshHook = fn
	r.mu.Unlock()
}

// New creates a Router bound on 0.0.0.0 for active external database families.
func New(db *core.DB, cipher *crypto.Cipher, dataDir string) *Router {
	return &Router{
		db:        db,
		certs:     NewCertStore(db, cipher, dataDir),
		bindAddr:  "0.0.0.0",
		listeners: make(map[string]net.Listener),
		ports:     make(map[string]int),
	}
}

// CertStore returns the router's TLS certificate store.
func (r *Router) CertStore() *CertStore { return r.certs }

// SetBindAddr overrides the listen IP (e.g. "127.0.0.1" for tests).
func (r *Router) SetBindAddr(ip string) {
	r.mu.Lock()
	r.bindAddr = ip
	r.mu.Unlock()
}

// SetRoutes replaces active routes directly and reconciles listeners (useful for tests).
func (r *Router) SetRoutes(routes []Route) error {
	norm := make([]Route, 0, len(routes))
	activeFamilies := make(map[string]bool)
	for _, rt := range routes {
		fam := EngineFamily(rt.Engine)
		if fam == "" || rt.UpstreamAddr == "" {
			continue
		}
		rt.Hostname = normalizeHost(rt.Hostname)
		rt.Database = strings.TrimSpace(rt.Database)
		if rt.UpstreamAddr == "" && rt.BridgeIP != "" && rt.InternalPort > 0 {
			rt.UpstreamAddr = net.JoinHostPort(rt.BridgeIP, strconv.Itoa(rt.InternalPort))
		}
		if !rt.ExternalEnabled {
			// Skip disabled routes strictly (zero cross-tenant fallback).
			continue
		}
		norm = append(norm, rt)
		activeFamilies[fam] = true
	}

	r.mu.Lock()
	if r.closed {
		r.mu.Unlock()
		return errors.New("router is closed")
	}
	r.routes = norm
	var toClose []net.Listener
	for fam, ln := range r.listeners {
		if !activeFamilies[fam] {
			toClose = append(toClose, ln)
			delete(r.listeners, fam)
			delete(r.ports, fam)
		}
	}
	var firstErr error
	for fam := range activeFamilies {
		if _, exists := r.listeners[fam]; exists {
			continue
		}
		port := FamilyDefaultPort(fam)
		ln, err := r.startFamilyLocked(fam, port)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		_ = ln
	}
	r.mu.Unlock()

	for _, ln := range toClose {
		_ = ln.Close()
	}
	return firstErr
}

// StartFamily explicitly binds a listener for one engine family on the specified port (0 = ephemeral).
func (r *Router) StartFamily(family string, port int) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, errors.New("router is closed")
	}
	if _, exists := r.listeners[family]; exists {
		return r.ports[family], nil
	}
	ln, err := r.startFamilyLocked(family, port)
	if err != nil {
		return 0, err
	}
	return ln.Addr().(*net.TCPAddr).Port, nil
}

func (r *Router) startFamilyLocked(family string, port int) (net.Listener, error) {
	addr := net.JoinHostPort(r.bindAddr, strconv.Itoa(port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("l4 router bind %s (%s): %w", addr, family, err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	r.listeners[family] = ln
	r.ports[family] = actualPort
	r.wg.Add(1)
	go r.acceptLoop(family, ln)
	slog.Info("l4 database router listening", "family", family, "addr", ln.Addr().String())
	return ln, nil
}

// Reconcile reloads all externally exposed databases from SQLite, updates active routes,
// starts listeners lazily for active engine families, and stops unused listeners.
func (r *Router) Reconcile(ctx context.Context) error {
	if r.db == nil {
		return nil
	}
	svcs, err := r.db.ListServices(ctx, "", "database")
	if err != nil {
		return err
	}
	var routes []Route
	for _, sv := range svcs {
		var dsp core.DBSpec
		if json.Unmarshal([]byte(sv.SpecJSON), &dsp) != nil || !dsp.ExposeExternal {
			continue
		}
		if sv.State != "running" || sv.ContainerID == "" {
			continue
		}
		def, ok := docker.LookupDB(sv.Engine)
		if !ok {
			continue
		}
		internalPort := sv.Port
		if internalPort <= 0 {
			internalPort = def.DefaultPort
		}
		if def.NativePort > 0 {
			internalPort = def.NativePort
		}
		bridgeIP := sv.ContainerIP
		if r.dkr != nil {
			if cip, _, bErr := r.dkr.BridgeIP(ctx, sv.ContainerID, docker.OrgNetwork(sv.OrgID)); bErr == nil && cip != "" {
				bridgeIP = cip
			}
		}
		if bridgeIP == "" {
			continue
		}
		_, dbName := docker.NormalizeDBCreds(sv.Engine, dsp.Username, dsp.DBName)

		extHost := ""
		if doms, dErr := r.db.ListDomains(ctx, sv.ID); dErr == nil {
			var previewFallback string
			for _, d := range doms {
				h := normalizeHost(d.Hostname)
				if h == "" || net.ParseIP(h) != nil {
					continue
				}
				if d.Kind != "preview" {
					extHost = h
					break
				}
				if previewFallback == "" {
					previewFallback = h
				}
			}
			if extHost == "" {
				extHost = previewFallback
			}
		}
		routes = append(routes, Route{
			ServiceID:       sv.ID,
			OrgID:           sv.OrgID,
			ContainerID:     sv.ContainerID,
			BridgeIP:        bridgeIP,
			InternalPort:    internalPort,
			Engine:          sv.Engine,
			Hostname:        extHost,
			Database:        dbName,
			UpstreamAddr:    net.JoinHostPort(bridgeIP, strconv.Itoa(internalPort)),
			ExternalEnabled: true,
		})
	}
	return r.SetRoutes(routes)
}

// Close shuts down all active listeners and waits for accept loops to exit cleanly.
func (r *Router) Close() {
	r.mu.Lock()
	r.closed = true
	toClose := make([]net.Listener, 0, len(r.listeners))
	for fam, ln := range r.listeners {
		toClose = append(toClose, ln)
		delete(r.listeners, fam)
		delete(r.ports, fam)
	}
	r.mu.Unlock()
	for _, ln := range toClose {
		_ = ln.Close()
	}
	r.wg.Wait()
}

func (r *Router) acceptLoop(family string, ln net.Listener) {
	defer r.wg.Done()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if errors.Is(err, net.ErrClosed) {
				return
			}
			continue
		}
		go r.handleConn(family, conn)
	}
}

func (r *Router) matchByHost(family, sni string) (Route, bool) {
	want := normalizeHost(sni)
	if want == "" {
		return Route{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, rt := range r.routes {
		if EngineFamily(rt.Engine) == family && rt.ExternalEnabled && rt.UpstreamAddr != "" && rt.Hostname == want {
			return rt, true
		}
	}
	return Route{}, false
}

func (r *Router) matchPGByDatabase(dbName string) (Route, bool) {
	want := strings.TrimSpace(dbName)
	if want == "" {
		return Route{}, false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	var matched Route
	count := 0
	for _, rt := range r.routes {
		if EngineFamily(rt.Engine) == "postgres" && rt.ExternalEnabled && rt.UpstreamAddr != "" && rt.Database == want {
			matched = rt
			count++
		}
	}
	// Reject ambiguous duplicate database names across instances so plaintext traffic can never cross tenants.
	return matched, count == 1
}

func (r *Router) singleRoute(family string) (Route, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var matched Route
	count := 0
	for _, rt := range r.routes {
		if EngineFamily(rt.Engine) == family && rt.ExternalEnabled && rt.UpstreamAddr != "" {
			matched = rt
			count++
		}
	}
	return matched, count == 1
}

func (r *Router) dialWithRefresh(rt Route) (net.Conn, error) {
	up, err := net.DialTimeout("tcp", rt.UpstreamAddr, 5*time.Second)
	if err == nil {
		return up, nil
	}
	// Single-retry re-inspect on transient dial failure (e.g. shifted Docker bridge IP after restart).
	r.mu.Lock()
	hook := r.refreshHook
	dkr := r.dkr
	r.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	var newAddr string
	if hook != nil {
		if refreshed, hErr := hook(ctx, rt); hErr == nil && refreshed != "" {
			newAddr = refreshed
		}
	} else if dkr != nil && rt.ContainerID != "" && rt.OrgID != "" && rt.InternalPort > 0 {
		if cip, _, bErr := dkr.BridgeIP(ctx, rt.ContainerID, docker.OrgNetwork(rt.OrgID)); bErr == nil && cip != "" {
			newAddr = net.JoinHostPort(cip, strconv.Itoa(rt.InternalPort))
		}
	}
	if newAddr == "" || newAddr == rt.UpstreamAddr {
		return nil, err
	}
	r.mu.Lock()
	for i := range r.routes {
		if r.routes[i].ServiceID == rt.ServiceID {
			if host, _, sErr := net.SplitHostPort(newAddr); sErr == nil {
				r.routes[i].BridgeIP = host
			}
			r.routes[i].UpstreamAddr = newAddr
		}
	}
	r.mu.Unlock()
	return net.DialTimeout("tcp", newAddr, 5*time.Second)
}

func (r *Router) handleConn(family string, conn net.Conn) {
	defer func() { _ = conn.Close() }()
	_ = conn.SetDeadline(time.Now().Add(10 * time.Second))

	switch family {
	case "postgres":
		r.handlePostgres(conn)
	case "mysql":
		r.handleMySQL(conn)
	case "redis", "mongo", "clickhouse":
		r.handleSNIOrSingle(family, conn)
	}
}

func (r *Router) handlePostgres(conn net.Conn) {
	initPkt, err := ReadPGInitial(conn)
	if err != nil {
		return
	}
	switch initPkt.kind {
	case pgKindSSLRequest:
		if _, err := conn.Write([]byte{'S'}); err != nil {
			return
		}
		r.terminateTLSAndProxy("postgres", conn)
	case pgKindDirectTLS:
		r.terminateTLSAndProxy("postgres", &prefixConn{Conn: conn, buf: initPkt.raw})
	case pgKindStartup:
		rt, ok := r.matchPGByDatabase(initPkt.database)
		if !ok {
			return
		}
		up, err := r.dialWithRefresh(rt)
		if err != nil {
			return
		}
		defer func() { _ = up.Close() }()
		_ = conn.SetDeadline(time.Time{})
		_ = up.SetDeadline(time.Time{})
		if _, err := up.Write(initPkt.raw); err != nil {
			return
		}
		PipeBidirectional(conn, up)
	}
}

func (r *Router) handleSNIOrSingle(family string, conn net.Conn) {
	first := make([]byte, 1)
	if _, err := io.ReadFull(conn, first); err != nil {
		return
	}
	wrapped := &prefixConn{Conn: conn, buf: first}
	if first[0] == 0x16 {
		r.terminateTLSAndProxy(family, wrapped)
		return
	}
	// Non-TLS fallback: allow ONLY when exactly one external DB exists for this engine family.
	rt, ok := r.singleRoute(family)
	if !ok {
		return
	}
	up, err := r.dialWithRefresh(rt)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	_ = conn.SetDeadline(time.Time{})
	_ = up.SetDeadline(time.Time{})
	PipeBidirectional(wrapped, up)
}

func (r *Router) handleMySQL(conn net.Conn) {
	// MySQL/MariaDB is server-speaks-first: forward directly to the single host :3306 instance.
	rt, ok := r.singleRoute("mysql")
	if !ok {
		return
	}
	up, err := r.dialWithRefresh(rt)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	_ = conn.SetDeadline(time.Time{})
	_ = up.SetDeadline(time.Time{})
	PipeBidirectional(conn, up)
}

func (r *Router) terminateTLSAndProxy(family string, conn net.Conn) {
	var sni string
	tlsConn := tls.Server(conn, &tls.Config{
		MinVersion: tls.VersionTLS12,
		GetCertificate: func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
			sni = normalizeHost(hello.ServerName)
			return r.certs.GetCertificate(hello)
		},
	})
	defer func() { _ = tlsConn.Close() }()

	if err := tlsConn.Handshake(); err != nil {
		return
	}
	if sni == "" {
		sni = normalizeHost(tlsConn.ConnectionState().ServerName)
	}
	rt, ok := r.matchByHost(family, sni)
	if !ok {
		return
	}
	up, err := r.dialWithRefresh(rt)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	_ = conn.SetDeadline(time.Time{})
	_ = up.SetDeadline(time.Time{})
	PipeBidirectional(tlsConn, up)
}
