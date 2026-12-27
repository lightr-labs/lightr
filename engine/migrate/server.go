package migrate

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Server hosts a short-lived, single-use direct-IP TLS listener serving one migration bundle.
type Server struct {
	mu          sync.Mutex
	listener    net.Listener
	httpSrv     *http.Server
	tokenHash   string
	expiresAt   time.Time
	consumed    bool
	bundlePath    string
	meta          Meta
	onAck         func()
	onAuthFailure func(string)
	keyEncoded    string
	fingerprint string
	done        chan struct{}
	once        sync.Once
}

type ServerOpts struct {
	BindIP     string
	Port       int
	TTL        time.Duration
	BundlePath    string
	Meta          Meta
	OnAck         func()
	OnAuthFailure func(string)
}

func hashStr(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func StartServer(opts ServerOpts) (*Server, string, error) {
	if opts.TTL <= 0 {
		opts.TTL = 15 * time.Minute
	}
	bindIP := strings.TrimSpace(opts.BindIP)
	if bindIP == "" {
		bindIP = "127.0.0.1"
	}
	ip := net.ParseIP(bindIP)
	if ip == nil {
		return nil, "", errors.New("bind address must be a valid IP")
	}
	cert, fp, err := GenerateCert(ip, opts.TTL+time.Minute)
	if err != nil {
		return nil, "", err
	}
	var tokBytes [32]byte
	if _, err := rand.Read(tokBytes[:]); err != nil {
		return nil, "", err
	}
	rawTok := hex.EncodeToString(tokBytes[:])
	exp := time.Now().UTC().Add(opts.TTL)

	ln, err := tls.Listen("tcp", net.JoinHostPort(bindIP, fmt.Sprintf("%d", opts.Port)), &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
	})
	if err != nil {
		return nil, "", err
	}
	port := ln.Addr().(*net.TCPAddr).Port
	encKey, err := EncodeKey(Key{
		IP:          bindIP,
		Port:        port,
		Token:       rawTok,
		Fingerprint: fp,
		ExpiresAt:   exp.Format(time.RFC3339),
	})
	if err != nil {
		_ = ln.Close()
		return nil, "", err
	}

	s := &Server{
		listener:    ln,
		tokenHash:   hashStr(rawTok),
		expiresAt:   exp,
		bundlePath:    opts.BundlePath,
		meta:          opts.Meta,
		onAck:         opts.OnAck,
		onAuthFailure: opts.OnAuthFailure,
		keyEncoded:    encKey,
		fingerprint: fp,
		done:        make(chan struct{}),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /preflight", s.auth(s.handlePreflight))
	mux.HandleFunc("GET /bundle", s.auth(s.handleBundle))
	mux.HandleFunc("POST /ack", s.auth(s.handleAck))
	s.httpSrv = &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		_ = s.httpSrv.Serve(ln)
	}()
	go func() {
		t := time.NewTimer(opts.TTL)
		defer t.Stop()
		select {
		case <-t.C:
			s.Close()
		case <-s.done:
		}
	}()
	return s, encKey, nil
}

func (s *Server) Done() <-chan struct{} { return s.done }

func (s *Server) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.consumed = true
		s.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		_ = s.httpSrv.Shutdown(ctx)
		_ = s.listener.Close()
		close(s.done)
	})
}

func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		expired := time.Now().UTC().After(s.expiresAt)
		done := s.consumed
		want := s.tokenHash
		s.mu.Unlock()
		if expired || done {
			http.Error(w, "migration session expired or consumed", http.StatusGone)
			return
		}
		tok := strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		got := hashStr(tok)
		if len(got) != len(want) || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
			if s.onAuthFailure != nil {
				ip := r.RemoteAddr
				if h, _, err := net.SplitHostPort(ip); err == nil {
					ip = h
				}
				s.onAuthFailure(ip)
			}
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next(w, r)
	}
}

func (s *Server) handlePreflight(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(s.meta)
}

func (s *Server) handleBundle(w http.ResponseWriter, _ *http.Request) {
	f, err := os.Open(s.bundlePath)
	if err != nil {
		http.Error(w, "bundle unavailable", http.StatusInternalServerError)
		return
	}
	defer f.Close()
	w.Header().Set("Content-Type", "application/gzip")
	_, _ = io.Copy(w, f)
}

func (s *Server) handleAck(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	s.consumed = true
	cb := s.onAck
	s.mu.Unlock()
	w.WriteHeader(http.StatusOK)
	if cb != nil {
		cb()
	}
	go s.Close()
}

// Pull connects to a source migration listener with exact certificate fingerprint pinning,
// validates preflight metadata, streams the bundle to a temporary file, and acknowledges on success.
func Pull(ctx context.Context, rawKey, destArch string, freeBytes int64, dstPath string) (Meta, error) {
	k, err := DecodeKey(rawKey)
	if err != nil {
		return Meta{}, err
	}
	tlsCfg, err := PinnedTLSConfig(k.Fingerprint)
	if err != nil {
		return Meta{}, err
	}
	cli := &http.Client{
		Timeout:   10 * time.Minute,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}
	base := fmt.Sprintf("https://%s", net.JoinHostPort(k.IP, fmt.Sprintf("%d", k.Port)))

	reqP, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/preflight", nil)
	if err != nil {
		return Meta{}, err
	}
	reqP.Header.Set("Authorization", "Bearer "+k.Token)
	respP, err := cli.Do(reqP)
	if err != nil {
		return Meta{}, err
	}
	defer respP.Body.Close()
	if respP.StatusCode >= 300 {
		return Meta{}, fmt.Errorf("preflight rejected: HTTP %d", respP.StatusCode)
	}
	var meta Meta
	if err := json.NewDecoder(io.LimitReader(respP.Body, 4<<20)).Decode(&meta); err != nil {
		return Meta{}, err
	}
	if err := Preflight(true, destArch, meta.Arch, freeBytes, meta.TotalBytes); err != nil {
		return Meta{}, err
	}

	reqB, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/bundle", nil)
	if err != nil {
		return Meta{}, err
	}
	reqB.Header.Set("Authorization", "Bearer "+k.Token)
	respB, err := cli.Do(reqB)
	if err != nil {
		return Meta{}, err
	}
	defer respB.Body.Close()
	if respB.StatusCode >= 300 {
		return Meta{}, fmt.Errorf("bundle transfer rejected: HTTP %d", respB.StatusCode)
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Meta{}, err
	}
	if _, err := io.Copy(f, io.LimitReader(respB.Body, MaxBundleBytes+1)); err != nil {
		_ = f.Close()
		_ = os.Remove(dstPath)
		return Meta{}, err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(dstPath)
		return Meta{}, err
	}
	return meta, nil
}

// Ack notifies the source listener that checksum verification and activation succeeded.
func Ack(ctx context.Context, rawKey string) error {
	k, err := DecodeKey(rawKey)
	if err != nil {
		return err
	}
	tlsCfg, err := PinnedTLSConfig(k.Fingerprint)
	if err != nil {
		return err
	}
	cli := &http.Client{
		Timeout:   15 * time.Second,
		Transport: &http.Transport{TLSClientConfig: tlsCfg},
	}
	base := fmt.Sprintf("https://%s", net.JoinHostPort(k.IP, fmt.Sprintf("%d", k.Port)))
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/ack", nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+k.Token)
	resp, err := cli.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}
