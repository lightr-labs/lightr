package build

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"

	"engine/crypto"
	"engine/jobs"
)

var (
	envKeyRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// Reserved host control env keys blocked from user build/service env maps.
	reservedEnvExact = map[string]bool{
		"PATH": true, "HOME": true, "SHELL": true, "ENV": true, "BASH_ENV": true,
		"IFS": true, "TMPDIR": true, "USER": true, "LOGNAME": true,
	}
	reservedEnvPrefixes = []string{"LD_", "DOCKER_", "XDG_", "GIT_", "SSH_", "LIGHTR_"}
)

// ValidateEnvKey enforces strict POSIX identifier syntax and rejects reserved host control keys.
func ValidateEnvKey(key string) error {
	if !envKeyRe.MatchString(key) {
		return fmt.Errorf("invalid env key %q: must match ^[A-Za-z_][A-Za-z0-9_]*$", key)
	}
	upper := strings.ToUpper(key)
	if reservedEnvExact[upper] {
		return fmt.Errorf("reserved env key %q is not allowed", key)
	}
	for _, p := range reservedEnvPrefixes {
		if strings.HasPrefix(upper, p) {
			return fmt.Errorf("reserved env key prefix %q is not allowed (%s)", p, key)
		}
	}
	return nil
}

// MinimalHostEnv returns a minimal explicit host environment allowlist for builder subprocesses.
func isDirWritable(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false
	}
	probe, err := os.CreateTemp(dir, ".wprobe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

func setEnvVar(env []string, key, val string) []string {
	prefix := key + "="
	for i, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			env[i] = prefix + val
			return env
		}
	}
	return append(env, prefix+val)
}

func getEnvVar(env []string, key string) string {
	prefix := key + "="
	for _, kv := range env {
		if strings.HasPrefix(kv, prefix) {
			return kv[len(prefix):]
		}
	}
	return ""
}

func writableBuildStateRoot() string {
	for _, candidate := range []string{"/var/lib/lightr/builds/.state", filepath.Join(os.TempDir(), "lightr-build-state")} {
		if isDirWritable(candidate) {
			return candidate
		}
	}
	return ""
}

// EnsureWritableBuildEnv ensures DOCKER_CONFIG, HOME, XDG_CONFIG_HOME, and XDG_CACHE_HOME
// point to writable directories during container builds. Under hardened systemd units
// (ProtectSystem=strict, ProtectHome=yes), /root/.docker is read-only and breaks docker buildx.
func EnsureWritableBuildEnv(env []string) []string {
	out := append([]string(nil), env...)
	var fallbackRoot string
	getRoot := func() string {
		if fallbackRoot == "" {
			fallbackRoot = writableBuildStateRoot()
		}
		return fallbackRoot
	}

	home := getEnvVar(out, "HOME")
	dockerCfg := getEnvVar(out, "DOCKER_CONFIG")

	// Determine whether Docker CLI's config dir is writable without creating /root/.docker.
	dockerWritable := false
	if dockerCfg != "" {
		dockerWritable = isDirWritable(dockerCfg)
	} else if home != "" {
		dockerWritable = isDirWritable(filepath.Join(home, ".docker"))
	}
	if !dockerWritable {
		if root := getRoot(); root != "" {
			dDir := filepath.Join(root, "docker")
			if isDirWritable(dDir) {
				out = setEnvVar(out, "DOCKER_CONFIG", dDir)
			}
		}
	}

	if home == "" || !isDirWritable(home) {
		if root := getRoot(); root != "" {
			hDir := filepath.Join(root, "home")
			if isDirWritable(hDir) {
				out = setEnvVar(out, "HOME", hDir)
			}
		}
	}
	if xdgCfg := getEnvVar(out, "XDG_CONFIG_HOME"); xdgCfg == "" || !isDirWritable(xdgCfg) {
		if root := getRoot(); root != "" {
			cDir := filepath.Join(root, "config")
			if isDirWritable(cDir) {
				out = setEnvVar(out, "XDG_CONFIG_HOME", cDir)
			}
		}
	}
	if xdgCache := getEnvVar(out, "XDG_CACHE_HOME"); xdgCache == "" || !isDirWritable(xdgCache) {
		if root := getRoot(); root != "" {
			caDir := filepath.Join(root, "cache")
			if isDirWritable(caDir) {
				out = setEnvVar(out, "XDG_CACHE_HOME", caDir)
			}
		}
	}
	return out
}

func MinimalHostEnv() []string {
	out := make([]string, 0, 10)
	hasPath := false
	hasBuildKit := false
	for _, k := range []string{"PATH", "HOME", "DOCKER_HOST", "DOCKER_CONFIG", "DOCKER_BUILDKIT", "TMPDIR", "XDG_CONFIG_HOME", "XDG_CACHE_HOME"} {
		if v, ok := os.LookupEnv(k); ok && v != "" {
			if k == "PATH" {
				hasPath = true
				if !strings.Contains(":"+v+":", ":/usr/local/bin:") {
					v = "/usr/local/bin:" + v
				}
			}
			if k == "DOCKER_BUILDKIT" {
				hasBuildKit = true
			}
			out = append(out, k+"="+v)
		}
	}
	if !hasPath {
		out = append(out, "PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin")
	}
	if !hasBuildKit {
		out = append(out, "DOCKER_BUILDKIT=1")
	}
	return EnsureWritableBuildEnv(out)
}

// ContainPath verifies rel resolves cleanly inside base (rejecting absolute paths, NULs,
// parent traversal, and symlinks escaping base).
func ContainPath(base, rel string) (string, error) {
	if strings.ContainsRune(base, '\x00') || strings.ContainsRune(rel, '\x00') {
		return "", errors.New("path contains null byte")
	}
	if strings.TrimSpace(base) == "" {
		return "", errors.New("base directory is required")
	}
	absBase, err := filepath.Abs(base)
	if err != nil {
		return "", err
	}
	realBase, err := filepath.EvalSymlinks(absBase)
	if err != nil {
		return "", fmt.Errorf("resolve base dir: %w", err)
	}
	if rel == "" || rel == "." {
		return realBase, nil
	}
	if filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, "\\") {
		return "", fmt.Errorf("path must be relative: %q", rel)
	}
	slash := strings.ReplaceAll(rel, "\\", "/")
	clean := filepath.Clean(slash)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return "", fmt.Errorf("path traversal denied: %q", rel)
	}
	cand := filepath.Join(realBase, clean)
	if cand != realBase && !strings.HasPrefix(cand, realBase+string(os.PathSeparator)) {
		return "", fmt.Errorf("path escapes root: %q", rel)
	}
	realCand, err := filepath.EvalSymlinks(cand)
	if err != nil {
		return "", err
	}
	if realCand != realBase && !strings.HasPrefix(realCand, realBase+string(os.PathSeparator)) {
		return "", fmt.Errorf("symlink escapes root: %q", rel)
	}
	return realCand, nil
}

type LogFunc func(stage, stream, line string)

type Detection struct {
	Engine     string   `json:"engine"`
	Runtime    string   `json:"runtime,omitempty"`
	RootDir    string   `json:"root_dir"`
	Dockerfile string   `json:"dockerfile,omitempty"`
	PublishDir string   `json:"publish_dir,omitempty"`
	Ports      []int    `json:"ports,omitempty"`
	Reasons    []string `json:"reasons,omitempty"`
}

type Request struct {
	ServiceID  string
	RepoDir    string
	AppDir     string
	ImageTag   string
	Dockerfile string
	PublishDir string
	BuildCmd   string
	StartCmd   string
	NoCache    bool
	MemoryMB   int
	CPUs       float64
	Env        map[string]string
	Redactor   *crypto.Redactor
}

func wrapLogRedactor(log LogFunc, r *crypto.Redactor) LogFunc {
	if log == nil || r == nil {
		return log
	}
	return func(stage, stream, line string) {
		log(stage, stream, r.Scrub(line))
	}
}

func newEnvRedactor(env map[string]string, base *crypto.Redactor) *crypto.Redactor {
	r := crypto.NewRedactor()
	if base != nil {
		// Base redactor may already carry provider/service secrets; combine via Scrub below.
		_ = base
	}
	for _, v := range env {
		r.Add(v)
	}
	return r
}

func redactLog(log LogFunc, env map[string]string, base *crypto.Redactor) LogFunc {
	if log == nil {
		return nil
	}
	er := newEnvRedactor(env, base)
	return func(stage, stream, line string) {
		if base != nil {
			line = base.Scrub(line)
		}
		log(stage, stream, er.Scrub(line))
	}
}

type Result struct {
	ImageTag string
	Runtime  string
	Ports    []int
}

type Builder interface {
	Name() string
	Build(ctx context.Context, req Request, log LogFunc) (Result, error)
}

type Tool struct {
	Name      string `json:"name"`
	Installed bool   `json:"installed"`
	Path      string `json:"path,omitempty"`
	Version   string `json:"version,omitempty"`
}

func Status(ctx context.Context) []Tool {
	specs := []struct {
		name, bin string
		args      []string
	}{
		{"docker_buildx", "docker", []string{"buildx", "version"}},
		{"railpack", "railpack", []string{"--version"}},
		{"nixpacks", "nixpacks", []string{"--version"}},
		{"pack", "pack", []string{"version"}},
	}
	out := make([]Tool, 0, len(specs))
	for _, s := range specs {
		t := Tool{Name: s.name}
		if p, ok := lookupBuilderBin(s.bin); ok {
			t.Installed = true
			t.Path = p
			if raw, err := exec.CommandContext(ctx, p, s.args...).CombinedOutput(); err == nil {
				t.Version = strings.TrimSpace(strings.Split(string(raw), "\n")[0])
			}
		}
		out = append(out, t)
	}
	return out
}

func InstallCmd(name string) (string, error) {
	switch strings.TrimSpace(name) {
	case "railpack":
		return "curl -fsSL https://railpack.com/install.sh | sh -s -- -y", nil
	case "nixpacks":
		return "curl -fsSL https://nixpacks.com/install.sh | bash -s -- -y", nil
	case "pack":
		packArch := "linux"
		if runtime.GOARCH == "arm64" {
			packArch = "linux-arm64"
		}
		return fmt.Sprintf(`set -eu; TAG="$(curl -fsSLI "https://github.com/buildpacks/pack/releases/latest" | awk 'tolower($1)=="location:"{print $2}' | tr -d '\r\n')"; TAG="${TAG##*/}"; curl -fsSL "https://github.com/buildpacks/pack/releases/download/${TAG}/pack-${TAG}-%s.tgz" | tar -C /usr/local/bin --no-same-owner -xz pack`, packArch), nil
	default:
		return "", fmt.Errorf("unsupported builder %q (allowed: railpack, nixpacks, pack)", name)
	}
}

func lookupBuilderBin(bin string) (string, bool) {
	if p, err := exec.LookPath(bin); err == nil {
		return p, true
	}
	for _, dir := range []string{"/usr/local/bin", "/usr/bin"} {
		p := filepath.Join(dir, bin)
		if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

// ResolveAvailableAuto falls back to another installed CLI builder when auto-detection
// selects a builder binary that is missing on the host.
func ResolveAvailableAuto(preferred string) (chosen string, note string) {
	cliByEngine := map[string]string{
		"railpack":   "railpack",
		"nixpacks":   "nixpacks",
		"buildpacks": "pack",
	}
	bin, ok := cliByEngine[preferred]
	if !ok {
		return preferred, ""
	}
	if _, found := lookupBuilderBin(bin); found {
		return preferred, ""
	}
	for _, cand := range []string{"railpack", "nixpacks", "buildpacks"} {
		if cand == preferred {
			continue
		}
		if _, found := lookupBuilderBin(cliByEngine[cand]); found {
			return cand, fmt.Sprintf("%s CLI not installed; falling back to %s", preferred, cand)
		}
	}
	return preferred, ""
}

func Lookup(engine string) (Builder, error) {
	switch engine {
	case "dockerfile":
		return &Dockerfile{}, nil
	case "railpack":
		return &Railpack{}, nil
	case "nixpacks":
		return &Nixpacks{}, nil
	case "buildpacks", "pack":
		return &Pack{}, nil
	case "static":
		return &Static{}, nil
	default:
		return nil, fmt.Errorf("unsupported build engine %q", engine)
	}
}

func WrapEmit(emit jobs.Emit) LogFunc {
	return func(stage, stream, line string) {
		if emit == nil {
			return
		}
		if stage != "" {
			emit(stream, fmt.Sprintf("[stage:%s] %s", stage, line))
			return
		}
		emit(stream, line)
	}
}

var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".next": true,
	"dist": true, "target": true, "__pycache__": true, ".venv": true,
}

var markers = []struct{ file, runtime string }{
	{"railpack.json", "railpack"}, {"railpack.toml", "railpack"},
	{"package.json", "node"}, {"go.mod", "go"},
	{"requirements.txt", "python"}, {"pyproject.toml", "python"},
	{"composer.json", "php"}, {"Cargo.toml", "rust"},
	{"Gemfile", "ruby"}, {"pom.xml", "java"},
	{"build.gradle", "java"}, {"mix.exs", "elixir"},
}

func Detect(repoDir, contextDir string, log LogFunc) (Detection, error) {
	root := repoDir
	if contextDir != "" && contextDir != "." {
		cand, err := ContainPath(repoDir, contextDir)
		if err != nil {
			return Detection{}, fmt.Errorf("invalid build context: %w", err)
		}
		if info, err := os.Lstat(cand); err == nil && info.IsDir() {
			root = cand
		} else {
			return Detection{}, fmt.Errorf("invalid build context directory: %q", contextDir)
		}
	}
	if res, ok := detectDir(repoDir, root); ok {
		logDetect(res, log)
		return res, nil
	}
	type cand struct {
		depth int
		rel   string
		res   Detection
	}
	var cands []cand
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() || p == root {
			return nil
		}
		if skipDirs[d.Name()] {
			return filepath.SkipDir
		}
		rel, err := filepath.Rel(repoDir, p)
		if err != nil {
			return nil
		}
		depth := strings.Count(filepath.ToSlash(rel), "/") + 1
		if depth > 4 {
			return filepath.SkipDir
		}
		if res, ok := detectDir(repoDir, p); ok {
			cands = append(cands, cand{depth: depth, rel: rel, res: res})
		}
		return nil
	})
	if len(cands) > 0 {
		sort.Slice(cands, func(i, j int) bool {
			if cands[i].depth != cands[j].depth {
				return cands[i].depth < cands[j].depth
			}
			return cands[i].rel < cands[j].rel
		})
		res := cands[0].res
		res.Reasons = append(res.Reasons, "auto-located monorepo app dir: "+res.RootDir)
		logDetect(res, log)
		return res, nil
	}
	res := Detection{Engine: "railpack", RootDir: relOrDot(repoDir, root), Reasons: []string{"defaulting to railpack"}}
	logDetect(res, log)
	return res, nil
}

func detectDir(repoDir, dir string) (Detection, bool) {
	relRoot := relOrDot(repoDir, dir)
	for _, name := range []string{
		"Dockerfile", "dockerfile", "Containerfile",
		"docker/Dockerfile", "docker/dockerfile", "docker/Containerfile",
	} {
		p := filepath.Join(dir, name)
		if info, err := os.Lstat(p); err == nil && info.Mode().IsRegular() {
			rel, _ := filepath.Rel(repoDir, p)
			return Detection{Engine: "dockerfile", Runtime: "docker", RootDir: relRoot, Dockerfile: filepath.ToSlash(rel), Reasons: []string{"found " + name}}, true
		}
	}
	if info, err := os.Lstat(filepath.Join(dir, "nixpacks.toml")); err == nil && info.Mode().IsRegular() {
		return Detection{Engine: "nixpacks", Runtime: "nixpacks", RootDir: relRoot, Reasons: []string{"found nixpacks.toml"}}, true
	}
	for _, m := range markers {
		if info, err := os.Lstat(filepath.Join(dir, m.file)); err == nil && info.Mode().IsRegular() {
			return Detection{Engine: "railpack", Runtime: m.runtime, RootDir: relRoot, Reasons: []string{"found " + m.file}}, true
		}
	}
	for _, sub := range []string{"", "dist", "build", "out", "public"} {
		if info, err := os.Lstat(filepath.Join(dir, sub, "index.html")); err == nil && info.Mode().IsRegular() {
			pub := sub
			if pub == "" {
				pub = "."
			}
			return Detection{Engine: "static", Runtime: "static", RootDir: relRoot, PublishDir: pub, Ports: []int{8080}, Reasons: []string{"found index.html"}}, true
		}
	}
	return Detection{}, false
}

func relOrDot(base, target string) string {
	rel, err := filepath.Rel(base, target)
	if err != nil || rel == "" {
		return "."
	}
	return filepath.ToSlash(rel)
}

func logDetect(r Detection, log LogFunc) {
	if log != nil {
		log("detect", "stdout", "engine="+r.Engine+" runtime="+r.Runtime+" root_dir="+r.RootDir)
	}
}

func runCmd(ctx context.Context, dir string, env []string, bin string, args []string, stage string, log LogFunc) error {
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process != nil {
			return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		return os.ErrProcessDone
	}
	if dir != "" {
		cmd.Dir = dir
	}
	if len(env) > 0 {
		cmd.Env = EnsureWritableBuildEnv(env)
	} else {
		cmd.Env = MinimalHostEnv()
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	var scanMu sync.Mutex
	var scanErr error
	scan := func(stream string, sc *bufio.Scanner) {
		defer wg.Done()
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		for sc.Scan() {
			if log != nil {
				log(stage, stream, sc.Text())
			}
		}
		if err := sc.Err(); err != nil {
			scanMu.Lock()
			if scanErr == nil {
				scanErr = err
			}
			scanMu.Unlock()
		}
	}
	wg.Add(2)
	go scan("stdout", bufio.NewScanner(stdout))
	go scan("stderr", bufio.NewScanner(stderr))
	wg.Wait()
	if err := cmd.Wait(); err != nil {
		return err
	}
	return scanErr
}
