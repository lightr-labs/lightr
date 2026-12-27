package build

import (
	"context"
	"fmt"
	"os/exec"
	"sort"
)

type Nixpacks struct{}

func (n *Nixpacks) Name() string { return "nixpacks" }

func (n *Nixpacks) Build(ctx context.Context, req Request, log LogFunc) (Result, error) {
	if _, err := exec.LookPath("nixpacks"); err != nil {
		return Result{}, fmt.Errorf("nixpacks CLI is not installed on this server; install it via Settings/Builders or POST /v1/builders/install ({\"builder\":\"nixpacks\"})")
	}
	appDir := req.AppDir
	if appDir == "" {
		appDir = req.RepoDir
	}
	for k := range req.Env {
		if err := ValidateEnvKey(k); err != nil {
			return Result{}, err
		}
	}
	args := []string{"build", appDir, "--name", req.ImageTag}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	procEnv := MinimalHostEnv()
	for _, k := range keys {
		args = append(args, "--env", k)
		procEnv = append(procEnv, k+"="+req.Env[k])
	}
	if req.NoCache {
		args = append(args, "--no-cache")
	}
	if req.BuildCmd != "" {
		args = append(args, "--build-cmd", req.BuildCmd)
	}
	if req.StartCmd != "" {
		args = append(args, "--start-cmd", req.StartCmd)
	}
	rLog := redactLog(log, req.Env, req.Redactor)
	if err := runCmd(ctx, appDir, procEnv, "nixpacks", args, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("nixpacks build: %w", err)
	}
	return Result{ImageTag: req.ImageTag}, nil
}
