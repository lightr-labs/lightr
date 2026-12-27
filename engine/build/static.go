package build

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
)

type Static struct{}

func (s *Static) Name() string { return "static" }

func (s *Static) Build(ctx context.Context, req Request, log LogFunc) (Result, error) {
	appDir := req.AppDir
	if appDir == "" {
		appDir = req.RepoDir
	}
	pub := req.PublishDir
	if pub == "" {
		pub = "."
		for _, cand := range []string{"dist", "build", "out", "public"} {
			if info, err := os.Stat(filepath.Join(appDir, cand, "index.html")); err == nil && !info.IsDir() {
				pub = cand
				break
			}
		}
	}
	tmp, err := os.MkdirTemp("", "lightr-static-*")
	if err != nil {
		return Result{}, err
	}
	defer os.RemoveAll(tmp)

	caddyfile := ":8080 {\n\troot * /srv\n\tencode zstd gzip\n\ttry_files {path} /index.html\n\tfile_server\n}\n"
	b64 := base64.StdEncoding.EncodeToString([]byte(caddyfile))
	df := fmt.Sprintf("FROM caddy:2-alpine\nCOPY --chown=caddy:caddy . /srv\nRUN printf '%%s' '%s' | base64 -d > /etc/caddy/Caddyfile\nEXPOSE 8080\n", b64)
	dfPath := filepath.Join(tmp, "Dockerfile")
	if err := os.WriteFile(dfPath, []byte(df), 0o600); err != nil {
		return Result{}, err
	}
	srcDir, err := ContainPath(appDir, pub)
	if err != nil {
		return Result{}, fmt.Errorf("invalid publish_dir: %w", err)
	}
	if info, err := os.Lstat(srcDir); err != nil || !info.IsDir() {
		return Result{}, fmt.Errorf("publish_dir is not a valid directory: %q", pub)
	}
	args := []string{"buildx", "build", "--progress=plain", "--load", "-t", req.ImageTag, "-f", dfPath}
	if req.NoCache {
		args = append(args, "--no-cache")
	}
	args = append(args, srcDir)
	rLog := redactLog(log, req.Env, req.Redactor)
	if err := runCmd(ctx, srcDir, MinimalHostEnv(), "docker", args, "build", rLog); err != nil {
		return Result{}, fmt.Errorf("static build: %w", err)
	}
	return Result{ImageTag: req.ImageTag, Runtime: "static", Ports: []int{8080}}, nil
}
