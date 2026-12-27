package cluster

import (
	"bufio"
	"context"
	"crypto/subtle"
	"fmt"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/crypto/ssh"

	"engine/crypto"
	"engine/jobs"
)

var (
	provHostRe  = regexp.MustCompile(`^[A-Za-z0-9._-]{1,253}$`)
	provEmailRe = regexp.MustCompile(`^[^\s'"\\;` + "`" + `$|&<>]{3,254}$`)
)

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// ProvisionReq carries ephemeral SSH credentials held strictly in memory (never persisted).
type ProvisionReq struct {
	Host           string
	Port           int
	User           string
	Password       string
	SSHKey         string
	HostKeySHA256  string // Required pinned SHA256:<base64> SSH host key fingerprint.
	Hostname       string
	Email          string
	Script         string
}

// Provision connects over SSH once, executes the worker bootstrap command, extracts any
// emitted 64-char hex root API token, and closes the SSH session immediately.
func Provision(ctx context.Context, req ProvisionReq, emit jobs.Emit) (string, error) {
	if req.Port <= 0 {
		req.Port = 22
	}
	if req.User == "" {
		req.User = "root"
	}
	if strings.TrimSpace(req.HostKeySHA256) == "" {
		return "", fmt.Errorf("host_key_sha256 fingerprint is required (refusing unverified SSH host key)")
	}
	if strings.TrimSpace(req.Script) == "" {
		if !provHostRe.MatchString(req.Hostname) {
			return "", fmt.Errorf("invalid worker hostname %q", req.Hostname)
		}
		if !provEmailRe.MatchString(req.Email) || !strings.Contains(req.Email, "@") {
			return "", fmt.Errorf("invalid worker email %q", req.Email)
		}
	}
	var auths []ssh.AuthMethod
	if strings.TrimSpace(req.SSHKey) != "" {
		signer, err := ssh.ParsePrivateKey([]byte(req.SSHKey))
		if err != nil {
			return "", fmt.Errorf("parse ssh key: %w", err)
		}
		auths = append(auths, ssh.PublicKeys(signer))
	}
	if req.Password != "" {
		auths = append(auths, ssh.Password(req.Password))
	}
	if len(auths) == 0 {
		return "", fmt.Errorf("ssh_key or password is required")
	}

	expectedFP := strings.TrimSpace(req.HostKeySHA256)
	hostKeyCB := func(_ string, _ net.Addr, key ssh.PublicKey) error {
		got := ssh.FingerprintSHA256(key)
		if subtle.ConstantTimeCompare([]byte(got), []byte(expectedFP)) != 1 {
			return fmt.Errorf("ssh host key mismatch: got %s want %s", got, expectedFP)
		}
		return nil
	}

	addr := net.JoinHostPort(req.Host, fmt.Sprintf("%d", req.Port))
	cfg := &ssh.ClientConfig{
		User:            req.User,
		Auth:            auths,
		HostKeyCallback: hostKeyCB,
		Timeout:         15 * time.Second,
	}
	if emit != nil {
		emit("stdout", "[stage:provision] connecting to "+addr)
	}
	nd := &net.Dialer{Timeout: 15 * time.Second}
	rawConn, err := nd.DialContext(ctx, "tcp", addr)
	if err != nil {
		return "", fmt.Errorf("ssh dial %s: %w", addr, err)
	}
	stopClose := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = rawConn.Close()
		case <-stopClose:
		}
	}()
	c, chans, reqs, err := ssh.NewClientConn(rawConn, addr, cfg)
	if err != nil {
		close(stopClose)
		_ = rawConn.Close()
		return "", fmt.Errorf("ssh handshake %s: %w", addr, err)
	}
	cli := ssh.NewClient(c, chans, reqs)
	defer func() {
		close(stopClose)
		_ = cli.Close()
	}()

	sess, err := cli.NewSession()
	if err != nil {
		return "", err
	}
	defer sess.Close()

	stdout, err := sess.StdoutPipe()
	if err != nil {
		return "", err
	}
	stderr, err := sess.StderrPipe()
	if err != nil {
		return "", err
	}
	cmd := req.Script
	if strings.TrimSpace(cmd) == "" {
		qh := shellQuote(req.Hostname)
		qe := shellQuote(req.Email)
		cmd = fmt.Sprintf("LIGHTR_MODE=worker LIGHTR_HOST=%s LIGHTR_EMAIL=%s LIGHTR_SKIP_DNS_CHECK=1 /usr/local/bin/lightr init --mode worker --host %s --email %s --skip-dns-check",
			qh, qe, qh, qe)
	}
	if err := sess.Start(cmd); err != nil {
		return "", err
	}
	redactor := crypto.NewRedactor()
	if req.Password != "" {
		redactor.Add(req.Password)
	}
	var token string
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		scErr := bufio.NewScanner(stderr)
		for scErr.Scan() {
			if emit != nil {
				emit("stderr", redactor.Scrub(scErr.Text()))
			}
		}
	}()
	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if isHex64(line) {
			token = line
			redactor.Add(line)
			continue
		}
		if emit != nil {
			emit("stdout", redactor.Scrub(line))
		}
	}
	wg.Wait()
	if err := sess.Wait(); err != nil {
		return "", fmt.Errorf("remote bootstrap failed: %w", err)
	}
	if token == "" {
		return "", fmt.Errorf("worker bootstrap did not emit a 64-char hex token")
	}
	return token, nil
}

func isHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, r := range s {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}
