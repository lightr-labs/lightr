package build

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

const RailpackFrontend = "ghcr.io/railwayapp/railpack-frontend"

type Railpack struct{}

func (r *Railpack) Name() string { return "railpack" }

func SecretsHash(env map[string]string) string {
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	h := sha256.New()
	for _, k := range keys {
		h.Write([]byte(k + "=" + env[k] + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func ParseInfo(data []byte) (string, error) {
	var info struct {
		Runtime           string   `json:"runtime"`
		DetectedProviders []string `json:"detectedProviders"`
	}
	if err := json.Unmarshal(data, &info); err != nil {
		return "", err
	}
	if info.Runtime != "" {
		return info.Runtime, nil
	}
	return strings.Join(info.DetectedProviders, ","), nil
}

func RailpackCommands(req Request, planPath, infoPath string) (prepArgs, buildArgs, procEnv []string, hash string) {
	appDir := req.AppDir
	if appDir == "" {
		appDir = req.RepoDir
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		if ValidateEnvKey(k) != nil {
			continue
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	safeEnv := make(map[string]string, len(keys))
	for _, k := range keys {
		safeEnv[k] = req.Env[k]
	}
	hash = SecretsHash(safeEnv)

	prepArgs = []string{"prepare", appDir, "--plan-out", planPath, "--info-out", infoPath}
	for _, k := range keys {
		// Pass env key name only so secret values stay in procEnv instead of argv.
		prepArgs = append(prepArgs, "--env", k)
	}
	if req.BuildCmd != "" {
		prepArgs = append(prepArgs, "--build-cmd", req.BuildCmd)
	}
	if req.StartCmd != "" {
		prepArgs = append(prepArgs, "--start-cmd", req.StartCmd)
	}

	buildArgs = []string{
		"buildx", "build", "--progress=plain",
		"--build-arg", "BUILDKIT_SYNTAX=" + RailpackFrontend,
		"--build-arg", "cache-key=lightr-" + req.ServiceID,
		"--build-arg", "secrets-hash=" + hash,
		"-f", planPath,
	}
	if req.NoCache {
		buildArgs = append(buildArgs, "--no-cache")
	}
	procEnv = MinimalHostEnv()
	for _, k := range keys {
		buildArgs = append(buildArgs, "--secret", "id="+k+",env="+k)
		procEnv = append(procEnv, k+"="+safeEnv[k])
	}
	buildArgs = append(buildArgs, "-t", req.ImageTag, "--load", appDir)
	return prepArgs, buildArgs, procEnv, hash
}

func (r *Railpack) Build(ctx context.Context, req Request, log LogFunc) (Result, error) {
	if _, err := exec.LookPath("railpack"); err != nil {
		return Result{}, fmt.Errorf("railpack CLI is not installed on this server; install it via POST /v1/builders/install ({\"builder\":\"railpack\"})")
	}
	for k := range req.Env {
		if err := ValidateEnvKey(k); err != nil {
			return Result{}, err
		}
	}
	appDir := req.AppDir
	if appDir == "" {
		appDir = req.RepoDir
	}
	if req.RepoDir != "" && req.AppDir != "" {
		rel, err := filepath.Rel(req.RepoDir, req.AppDir)
		if err != nil {
			return Result{}, fmt.Errorf("invalid app dir: %w", err)
		}
		if _, err := ContainPath(req.RepoDir, rel); err != nil {
			return Result{}, fmt.Errorf("invalid app dir: %w", err)
		}
	}
	tmp, err := os.MkdirTemp("", "lightr-railpack-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)
	planPath := filepath.Join(tmp, "railpack-plan.json")
	infoPath := filepath.Join(tmp, "railpack-info.json")
	prepArgs, buildArgs, procEnv, hash := RailpackCommands(req, planPath, infoPath)
	rLog := redactLog(log, req.Env, req.Redactor)
	if rLog != nil {
		rLog("build", "stdout", "railpack prepare (secrets-hash="+hash[:12]+")")
	}
	if err := runCmd(ctx, appDir, procEnv, "railpack", prepArgs, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("railpack prepare: %w", err)
	}
	var rt string
	if raw, err := os.ReadFile(infoPath); err == nil {
		rt, _ = ParseInfo(raw)
	}
	if err := runCmd(ctx, appDir, procEnv, "docker", buildArgs, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("railpack buildx: %w", err)
	}
	return Result{ImageTag: req.ImageTag, Runtime: rt}, nil
}
