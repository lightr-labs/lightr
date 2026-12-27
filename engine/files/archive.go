package files

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

const (
	MaxArchiveFiles = 10000
	MaxArchiveBytes = int64(512 << 20) // 512 MiB extracted cap
)

// StreamTarGz writes the directory (or single file) at dir into w as a gzip-compressed tar archive.
func StreamTarGz(dir string, w io.Writer) error {
	cleanDir := filepath.Clean(dir)
	info, err := os.Lstat(cleanDir)
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%w: refusing to archive symlink root", ErrTraversal)
	}
	gz := gzip.NewWriter(w)
	tw := tar.NewWriter(gz)
	var walkErr error
	if !info.IsDir() {
		walkErr = writeTarFile(tw, cleanDir, filepath.Base(cleanDir), info)
	} else {
		walkErr = filepath.WalkDir(cleanDir, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if path == cleanDir {
				return nil
			}
			fi, err := d.Info()
			if err != nil {
				return err
			}
			if fi.Mode()&os.ModeSymlink != 0 {
				return nil
			}
			rel, err := filepath.Rel(cleanDir, path)
			if err != nil {
				return err
			}
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				return tw.WriteHeader(&tar.Header{Name: rel + "/", Typeflag: tar.TypeDir, Mode: int64(fi.Mode().Perm()), ModTime: fi.ModTime()})
			}
			if fi.Mode().IsRegular() {
				return writeTarFile(tw, path, rel, fi)
			}
			return nil
		})
	}
	twErr := tw.Close()
	gzErr := gz.Close()
	if walkErr != nil {
		return walkErr
	}
	if twErr != nil {
		return twErr
	}
	return gzErr
}

func writeTarFile(tw *tar.Writer, src, name string, fi fs.FileInfo) error {
	f, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	realInfo, err := f.Stat()
	if err != nil {
		return err
	}
	if !realInfo.Mode().IsRegular() {
		return nil
	}
	hdr := &tar.Header{Name: name, Typeflag: tar.TypeReg, Size: realInfo.Size(), Mode: int64(realInfo.Mode().Perm()), ModTime: realInfo.ModTime()}
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	_, err = io.Copy(tw, io.LimitReader(f, realInfo.Size()))
	return err
}

// ExtractTarGz extracts a gzip-compressed tar archive strictly inside destDir,
// rejecting zip-slip traversal, absolute paths, symlinks, hardlinks, and oversized payloads.
func ExtractTarGz(r io.Reader, destDir string, maxBytes int64) (int, int64, error) {
	if maxBytes <= 0 {
		maxBytes = MaxArchiveBytes
	}
	cleanDest, err := filepath.Abs(destDir)
	if err != nil {
		return 0, 0, err
	}
	if err := os.MkdirAll(cleanDest, 0o700); err != nil {
		return 0, 0, err
	}
	realDest, err := filepath.EvalSymlinks(cleanDest)
	if err != nil {
		realDest = cleanDest
	}
	gz, err := gzip.NewReader(r)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid gzip archive: %w", err)
	}
	defer gz.Close()
	// Bound total decompressed stream without integer overflow to prevent gzip bombs.
	streamLimit := int64(math.MaxInt64)
	if maxBytes <= (math.MaxInt64-1)/2 {
		streamLimit = maxBytes*2 + 1
	}
	tr := tar.NewReader(io.LimitReader(gz, streamLimit))

	var count int
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return count, total, nil
		}
		if err != nil {
			return count, total, fmt.Errorf("read tar header: %w", err)
		}
		count++
		if count > MaxArchiveFiles {
			return count, total, fmt.Errorf("archive exceeds max file count (%d)", MaxArchiveFiles)
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return count, total, fmt.Errorf("%w: symlinks/hardlinks rejected (%s)", ErrTraversal, hdr.Name)
		}
		rawName := strings.ReplaceAll(hdr.Name, "\\", "/")
		if strings.ContainsRune(rawName, '\x00') || strings.HasPrefix(rawName, "/") {
			return count, total, fmt.Errorf("%w: invalid path %q", ErrTraversal, hdr.Name)
		}
		for _, seg := range strings.Split(rawName, "/") {
			if seg == ".." {
				return count, total, fmt.Errorf("%w: traversal segment in %q", ErrTraversal, hdr.Name)
			}
		}
		target := filepath.Join(realDest, filepath.Clean(rawName))
		if target != realDest && !strings.HasPrefix(target, realDest+string(os.PathSeparator)) {
			return count, total, fmt.Errorf("%w: path escapes destination %q", ErrTraversal, hdr.Name)
		}
		// Verify no intermediate or target symlink escapes realDest.
		probe := target
		var tail []string
		for {
			if rPath, err := filepath.EvalSymlinks(probe); err == nil {
				final := rPath
				for i := len(tail) - 1; i >= 0; i-- {
					final = filepath.Join(final, tail[i])
				}
				if final != realDest && !strings.HasPrefix(final, realDest+string(os.PathSeparator)) {
					return count, total, fmt.Errorf("%w: symlink escapes destination %q", ErrTraversal, hdr.Name)
				}
				break
			}
			parent := filepath.Dir(probe)
			if parent == probe {
				break
			}
			tail = append(tail, filepath.Base(probe))
			probe = parent
		}
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o750); err != nil {
				return count, total, err
			}
		case tar.TypeReg, tar.TypeRegA:
			if hdr.Size < 0 || hdr.Size > maxBytes-total {
				return count, total, fmt.Errorf("archive exceeds max extracted size (%d bytes)", maxBytes)
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o750); err != nil {
				return count, total, err
			}
			f, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, fs.FileMode(hdr.Mode)&0o644|0o600)
			if err != nil {
				return count, total, err
			}
			n, cErr := io.Copy(f, io.LimitReader(tr, maxBytes-total+1))
			closeErr := f.Close()
			if cErr != nil {
				return count, total, cErr
			}
			if closeErr != nil {
				return count, total, closeErr
			}
			if n > maxBytes-total {
				_ = os.Remove(target)
				return count, total, fmt.Errorf("archive exceeds max extracted size (%d bytes)", maxBytes)
			}
			total += n
		}
	}
}
