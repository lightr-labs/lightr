package backup

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"engine/core"
	"engine/crypto"
	"engine/jobs"
)

// MaxVerifyDecompressBytes caps gzip decompression during backup verification to block gzip bombs.
var MaxVerifyDecompressBytes int64 = 4 << 30 // 4 GiB

// Verify performs a non-destructive integrity check on a backup artifact:
// downloads from object storage (or reads local path), verifies SHA-256,
// tests AES-256-GCM decryption if encrypted, and validates gzip stream readability.
func Verify(ctx context.Context, db *core.DB, cipher *crypto.Cipher, runner *jobs.Runner, jobID string) (*core.Job, error) {
	orig, err := db.GetJob(ctx, jobID)
	if err != nil {
		return nil, err
	}
	return runner.Run(ctx, jobs.Spec{ServiceID: orig.ServiceID, ProviderID: orig.ProviderID, Kind: "backup"}, func(jCtx context.Context, emit jobs.Emit, _ *core.Job) (int64, error) {
		if err := VerifyArtifact(jCtx, db, cipher, orig, emit); err != nil {
			emit("stderr", err.Error())
			return 1, err
		}
		return 0, nil
	})
}

func VerifyArtifact(ctx context.Context, db *core.DB, cipher *crypto.Cipher, orig *core.Job, emit jobs.Emit) error {
	if orig.ArtifactKey == "" {
		return fmt.Errorf("backup job %s has no artifact_key", orig.ID)
	}
	tmp, err := os.MkdirTemp("", "lightr-vrf-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	dl := filepath.Join(tmp, "dl.bin")
	if orig.ProviderID != "" {
		if err := Download(ctx, db, cipher, orig.ProviderID, orig.ArtifactKey, dl); err != nil {
			return fmt.Errorf("download: %w", err)
		}
	} else if err := copyFile(orig.ArtifactKey, dl); err != nil {
		return fmt.Errorf("read local artifact: %w", err)
	}
	got, sz, err := FileSHA256(dl)
	if err != nil {
		return err
	}
	if orig.SHA256 != "" && !strings.EqualFold(got, orig.SHA256) {
		return fmt.Errorf("sha256 mismatch: got %s want %s", got, orig.SHA256)
	}
	if emit != nil {
		emit("stdout", fmt.Sprintf("sha256 verified (%d bytes)", sz))
	}
	arc := dl
	if strings.HasSuffix(orig.ArtifactKey, ".enc") {
		arc = filepath.Join(tmp, "dec.gz")
		if err := DecryptFile(cipher, dl, arc, crypto.AAD("jobs", "artifact_key", orig.ID)); err != nil {
			return fmt.Errorf("decrypt test failed: %w", err)
		}
		if emit != nil {
			emit("stdout", "AES-256-GCM decryption verified")
		}
	}
	f, err := os.Open(arc)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("invalid gzip header: %w", err)
	}
	defer gz.Close()
	n, err := io.Copy(io.Discard, io.LimitReader(gz, MaxVerifyDecompressBytes+1))
	if err != nil {
		return fmt.Errorf("corrupt gzip stream: %w", err)
	}
	if n > MaxVerifyDecompressBytes {
		return fmt.Errorf("backup gzip stream exceeds max decompressed size (%d bytes)", MaxVerifyDecompressBytes)
	}
	if emit != nil {
		emit("stdout", "gzip stream verified cleanly")
	}
	return nil
}
