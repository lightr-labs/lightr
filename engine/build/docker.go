package build

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type Dockerfile struct{}

func (d *Dockerfile) Name() string { return "dockerfile" }

var (
	dfFromAsRe = regexp.MustCompile(`(?i)^\s*FROM\s+(?:--[A-Za-z0-9_-]+=\S+\s+)*\S+\s+AS\s+([A-Za-z0-9][A-Za-z0-9._-]*)(?:\s+#.*)?\s*$`)
	dfFromRe   = regexp.MustCompile(`(?i)^\s*FROM\s+`)
)

func isNonRunnableStage(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.TrimRight(s, "0123456789")
	s = strings.Trim(s, "-_")
	if s == "" {
		return false
	}
	exact := map[string]bool{
		"upload-artifact": true, "upload_artifact": true, "upload": true,
		"artifact": true, "artifacts": true,
		"pr-test": true, "pr_test": true, "test": true, "tests": true, "testing": true,
		"e2e": true, "integration-test": true, "integration_test": true, "unit-test": true, "unit_test": true,
		"lint": true, "linter": true, "format": true, "fmt": true,
		"ci": true, "check": true, "checks": true, "verify": true,
		"export": true, "coverage": true, "bench": true, "benchmark": true,
		"docs": true, "storybook": true,
	}
	if exact[s] {
		return true
	}
	for _, tok := range strings.FieldsFunc(s, func(r rune) bool { return r == '-' || r == '_' }) {
		if tok == "artifact" || tok == "artifacts" || tok == "upload" || tok == "linter" {
			return true
		}
	}
	return false
}

func isBuildOnlyStage(name string) bool {
	s := strings.ToLower(strings.TrimSpace(name))
	s = strings.TrimRight(s, "0123456789")
	s = strings.Trim(s, "-_")
	switch s {
	case "base", "build", "builder", "deps", "dependencies", "tooling", "tools", "compile", "compiler", "dev", "development", "fetcher", "fetch":
		return true
	}
	return strings.HasPrefix(s, "build_") || strings.HasPrefix(s, "build-") || strings.HasPrefix(s, "builder_") || strings.HasPrefix(s, "builder-")
}

// SelectDockerfileTarget inspects a multi-stage Dockerfile and chooses a runnable stage
// when the trailing stage is clearly a CI/test/artifact stage (e.g. upload-artifact, pr-test3).
// Returns ("", "") for single-stage Dockerfiles or when the trailing stage is already runnable.
func SelectDockerfileTarget(content string) (target, skipped string) {
	type stage struct {
		name string
	}
	var stages []stage
	for _, line := range strings.Split(content, "\n") {
		trim := strings.TrimSpace(line)
		if trim == "" || strings.HasPrefix(trim, "#") {
			continue
		}
		if !dfFromRe.MatchString(trim) {
			continue
		}
		if m := dfFromAsRe.FindStringSubmatch(trim); len(m) == 2 {
			stages = append(stages, stage{name: m[1]})
		} else {
			stages = append(stages, stage{name: ""})
		}
	}
	if len(stages) < 2 {
		return "", ""
	}
	last := stages[len(stages)-1].name
	if last == "" || !isNonRunnableStage(last) {
		return "", ""
	}
	preferred := []string{"release", "production", "prod", "runner", "runtime", "final", "app", "server", "web", "dist", "main"}
	for _, want := range preferred {
		for _, st := range stages[:len(stages)-1] {
			if strings.EqualFold(st.name, want) {
				return st.name, last
			}
		}
	}
	for i := len(stages) - 2; i >= 0; i-- {
		n := stages[i].name
		if n != "" && !isNonRunnableStage(n) && !isBuildOnlyStage(n) {
			return n, last
		}
	}
	for i := len(stages) - 2; i >= 0; i-- {
		n := stages[i].name
		if n != "" && !isNonRunnableStage(n) {
			return n, last
		}
	}
	return "", ""
}

func resolveDockerfilePath(repoDir, appDir, explicit string) (string, error) {
	if explicit != "" {
		return ContainPath(repoDir, explicit)
	}
	var lastErr error
	for _, name := range []string{
		"Dockerfile", "dockerfile", "Containerfile",
		"docker/Dockerfile", "docker/dockerfile", "docker/Containerfile",
	} {
		cand, err := ContainPath(appDir, name)
		if err == nil {
			if info, stErr := os.Lstat(cand); stErr == nil && info.Mode().IsRegular() {
				return cand, nil
			}
		} else {
			lastErr = err
		}
	}
	if lastErr != nil {
		return "", lastErr
	}
	return ContainPath(appDir, "Dockerfile")
}

func (d *Dockerfile) Build(ctx context.Context, req Request, log LogFunc) (Result, error) {
	appDir := req.AppDir
	if appDir == "" {
		appDir = req.RepoDir
	}
	if req.RepoDir != "" && req.AppDir != "" {
		rel, err := filepath.Rel(req.RepoDir, req.AppDir)
		if err != nil {
			return Result{}, fmt.Errorf("invalid app dir: %w", err)
		}
		if appDir, err = ContainPath(req.RepoDir, rel); err != nil {
			return Result{}, fmt.Errorf("invalid app dir: %w", err)
		}
	}
	df, err := resolveDockerfilePath(req.RepoDir, appDir, req.Dockerfile)
	if err != nil {
		return Result{}, fmt.Errorf("invalid dockerfile path: %w", err)
	}
	for k := range req.Env {
		if err := ValidateEnvKey(k); err != nil {
			return Result{}, err
		}
	}
	target, skipped := "", ""
	if raw, readErr := os.ReadFile(df); readErr == nil {
		target, skipped = SelectDockerfileTarget(string(raw))
	}
	args := []string{"buildx", "build", "--progress=plain", "--load", "-t", req.ImageTag, "-f", df, "--build-arg", "cache-key=lightr-" + req.ServiceID}
	if target != "" {
		args = append(args, "--target", target)
	}
	if req.NoCache {
		args = append(args, "--no-cache")
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	procEnv := MinimalHostEnv()
	for _, k := range keys {
		// Pass build-arg name only so Buildx reads the value from procEnv, never argv.
		args = append(args, "--build-arg", k)
		procEnv = append(procEnv, k+"="+req.Env[k])
	}
	args = append(args, appDir)
	rLog := redactLog(log, req.Env, req.Redactor)
	if rLog != nil {
		rLog("build", "stdout", fmt.Sprintf("Building Dockerfile %s", df))
		if target != "" {
			rLog("build", "stdout", fmt.Sprintf("Multi-stage Dockerfile: targeting stage %q (skipping trailing stage %q)", target, skipped))
		}
	}
	if err := runCmd(ctx, appDir, procEnv, "docker", args, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("dockerfile build: %w", err)
	}
	return Result{ImageTag: req.ImageTag}, nil
}
