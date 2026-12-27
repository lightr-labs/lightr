package build

import (
	"context"
	"fmt"
	"path/filepath"
	"sort"
)

type Dockerfile struct{}

func (d *Dockerfile) Name() string { return "dockerfile" }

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
	var df string
	var err error
	if req.Dockerfile == "" {
		df, err = ContainPath(appDir, "Dockerfile")
	} else {
		df, err = ContainPath(req.RepoDir, req.Dockerfile)
	}
	if err != nil {
		return Result{}, fmt.Errorf("invalid dockerfile path: %w", err)
	}
	for k := range req.Env {
		if err := ValidateEnvKey(k); err != nil {
			return Result{}, err
		}
	}
	args := []string{"buildx", "build", "--progress=plain", "--load", "-t", req.ImageTag, "-f", df, "--build-arg", "cache-key=lightr-" + req.ServiceID}
	if req.NoCache {
		args = append(args, "--no-cache")
	}
	if req.MemoryMB > 0 {
		args = append(args, "--memory", fmt.Sprintf("%dm", req.MemoryMB))
	}
	if req.CPUs > 0 {
		args = append(args, "--cpus", fmt.Sprintf("%.2f", req.CPUs))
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
	}
	if err := runCmd(ctx, appDir, procEnv, "docker", args, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("dockerfile build: %w", err)
	}
	return Result{ImageTag: req.ImageTag}, nil
}
