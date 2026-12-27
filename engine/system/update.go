package system

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"debug/elf"
	"debug/macho"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"engine/core"
	"engine/crypto"
)

const (
	MaxUpdateBytes         = 200 << 20 // 200 MiB
	LatestProductionURL    = "https://github.com/lightr-labs/lightr/releases/latest"
	LatestProductionAPIURL = "https://api.github.com/repos/lightr-labs/lightr/releases/latest"
)

var (
	stableTagRe = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+$`)
	stableVerRe = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)
)

// ValidateProductionTag ensures a resolved release tag strictly matches vMAJOR.MINOR.PATCH with no pre-release suffix.
func ValidateProductionTag(tag string) error {
	t := strings.TrimSpace(tag)
	if !stableTagRe.MatchString(t) {
		return fmt.Errorf("non-production release tag rejected: %q", t)
	}
	return nil
}

// ValidateProductionVersion ensures a release version strictly matches MAJOR.MINOR.PATCH (optional leading v) with no pre-release suffix.
func ValidateProductionVersion(ver string) error {
	v := strings.TrimSpace(ver)
	if !stableVerRe.MatchString(v) {
		return fmt.Errorf("non-production release version rejected: %q", v)
	}
	return nil
}

// ResolveLatestProductionTag queries strictly a /releases/latest endpoint and verifies the returned tag is a stable light release.
func ResolveLatestProductionTag(ctx context.Context, apiURL string, rt http.RoundTripper, allowLoopback bool) (string, error) {
	if strings.TrimSpace(apiURL) == "" {
		apiURL = LatestProductionAPIURL
	}
	u, err := url.Parse(strings.TrimSpace(apiURL))
	if err != nil || u.Host == "" {
		return "", errors.New("invalid latest release endpoint")
	}
	if !strings.EqualFold(u.Scheme, "https") && !(allowLoopback && strings.EqualFold(u.Scheme, "http")) {
		return "", errors.New("latest release endpoint must use https://")
	}
	if !strings.HasSuffix(strings.TrimRight(u.Path, "/"), "/releases/latest") {
		return "", errors.New("production release resolution must query /releases/latest only")
	}
	if err := crypto.CheckURL(ctx, apiURL, allowLoopback); err != nil {
		return "", fmt.Errorf("latest release endpoint blocked: %w", err)
	}
	if rt == nil {
		rt = crypto.SafeTransport(allowLoopback)
	}
	cli := &http.Client{
		Transport: rt,
		Timeout:   20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, apiURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := cli.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return "", fmt.Errorf("latest release lookup HTTP %d", resp.StatusCode)
	}
	var payload struct {
		TagName    string `json:"tag_name"`
		Prerelease bool   `json:"prerelease"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&payload); err != nil {
		return "", errors.New("invalid latest release payload")
	}
	if payload.Prerelease {
		return "", errors.New("pre-release payload rejected for production install")
	}
	if err := ValidateProductionTag(payload.TagName); err != nil {
		return "", err
	}
	return strings.TrimSpace(payload.TagName), nil
}

// UpdateOptions configures hardened signed binary self-update verification.
type UpdateOptions struct {
	URL            string
	Channel        string
	Version        string
	CurrentVersion string
	ExpectedSHA    string
	Signature      string // Base64 or hex detached Ed25519 signature over the raw binary bytes
	PublicKey      ed25519.PublicKey
	AllowedOrigins []string
	TargetPath     string
	Restart        bool
	Transport      http.RoundTripper
	AllowLoopback  bool
}

// ReleasePublicKeyHex holds the pinned Ed25519 release verification key (empty = fail closed unless configured).
var ReleasePublicKeyHex = ""

// AllowedUpdateOrigins pins permitted release download origins (empty = fail closed unless configured).
var AllowedUpdateOrigins = []string{}

func parseSemver(v string) ([3]int, bool) {
	s := strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	parts := strings.Split(s, ".")
	if len(parts) < 2 || len(parts) > 3 {
		return [3]int{}, false
	}
	var out [3]int
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return [3]int{}, false
		}
		out[i] = n
	}
	return out, true
}

// CompareVersions compares two numeric semantic versions returning negative, zero, or positive.
func CompareVersions(a, b string) (int, bool) {
	va, ok1 := parseSemver(a)
	vb, ok2 := parseSemver(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	for i := 0; i < 3; i++ {
		if va[i] < vb[i] {
			return -1, true
		}
		if va[i] > vb[i] {
			return 1, true
		}
	}
	return 0, true
}

// UpdateState describes the current manual-only binary update posture.
type UpdateState struct {
	CurrentVersion     string `json:"current_version"`
	ManualOnly         bool   `json:"manual_only"`
	AutoUpdateDisabled bool   `json:"auto_update_disabled"`
	RollbackAvailable  bool   `json:"rollback_available"`
	SignedKeyReady     bool   `json:"signed_key_ready"`
}

// InspectUpdate reports manual update status without performing network requests.
func InspectUpdate(targetPath, currentVersion string) UpdateState {
	if targetPath == "" {
		targetPath = "/usr/local/bin/lightr"
	}
	_, err := os.Stat(targetPath + ".prev")
	return UpdateState{
		CurrentVersion:     currentVersion,
		ManualOnly:         true,
		AutoUpdateDisabled: true,
		RollbackAvailable:  err == nil,
		SignedKeyReady:     len(strings.TrimSpace(ReleasePublicKeyHex)) == ed25519.PublicKeySize*2,
	}
}

// Rollback atomically restores the previously retained binary copy.
func Rollback(targetPath string, restart bool) error {
	if targetPath == "" {
		targetPath = "/usr/local/bin/lightr"
	}
	prevPath := targetPath + ".prev"
	info, err := os.Stat(prevPath)
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("no previous binary available for rollback")
	}
	src, err := os.Open(prevPath)
	if err != nil {
		return err
	}
	defer src.Close()
	tmp, err := os.CreateTemp(filepath.Dir(targetPath), ".lightr-rb-*")
	if err != nil {
		return err
	}
	tp := tmp.Name()
	defer func() { _ = os.Remove(tp) }()
	if _, err := io.Copy(tmp, src); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tp, targetPath); err != nil {
		return err
	}
	if restart {
		go func() {
			time.Sleep(500 * time.Millisecond)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
	}
	return nil
}

func isDowngrade(current, next string) bool {
	if current == "" || next == "" {
		return false
	}
	c, ok1 := parseSemver(current)
	n, ok2 := parseSemver(next)
	if !ok1 || !ok2 {
		return false
	}
	for i := 0; i < 3; i++ {
		if n[i] < c[i] {
			return true
		}
		if n[i] > c[i] {
			return false
		}
	}
	return false
}

func decodeSig(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil, errors.New("detached ed25519 signature is required")
	}
	if len(s) == ed25519.SignatureSize*2 {
		if b, err := hex.DecodeString(s); err == nil {
			return b, nil
		}
	}
	b, err := base64.StdEncoding.DecodeString(s)
	if err != nil || len(b) != ed25519.SignatureSize {
		return nil, errors.New("invalid ed25519 signature encoding")
	}
	return b, nil
}

func validateExecArch(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	hdr := make([]byte, 4)
	if _, err := io.ReadFull(f, hdr); err != nil {
		return errors.New("downloaded file too short to be executable")
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return err
	}
	switch {
	case hdr[0] == 0x7f && hdr[1] == 'E' && hdr[2] == 'L' && hdr[3] == 'F':
		ef, err := elf.NewFile(f)
		if err != nil {
			return errors.New("invalid ELF executable")
		}
		if runtime.GOOS == "linux" {
			switch runtime.GOARCH {
			case "amd64":
				if ef.Machine != elf.EM_X86_64 {
					return fmt.Errorf("ELF architecture mismatch: got %v want amd64", ef.Machine)
				}
			case "arm64":
				if ef.Machine != elf.EM_AARCH64 {
					return fmt.Errorf("ELF architecture mismatch: got %v want arm64", ef.Machine)
				}
			}
		}
		return nil
	case binary.LittleEndian.Uint32(hdr) == macho.Magic64 || binary.BigEndian.Uint32(hdr) == macho.Magic64:
		mf, err := macho.NewFile(f)
		if err != nil {
			return errors.New("invalid Mach-O executable")
		}
		if runtime.GOOS == "darwin" {
			switch runtime.GOARCH {
			case "amd64":
				if mf.Cpu != macho.CpuAmd64 {
					return fmt.Errorf("Mach-O architecture mismatch: got %v want amd64", mf.Cpu)
				}
			case "arm64":
				if mf.Cpu != macho.CpuArm64 {
					return fmt.Errorf("Mach-O architecture mismatch: got %v want arm64", mf.Cpu)
				}
			}
		}
		return nil
	default:
		return errors.New("downloaded file is not a valid executable")
	}
}

// Update downloads, verifies SHA-256 + detached Ed25519 signature + architecture + version,
// and atomically swaps the running binary.
func Update(ctx context.Context, rawURL, expectedSHA, targetPath string, restart bool) error {
	var pub ed25519.PublicKey
	if ReleasePublicKeyHex != "" {
		b, err := hex.DecodeString(strings.TrimSpace(ReleasePublicKeyHex))
		if err != nil || len(b) != ed25519.PublicKeySize {
			return errors.New("invalid pinned release public key")
		}
		pub = ed25519.PublicKey(b)
	}
	return UpdateWithOptions(ctx, UpdateOptions{
		URL:            rawURL,
		ExpectedSHA:    expectedSHA,
		PublicKey:      pub,
		AllowedOrigins: AllowedUpdateOrigins,
		TargetPath:     targetPath,
		Restart:        restart,
	})
}

func UpdateWithOptions(ctx context.Context, opts UpdateOptions) error {
	if len(opts.PublicKey) != ed25519.PublicKeySize {
		return errors.New("signed updates disabled: pinned ed25519 release public key not configured")
	}
	sig, err := decodeSig(opts.Signature)
	if err != nil {
		return err
	}
	exp := strings.ToLower(strings.TrimSpace(opts.ExpectedSHA))
	if len(exp) != 64 {
		return errors.New("sha256 must be 64-char hex")
	}
	if opts.Channel != "" && strings.ToLower(strings.TrimSpace(opts.Channel)) != ChannelLight {
		return fmt.Errorf("non-production release channel rejected: %q", opts.Channel)
	}
	if opts.Version != "" {
		if err := ValidateProductionVersion(opts.Version); err != nil {
			return err
		}
	}
	if opts.CurrentVersion != "" && opts.Version != "" && isDowngrade(opts.CurrentVersion, opts.Version) {
		return fmt.Errorf("version downgrade rejected: %s -> %s", opts.CurrentVersion, opts.Version)
	}
	u, err := url.Parse(strings.TrimSpace(opts.URL))
	if err != nil || u.Host == "" {
		return errors.New("invalid update URL")
	}
	if !strings.EqualFold(u.Scheme, "https") && !(opts.AllowLoopback && strings.EqualFold(u.Scheme, "http")) {
		return errors.New("update URL must use https://")
	}
	if len(opts.AllowedOrigins) == 0 {
		return errors.New("update rejected: no pinned release origins configured")
	}
	origin := strings.ToLower(u.Scheme + "://" + u.Host)
	originAllowed := false
	for _, ao := range opts.AllowedOrigins {
		if strings.EqualFold(strings.TrimRight(strings.TrimSpace(ao), "/"), origin) {
			originAllowed = true
			break
		}
	}
	if !originAllowed {
		return fmt.Errorf("update origin %q is not in pinned release origins", origin)
	}
	if err := crypto.CheckURL(ctx, opts.URL, opts.AllowLoopback); err != nil {
		return fmt.Errorf("update URL blocked: %w", err)
	}
	targetPath := opts.TargetPath
	if targetPath == "" {
		targetPath = "/usr/local/bin/lightr"
	}
	rt := opts.Transport
	if rt == nil {
		rt = crypto.SafeTransport(opts.AllowLoopback)
	}
	client := &http.Client{
		Transport: rt,
		Timeout:   2 * time.Minute,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.URL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		return fmt.Errorf("download HTTP %d", resp.StatusCode)
	}
	tmp, err := os.CreateTemp(filepath.Dir(targetPath), ".lightr-upd-*")
	if err != nil {
		return err
	}
	tp := tmp.Name()
	defer func() { _ = os.Remove(tp) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), io.LimitReader(resp.Body, MaxUpdateBytes+1))
	if err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if n > MaxUpdateBytes {
		return fmt.Errorf("update download exceeds max size (%d bytes)", MaxUpdateBytes)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != exp {
		return fmt.Errorf("sha256 mismatch: got %s want %s", got, exp)
	}
	data, err := os.ReadFile(tp)
	if err != nil {
		return err
	}
	if !ed25519.Verify(opts.PublicKey, data, sig) {
		return errors.New("ed25519 signature verification failed")
	}
	if err := validateExecArch(tp); err != nil {
		return err
	}
	if err := os.Chmod(tp, 0o755); err != nil {
		return err
	}
	if prev, err := os.Open(targetPath); err == nil {
		prevTmp, pErr := os.CreateTemp(filepath.Dir(targetPath), ".lightr-prev-*")
		if pErr == nil {
			_, cErr := io.Copy(prevTmp, prev)
			_ = prevTmp.Chmod(0o755)
			pName := prevTmp.Name()
			_ = prevTmp.Close()
			if cErr == nil {
				_ = os.Rename(pName, targetPath+".prev")
			} else {
				_ = os.Remove(pName)
			}
		}
		_ = prev.Close()
	}
	if err := os.Rename(tp, targetPath); err != nil {
		return err
	}
	if opts.Restart {
		go func() {
			time.Sleep(500 * time.Millisecond)
			_ = syscall.Kill(os.Getpid(), syscall.SIGTERM)
		}()
	}
	return nil
}

func Export(ctx context.Context, db *core.DB) (map[string]any, error) {
	settings, _ := db.ListPublicSettings(ctx)
	providers, _ := db.ListProviders(ctx, "")
	projects, _ := db.ListProjects(ctx)
	services, _ := db.ListServices(ctx, "", "")
	domains, _ := db.ListDomains(ctx, "")
	rules, _ := db.ListRules(ctx, "")
	mounts, _ := db.ListMounts(ctx, "")
	schedules, _ := db.ListSchedules(ctx, "", "")
	return map[string]any{
		"exported_at": core.NowUTC(), "settings": settings, "providers": providers,
		"projects": projects, "services": services, "domains": domains,
		"rules": rules, "mounts": mounts, "schedules": schedules,
	}, nil
}
