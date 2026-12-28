package build

import (
	"context"
	"fmt"
	"sort"
)

type Pack struct{}

func (p *Pack) Name() string { return "buildpacks" }

func (p *Pack) Build(ctx context.Context, req Request, log LogFunc) (Result, error) {
	bin, ok := lookupBuilderBin("pack")
	if !ok {
		return Result{}, fmt.Errorf("pack CLI (buildpacks) is not installed on this server; install it via POST /v1/builders/install ({\"builder\":\"pack\"})")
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
	args := []string{"build", req.ImageTag, "--path", appDir, "--builder", "paketobuildpacks/builder-jammy-base", "--trust-builder"}
	if req.NoCache {
		args = append(args, "--clear-cache")
	}
	keys := make([]string, 0, len(req.Env))
	for k := range req.Env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	procEnv := MinimalHostEnv()
	for _, k := range keys {
		// Pass env name only so pack reads the value from procEnv, never argv.
		args = append(args, "--env", k)
		procEnv = append(procEnv, k+"="+req.Env[k])
	}
	rLog := redactLog(log, req.Env, req.Redactor)
	if err := runCmd(ctx, appDir, procEnv, bin, args, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("pack build: %w", err)
	}
	return Result{ImageTag: req.ImageTag}, nil
}
