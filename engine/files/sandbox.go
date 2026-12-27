package files

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const MaxFileReadBytes = int64(16 << 20) // 16 MiB cap for sandbox file reads

var ErrTraversal = errors.New("path traversal denied: path escapes sandbox")

type Sandbox struct {
	MountsDir  string
	VolumesDir string
}

func NewSandbox(mountsDir, volumesDir string) (*Sandbox, error) {
	if err := os.MkdirAll(mountsDir, 0o700); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(volumesDir, 0o700); err != nil {
		return nil, err
	}
	am, err := filepath.Abs(mountsDir)
	if err != nil {
		return nil, err
	}
	av, err := filepath.Abs(volumesDir)
	if err != nil {
		return nil, err
	}
	return &Sandbox{MountsDir: am, VolumesDir: av}, nil
}

func (s *Sandbox) Resolve(root, rel string) (string, error) {
	var base string
	switch root {
	case "mounts":
		base = s.MountsDir
	case "volumes":
		base = s.VolumesDir
	default:
		return "", fmt.Errorf("invalid root %q", root)
	}
	if strings.ContainsRune(rel, '\x00') || strings.Contains(rel, "../") || strings.Contains(rel, "..\\") {
		return "", ErrTraversal
	}
	rawClean := filepath.Clean(rel)
	if rawClean == ".." || strings.HasPrefix(rawClean, ".."+string(os.PathSeparator)) {
		return "", ErrTraversal
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		realBase = filepath.Clean(base)
	}
	cand := filepath.Join(realBase, filepath.Clean("/"+strings.ReplaceAll(rel, "\\", "/")))
	if cand != realBase && !strings.HasPrefix(cand, realBase+string(os.PathSeparator)) {
		return "", ErrTraversal
	}
	probe := cand
	var suffix []string
	for {
		if resolved, err := filepath.EvalSymlinks(probe); err == nil {
			final := resolved
			for i := len(suffix) - 1; i >= 0; i-- {
				final = filepath.Join(final, suffix[i])
			}
			if final != realBase && !strings.HasPrefix(final, realBase+string(os.PathSeparator)) {
				return "", ErrTraversal
			}
			return final, nil
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			break
		}
		suffix = append(suffix, filepath.Base(probe))
		probe = parent
	}
	return cand, nil
}

type Entry struct {
	Name  string `json:"name"`
	Path  string `json:"path"`
	IsDir bool   `json:"is_dir"`
	Size  int64  `json:"size"`
	Mode  string `json:"mode"`
}

func (s *Sandbox) List(root, rel string) ([]Entry, error) {
	full, err := s.Resolve(root, rel)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(full)
	if err != nil {
		return nil, err
	}
	out := make([]Entry, 0, len(items))
	for _, de := range items {
		info, err := de.Info()
		if err != nil {
			continue
		}
		out = append(out, Entry{Name: de.Name(), Path: filepath.ToSlash(filepath.Join(strings.TrimPrefix(rel, "/"), de.Name())), IsDir: de.IsDir(), Size: info.Size(), Mode: fmt.Sprintf("%04o", info.Mode().Perm())})
	}
	return out, nil
}

func (s *Sandbox) Read(root, rel string) (string, error) {
	full, err := s.Resolve(root, rel)
	if err != nil {
		return "", err
	}
	f, err := os.OpenFile(full, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() {
		return "", errors.New("refusing to read non-regular file")
	}
	if fi.Size() > MaxFileReadBytes {
		return "", fmt.Errorf("file exceeds max read size (%d bytes)", MaxFileReadBytes)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxFileReadBytes+1))
	if err != nil {
		return "", err
	}
	if int64(len(b)) > MaxFileReadBytes {
		return "", fmt.Errorf("file exceeds max read size (%d bytes)", MaxFileReadBytes)
	}
	return string(b), nil
}

func (s *Sandbox) Write(root, rel, content, modeStr string) error {
	full, err := s.Resolve(root, rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	m := parseMode(modeStr, 0o644)
	f, err := os.OpenFile(full, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, m)
	if err != nil {
		return err
	}
	if _, err := f.WriteString(content); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Chmod(m); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func (s *Sandbox) Contain(hostPath string) (string, error) {
	if strings.ContainsRune(hostPath, '\x00') || strings.ContainsRune(hostPath, ':') {
		return "", ErrTraversal
	}
	absPath, err := filepath.Abs(strings.TrimSpace(hostPath))
	if err != nil {
		return "", err
	}
	probe := absPath
	var suffix []string
	var resolved string
	for {
		if r, err := filepath.EvalSymlinks(probe); err == nil {
			resolved = r
			for i := len(suffix) - 1; i >= 0; i-- {
				resolved = filepath.Join(resolved, suffix[i])
			}
			break
		}
		parent := filepath.Dir(probe)
		if parent == probe {
			return "", ErrTraversal
		}
		suffix = append(suffix, filepath.Base(probe))
		probe = parent
	}
	for _, base := range []string{s.MountsDir, s.VolumesDir} {
		realBase, err := filepath.EvalSymlinks(base)
		if err != nil {
			realBase = filepath.Clean(base)
		}
		if resolved == realBase || strings.HasPrefix(resolved, realBase+string(os.PathSeparator)) {
			return resolved, nil
		}
	}
	return "", ErrTraversal
}

func (s *Sandbox) Delete(root, rel string) error {
	trimmed := strings.Trim(strings.ReplaceAll(rel, "\\", "/"), "/ ")
	if trimmed == "" || filepath.Clean(trimmed) == "." || trimmed == "." {
		return errors.New("refusing to delete root")
	}
	full, err := s.Resolve(root, rel)
	if err != nil {
		return err
	}
	var base string
	if root == "mounts" {
		base = s.MountsDir
	} else {
		base = s.VolumesDir
	}
	realBase, err := filepath.EvalSymlinks(base)
	if err != nil {
		realBase = filepath.Clean(base)
	}
	if full == realBase {
		return errors.New("refusing to delete root")
	}
	return os.RemoveAll(full)
}

func (s *Sandbox) Chmod(root, rel, modeStr string) error {
	full, err := s.Resolve(root, rel)
	if err != nil {
		return err
	}
	m, err := SafeMode(modeStr)
	if err != nil {
		return err
	}
	fi, err := os.Lstat(full)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return ErrTraversal
	}
	return os.Chmod(full, m)
}

// SafeMode parses an octal permission string strictly restricted to standard 0o777 bits.
func SafeMode(raw string) (fs.FileMode, error) {
	v, err := strconv.ParseUint(strings.TrimSpace(raw), 8, 32)
	if err != nil {
		return 0, fmt.Errorf("invalid file mode %q", raw)
	}
	if v&^0o777 != 0 {
		return 0, fmt.Errorf("disallowed special permission bits in mode %q", raw)
	}
	return fs.FileMode(v), nil
}

// FormatMode formats a masked permission mode as a 4-digit octal string.
func FormatMode(m fs.FileMode) string {
	return fmt.Sprintf("%04o", m&0o777)
}

func parseMode(raw string, fallback fs.FileMode) fs.FileMode {
	if m, err := SafeMode(raw); err == nil {
		return m
	}
	return fallback & 0o777
}
