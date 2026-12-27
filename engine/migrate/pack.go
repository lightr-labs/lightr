package migrate

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"

	"engine/core"
)

var (
	ErrAlreadyInitialized = errors.New("destination server is already initialized; migration is permitted only on a fresh instance")
	ErrPreflightFailed    = errors.New("migration preflight failed")
)

const MaxBundleBytes int64 = 16 << 30

// Meta describes a verified full-instance migration bundle.
type Meta struct {
	Version    string            `json:"version"`
	Arch       string            `json:"arch"`
	GoVersion  string            `json:"go_version"`
	ExportedAt string            `json:"exported_at"`
	Domains    []string          `json:"domains,omitempty"`
	Checksums  map[string]string `json:"checksums"`
	TotalBytes int64             `json:"total_bytes"`
}

// CheckFresh enforces the strict fresh-destination invariant with zero users and zero workloads.
func CheckFresh(ctx context.Context, db *core.DB) error {
	if db == nil {
		return errors.New("database handle unavailable")
	}
	uCnt, err := db.CountUsers(ctx)
	if err != nil {
		return err
	}
	if uCnt > 0 {
		return ErrAlreadyInitialized
	}
	svcs, err := db.ListServices(ctx, "", "")
	if err != nil {
		return err
	}
	if len(svcs) > 0 {
		return ErrAlreadyInitialized
	}
	return nil
}

// Preflight validates fresh destination state, architecture compatibility, and disk safety margin.
func Preflight(destFresh bool, destArch, srcArch string, freeBytes, bundleBytes int64) error {
	if !destFresh {
		return ErrAlreadyInitialized
	}
	if srcArch != "" && destArch != "" && !strings.EqualFold(srcArch, destArch) {
		return fmt.Errorf("%w: architecture mismatch (%s vs %s)", ErrPreflightFailed, srcArch, destArch)
	}
	required := bundleBytes*2 + (1 << 30)
	if freeBytes > 0 && freeBytes < required {
		return fmt.Errorf("%w: insufficient free disk space (have %d, need %d)", ErrPreflightFailed, freeBytes, required)
	}
	return nil
}

// ExportBundle captures a consistent relational snapshot, encryption key, config, mounts, volumes,
// and custom certificates into a checksum-verified compressed archive.
func ExportBundle(ctx context.Context, db *core.DB, dataDir, keyPath, cfgPath, outPath, version string) (Meta, error) {
	meta := Meta{
		Version:    version,
		Arch:       runtime.GOARCH,
		GoVersion:  runtime.Version(),
		ExportedAt: core.NowUTC(),
		Checksums:  map[string]string{},
	}
	if db != nil {
		if err := db.Checkpoint(ctx); err != nil {
			return meta, err
		}
		if doms, err := db.ListDomains(ctx, ""); err == nil {
			for _, d := range doms {
				meta.Domains = append(meta.Domains, d.Hostname)
			}
		}
	}
	tmpDir, err := os.MkdirTemp("", "mig-exp-*")
	if err != nil {
		return meta, err
	}
	defer os.RemoveAll(tmpDir)

	snapDB := filepath.Join(tmpDir, "state")
	if db != nil {
		if _, err := db.SQL().ExecContext(ctx, "VACUUM INTO ?", snapDB); err != nil {
			return meta, fmt.Errorf("snapshot database: %w", err)
		}
	}

	outFile, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return meta, err
	}
	gz := gzip.NewWriter(outFile)
	tw := tar.NewWriter(gz)

	addFile := func(arcName, srcPath string, mode int64) error {
		f, err := os.OpenFile(srcPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return err
		}
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		sum := hex.EncodeToString(h.Sum(nil))
		meta.Checksums[arcName] = sum
		meta.TotalBytes += fi.Size()
		if err := tw.WriteHeader(&tar.Header{Name: arcName, Typeflag: tar.TypeReg, Size: fi.Size(), Mode: mode, ModTime: fi.ModTime()}); err != nil {
			return err
		}
		_, err = io.Copy(tw, io.LimitReader(f, fi.Size()))
		return err
	}

	if db != nil {
		if err := addFile("state", snapDB, 0o600); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			_ = outFile.Close()
			return meta, err
		}
	}
	if keyPath != "" {
		if _, err := os.Stat(keyPath); err == nil {
			if err := addFile("key", keyPath, 0o600); err != nil {
				_ = tw.Close()
				_ = gz.Close()
				_ = outFile.Close()
				return meta, err
			}
		}
	}
	if cfgPath != "" {
		if _, err := os.Stat(cfgPath); err == nil {
			if err := addFile("config", cfgPath, 0o600); err != nil {
				_ = tw.Close()
				_ = gz.Close()
				_ = outFile.Close()
				return meta, err
			}
		}
	}
	if dataDir != "" {
		for _, sub := range []string{"mounts", "volumes", "certs"} {
			root := filepath.Join(dataDir, sub)
			if _, err := os.Stat(root); err != nil {
				continue
			}
			err := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() {
					return nil
				}
				if d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				rel, rErr := filepath.Rel(dataDir, p)
				if rErr != nil {
					return nil
				}
				return addFile(filepath.ToSlash(rel), p, 0o600)
			})
			if err != nil {
				_ = tw.Close()
				_ = gz.Close()
				_ = outFile.Close()
				return meta, err
			}
		}
	}
	metaBytes, err := json.Marshal(meta)
	if err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = outFile.Close()
		return meta, err
	}
	if err := tw.WriteHeader(&tar.Header{Name: "meta", Typeflag: tar.TypeReg, Size: int64(len(metaBytes)), Mode: 0o600}); err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = outFile.Close()
		return meta, err
	}
	if _, err := tw.Write(metaBytes); err != nil {
		_ = tw.Close()
		_ = gz.Close()
		_ = outFile.Close()
		return meta, err
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = outFile.Close()
		return meta, err
	}
	if err := gz.Close(); err != nil {
		_ = outFile.Close()
		return meta, err
	}
	return meta, outFile.Close()
}

// RestoreBundle verifies every entry checksum into a staging area before atomically placing files.
func RestoreBundle(bundlePath, dataDir, dbPath, keyPath, cfgPath string) (Meta, error) {
	in, err := os.Open(bundlePath)
	if err != nil {
		return Meta{}, err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return Meta{}, err
	}
	defer gz.Close()

	stage, err := os.MkdirTemp("", "mig-rst-*")
	if err != nil {
		return Meta{}, err
	}
	defer os.RemoveAll(stage)

	tr := tar.NewReader(io.LimitReader(gz, MaxBundleBytes+1))
	gotSums := map[string]string{}
	var meta Meta
	var total int64

	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return Meta{}, err
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return Meta{}, errors.New("disallowed link entry in migration bundle")
		}
		clean := filepath.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if clean == "." || strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") || strings.ContainsRune(clean, '\x00') {
			return Meta{}, errors.New("unsafe entry in migration bundle")
		}
		if hdr.Size < 0 || hdr.Size > MaxBundleBytes-total {
			return Meta{}, errors.New("migration bundle exceeds allowed size")
		}
		if clean == "meta" {
			b, err := io.ReadAll(io.LimitReader(tr, 4<<20))
			if err != nil {
				return Meta{}, err
			}
			if err := json.Unmarshal(b, &meta); err != nil {
				return Meta{}, err
			}
			total += int64(len(b))
			continue
		}
		dst := filepath.Join(stage, clean)
		if !strings.HasPrefix(dst, stage+string(os.PathSeparator)) {
			return Meta{}, errors.New("staged entry escaped sandbox")
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return Meta{}, err
		}
		f, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
		if err != nil {
			return Meta{}, err
		}
		h := sha256.New()
		n, cErr := io.Copy(io.MultiWriter(f, h), io.LimitReader(tr, hdr.Size+1))
		_ = f.Close()
		if cErr != nil || n != hdr.Size {
			return Meta{}, errors.New("failed extracting migration entry")
		}
		total += n
		gotSums[clean] = hex.EncodeToString(h.Sum(nil))
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(gz, 1<<20)); err != nil {
		return Meta{}, fmt.Errorf("bundle stream integrity check failed: %w", err)
	}
	if err := gz.Close(); err != nil {
		return Meta{}, fmt.Errorf("bundle stream close failed: %w", err)
	}

	if len(meta.Checksums) == 0 {
		return Meta{}, errors.New("migration bundle missing checksum manifest")
	}
	for name, want := range meta.Checksums {
		if got, ok := gotSums[name]; !ok || !strings.EqualFold(got, want) {
			return Meta{}, fmt.Errorf("checksum verification failed for %s", name)
		}
	}

	moveStrict := func(src, dst string, mode os.FileMode) error {
		if dst == "" {
			return nil
		}
		if _, err := os.Stat(src); err != nil {
			return nil
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		inF, err := os.Open(src)
		if err != nil {
			return err
		}
		defer inF.Close()
		tmp, err := os.CreateTemp(filepath.Dir(dst), ".mig-*")
		if err != nil {
			return err
		}
		tp := tmp.Name()
		if _, err := io.Copy(tmp, inF); err != nil {
			_ = tmp.Close()
			_ = os.Remove(tp)
			return err
		}
		_ = tmp.Chmod(mode)
		_ = tmp.Sync()
		_ = tmp.Close()
		if err := os.Rename(tp, dst); err != nil {
			_ = os.Remove(tp)
			return err
		}
		return nil
	}

	if err := moveStrict(filepath.Join(stage, "key"), keyPath, 0o600); err != nil {
		return Meta{}, err
	}
	if err := moveStrict(filepath.Join(stage, "config"), cfgPath, 0o600); err != nil {
		return Meta{}, err
	}
	if err := moveStrict(filepath.Join(stage, "state"), dbPath, 0o600); err != nil {
		return Meta{}, err
	}
	if dataDir != "" {
		for name := range meta.Checksums {
			if name == "state" || name == "key" || name == "config" {
				continue
			}
			src := filepath.Join(stage, name)
			dst := filepath.Join(dataDir, name)
			if err := moveStrict(src, dst, 0o600); err != nil {
				return Meta{}, err
			}
		}
	}
	return meta, nil
}
