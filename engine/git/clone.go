package git

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/jobs"
)

var (
	scpSSHRe    = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9._-]+:[A-Za-z0-9._/\-~]+$`)
	gitBranchRe = regexp.MustCompile(`^[A-Za-z0-9._/\-]{1,200}$`)
)

// ValidateRepoURL allowlists only https://, http://, ssh://, and SCP-style SSH remotes,
// rejecting leading hyphens, file://, ext::, and malformed URLs.
func ValidateRepoURL(raw string) error {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "-") || strings.ContainsAny(s, "\x00\r\n") {
		return fmt.Errorf("invalid repository URL %q", raw)
	}
	if scpSSHRe.MatchString(s) {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return fmt.Errorf("invalid repository URL %q", raw)
	}
	switch strings.ToLower(u.Scheme) {
	case "https", "http", "ssh":
		return nil
	default:
		return fmt.Errorf("disallowed git protocol scheme %q", u.Scheme)
	}
}

// ValidateBranch rejects leading hyphens and unsafe characters in Git branch names.
func ValidateBranch(branch string) error {
	b := strings.TrimSpace(branch)
	if b == "" {
		return nil
	}
	if strings.HasPrefix(b, "-") || strings.Contains(b, "..") || !gitBranchRe.MatchString(b) {
		return fmt.Errorf("invalid git branch %q", branch)
	}
	return nil
}

func Clone(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, repoURL, branch, destDir string, emit jobs.Emit) (string, error) {
	if err := ValidateRepoURL(repoURL); err != nil {
		return "", err
	}
	if err := ValidateBranch(branch); err != nil {
		return "", err
	}
	if strings.TrimSpace(destDir) == "" || strings.HasPrefix(destDir, "-") {
		return "", errors.New("invalid clone destination")
	}
	if err := os.MkdirAll(filepath.Dir(destDir), 0o700); err != nil {
		return "", err
	}
	cloneURL := repoURL
	redactor := crypto.NewRedactor()
	env := []string{"GIT_TERMINAL_PROMPT=0"}
	for _, k := range []string{"PATH", "HOME", "TMPDIR"} {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			env = append(env, k+"="+v)
		}
	}
	var cleanup []string
	defer func() {
		for _, f := range cleanup {
			_ = os.Remove(f)
		}
	}()

	if providerID != "" {
		p, err := db.GetProvider(ctx, providerID)
		if err != nil {
			return "", err
		}
		cfg, err := ResolveConfig(p, cipher)
		if err != nil {
			return "", err
		}
		if cfg.Secret != "" {
			redactor.Add(cfg.Secret)
		}
		if cfg.SSHPrivateKey != "" {
			redactor.Add(cfg.SSHPrivateKey)
		}
		if p.Driver == "ssh" && cfg.SSHPrivateKey != "" {
			kf, err := os.CreateTemp("", "lightr-ssh-*")
			if err != nil {
				return "", err
			}
			kp := kf.Name()
			cleanup = append(cleanup, kp)
			_ = kf.Chmod(0o600)
			_, _ = kf.WriteString(cfg.SSHPrivateKey)
			_ = kf.Close()
			quotedKP := "'" + strings.ReplaceAll(kp, "'", `'\''`) + "'"
			env = append(env, fmt.Sprintf("GIT_SSH_COMMAND=ssh -i %s -o StrictHostKeyChecking=accept-new -o IdentitiesOnly=yes", quotedKP))
		} else if cfg.Secret != "" && strings.HasPrefix(repoURL, "https://") {
			user := cfg.Username
			if user == "" {
				if p.Driver == "gitlab" {
					user = "oauth2"
				} else {
					user = "x-access-token"
				}
			}
			// Supply HTTPS credentials via a 0700 askpass script reading env vars
			// so secrets never appear in remote URLs, git args, or /proc/cmdline.
			ap, err := os.CreateTemp("", "lightr-askpass-*")
			if err != nil {
				return "", err
			}
			apPath := ap.Name()
			cleanup = append(cleanup, apPath)
			_ = ap.Chmod(0o700)
			_, _ = ap.WriteString("#!/bin/sh\ncase \"$1\" in\n  *Username*|*username*) printf '%s\\n' \"$LIGHTR_GIT_USER\" ;;\n  *) printf '%s\\n' \"$LIGHTR_GIT_PASS\" ;;\nesac\n")
			_ = ap.Close()
			env = append(env,
				"GIT_ASKPASS="+apPath,
				"LIGHTR_GIT_USER="+user,
				"LIGHTR_GIT_PASS="+cfg.Secret,
			)
		}
	}

	runGitStream := func(args []string) error {
		cmd := exec.CommandContext(ctx, "git", args...)
		cmd.Env = env
		stderr, err := cmd.StderrPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		sc := bufio.NewScanner(stderr)
		sc.Buffer(make([]byte, 32*1024), 512*1024)
		for sc.Scan() {
			if emit != nil {
				emit("stderr", "[stage:clone] "+redactor.Scrub(sc.Text()))
			}
		}
		scanErr := sc.Err()
		if err := cmd.Wait(); err != nil {
			return fmt.Errorf("%s", redactor.Scrub(err.Error()))
		}
		return scanErr
	}

	baseGitFlags := []string{
		"-c", "protocol.ext.allow=never",
		"-c", "protocol.file.allow=never",
		"-c", "core.hooksPath=/dev/null",
	}

	args := append([]string(nil), baseGitFlags...)
	args = append(args, "clone", "--depth", "1", "--progress")
	if branch != "" {
		args = append(args, "--branch", branch)
	}
	args = append(args, "--", cloneURL, destDir)

	if err := runGitStream(args); err != nil {
		return "", fmt.Errorf("git clone failed: %s", redactor.Scrub(err.Error()))
	}

	if info, stErr := os.Stat(filepath.Join(destDir, ".gitmodules")); stErr == nil && info.Mode().IsRegular() {
		if emit != nil {
			emit("stdout", "[stage:clone] initializing git submodules")
		}
		subShallow := append([]string(nil), baseGitFlags...)
		subShallow = append(subShallow, "-C", destDir, "submodule", "update", "--init", "--recursive", "--depth", "2", "--progress")
		if err := runGitStream(subShallow); err != nil {
			if emit != nil {
				emit("stdout", "[stage:clone] shallow submodule fetch failed; retrying full submodule fetch")
			}
			subFull := append([]string(nil), baseGitFlags...)
			subFull = append(subFull, "-C", destDir, "submodule", "update", "--init", "--recursive", "--progress")
			if err2 := runGitStream(subFull); err2 != nil {
				return "", fmt.Errorf("git submodule update failed: %s", redactor.Scrub(err2.Error()))
			}
		}
	}

	out, err := exec.CommandContext(ctx, "git", "-C", destDir, "rev-parse", "HEAD").Output()
	if err != nil {
		return "", nil
	}
	return strings.TrimSpace(string(out)), nil
}
