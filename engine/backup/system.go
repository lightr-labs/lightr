package backup

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/binary"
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
	"time"

	"golang.org/x/crypto/argon2"

	"engine/auth"
	"engine/core"
	"engine/crypto"
	"engine/jobs"
)

const (
	SystemMagic       = "LSYS"
	SystemFormatVer   = byte(1)
	maxSysHeaderBytes = 4 << 20
	// MaxSystemPayloadBytes caps decompressed bytes during extraction to defeat decompression bombs.
	MaxSystemPayloadBytes int64 = 32 << 30
	sysKDFMem             uint32 = 64 * 1024
	sysKDFTime            uint32 = 3
	sysKDFThreads         uint8  = 2
	sysWrapAAD                   = "system:backup:wrap"
)

var (
	ErrPassphraseRequired = errors.New("recovery passphrase or matching master key is required")
	ErrInvalidPassphrase  = errors.New("invalid recovery passphrase or master key")
	ErrTamperedArchive    = errors.New("archive integrity verification failed")
)

// SystemKDF stores parameters and wrapped key material for zero-knowledge passphrase unwrapping.
type SystemKDF struct {
	Algorithm     string `json:"algorithm"`
	Memory        uint32 `json:"memory"`
	Time          uint32 `json:"time"`
	Threads       uint8  `json:"threads"`
	SaltB64       string `json:"salt_b64"`
	WrappedData   string `json:"wrapped_data_b64"`
	WrappedMaster string `json:"wrapped_master_b64,omitempty"`
	MasterCheck   string `json:"master_check_b64,omitempty"`
	DirectMaster  string `json:"direct_data_b64,omitempty"`
}

// SystemManifest describes a full-system archive without needing prior database rows.
type SystemManifest struct {
	ID            string    `json:"id"`
	SchemaVersion int       `json:"schema_version"`
	EngineVersion string    `json:"engine_version"`
	Arch          string    `json:"arch"`
	CreatedAt     string    `json:"created_at"`
	DurationMS    int64     `json:"duration_ms"`
	ServiceCount  int       `json:"service_count"`
	TotalBytes    int64     `json:"total_bytes"`
	PayloadSHA256 string    `json:"payload_sha256"`
	Encrypted     bool      `json:"encrypted"`
	Trigger       string    `json:"trigger"`
	Pinned        bool      `json:"pinned"`
	Components    []string  `json:"components"`
	Domains       []string  `json:"domains,omitempty"`
	KDF           SystemKDF `json:"kdf"`
}

// SystemRestoreReport summarizes pre-restore dry-run checks before any live state changes.
type SystemRestoreReport struct {
	Allowed  bool            `json:"allowed"`
	Blocks   []string        `json:"blocks,omitempty"`
	Warnings []string        `json:"warnings,omitempty"`
	Manifest *SystemManifest `json:"manifest,omitempty"`
}

// SystemRestoreResult summarizes a completed full-system restore and domains to repoint.
type SystemRestoreResult struct {
	Restored      bool     `json:"restored"`
	RolledBack    bool     `json:"rolled_back"`
	EngineVersion string   `json:"engine_version"`
	Arch          string   `json:"arch"`
	ServiceCount  int      `json:"service_count"`
	Domains       []string `json:"domains_to_repoint,omitempty"`
	SafetyPath    string   `json:"-"`
}

// CreateSystemOpts configures one full-system atomic backup capture.
type CreateSystemOpts struct {
	ID            string
	DB            *core.DB
	Cipher        *crypto.Cipher
	DataDir       string
	KeyPath       string
	ConfigPath    string
	OutDir        string
	EngineVersion string
	Passphrase    string
	Trigger       string
	Target        string // local | remote | both
	ProviderID    string
	VerifyAfter   bool
	AllowKeyPlain bool // explicit offline-only fallback when passphrase is empty
	DumpHook      func(ctx context.Context, outDir string, emit jobs.Emit) error
}

// RestoreSystemOpts configures same-server or fresh-server full-system restore.
type RestoreSystemOpts struct {
	ArchivePath    string
	Passphrase     string
	MasterKey      []byte
	DataDir        string
	DBPath         string
	KeyPath        string
	ConfigPath     string
	SafetyDir      string
	FreeBytes      int64
	SkipSafety     bool
	PauseHook      func(ctx context.Context, emit jobs.Emit) error
	ResumeHook     func(ctx context.Context, emit jobs.Emit) error
	PostSyncHook   func(ctx context.Context, m *SystemManifest, emit jobs.Emit) error
	SimulateFailAt string // internal test hook to trigger deterministic mid-restore rollback
}

func derivePassphraseKey(passphrase string, salt []byte, mem, tm uint32, threads uint8) []byte {
	var dk []byte
	auth.WithArgonSlot(func() {
		dk = argon2.IDKey([]byte(passphrase), salt, tm, mem, threads, crypto.KeySize)
	})
	return dk
}

func wrapBytes(kek, plaintext []byte, aad string) (string, error) {
	blk, err := aes.NewCipher(kek)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, plaintext, []byte(aad))
	return base64.RawStdEncoding.EncodeToString(sealed), nil
}

func unwrapBytes(kek []byte, encoded, aad string) ([]byte, error) {
	raw, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, err
	}
	blk, err := aes.NewCipher(kek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(blk)
	if err != nil {
		return nil, err
	}
	if len(raw) < gcm.NonceSize()+gcm.Overhead() {
		return nil, ErrInvalidPassphrase
	}
	pt, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], []byte(aad))
	if err != nil {
		return nil, ErrInvalidPassphrase
	}
	return pt, nil
}

func readSystemHeader(r io.Reader) (*SystemManifest, error) {
	var pre [9]byte
	if _, err := io.ReadFull(r, pre[:]); err != nil {
		return nil, ErrTamperedArchive
	}
	if string(pre[0:4]) != SystemMagic || pre[4] != SystemFormatVer {
		return nil, errors.New("invalid full-system archive header")
	}
	hLen := binary.BigEndian.Uint32(pre[5:9])
	if hLen == 0 || hLen > maxSysHeaderBytes {
		return nil, errors.New("invalid full-system header length")
	}
	hb := make([]byte, hLen)
	if _, err := io.ReadFull(r, hb); err != nil {
		return nil, ErrTamperedArchive
	}
	var m SystemManifest
	if err := json.Unmarshal(hb, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// InspectSystemArchive reads only the embedded metadata header without decrypting payload bytes.
func InspectSystemArchive(archivePath string) (*SystemManifest, error) {
	f, err := os.OpenFile(archivePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return readSystemHeader(f)
}

func unwrapKeys(m *SystemManifest, passphrase string, masterKey []byte) (dataKey, recoveredMaster []byte, err error) {
	if !m.Encrypted {
		return nil, nil, errors.New("archive is missing encryption metadata")
	}
	if strings.TrimSpace(passphrase) != "" && m.KDF.SaltB64 != "" && m.KDF.WrappedData != "" {
		salt, dErr := base64.RawStdEncoding.DecodeString(m.KDF.SaltB64)
		if dErr != nil {
			return nil, nil, ErrInvalidPassphrase
		}
		mem, tm, th := m.KDF.Memory, m.KDF.Time, m.KDF.Threads
		if mem < 8*1024 || mem > 256*1024 || tm < 1 || tm > 10 || th < 1 || th > 8 {
			return nil, nil, errors.New("invalid archive key derivation parameters")
		}
		kek := derivePassphraseKey(passphrase, salt, mem, tm, th)
		dk, uErr := unwrapBytes(kek, m.KDF.WrappedData, sysWrapAAD+":data")
		if uErr != nil {
			return nil, nil, ErrInvalidPassphrase
		}
		var mk []byte
		if m.KDF.WrappedMaster != "" {
			mk, uErr = unwrapBytes(kek, m.KDF.WrappedMaster, sysWrapAAD+":master")
			if uErr != nil {
				return nil, nil, ErrInvalidPassphrase
			}
		}
		return dk, mk, nil
	}
	if len(masterKey) == crypto.KeySize && m.KDF.DirectMaster != "" {
		if m.KDF.MasterCheck != "" {
			want, _ := base64.RawStdEncoding.DecodeString(m.KDF.MasterCheck)
			sum := sha256.Sum256(masterKey)
			if len(want) != len(sum) || subtle.ConstantTimeCompare(want, sum[:]) != 1 {
				return nil, nil, ErrInvalidPassphrase
			}
		}
		dk, uErr := unwrapBytes(masterKey, m.KDF.DirectMaster, sysWrapAAD+":direct")
		if uErr != nil {
			return nil, nil, ErrInvalidPassphrase
		}
		cp := make([]byte, len(masterKey))
		copy(cp, masterKey)
		return dk, cp, nil
	}
	return nil, nil, ErrPassphraseRequired
}

func readMasterKeyBytes(path string) ([]byte, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, crypto.KeySize+1))
	if err != nil {
		return nil, err
	}
	if len(b) != crypto.KeySize {
		return nil, errors.New("invalid master key size")
	}
	return b, nil
}

// CreateSystemBackup captures a complete, consistent, passphrase-wrapped full-system archive.
func CreateSystemBackup(ctx context.Context, opts CreateSystemOpts, emit jobs.Emit) (*SystemEntry, error) {
	start := time.Now().UTC()
	if emit == nil {
		emit = func(_, _ string) {}
	}
	target := strings.ToLower(strings.TrimSpace(opts.Target))
	if target == "" {
		target = "local"
	}
	if target != "local" && target != "remote" && target != "both" {
		return nil, errors.New("target must be local, remote, or both")
	}
	if strings.TrimSpace(opts.Passphrase) == "" {
		if target == "remote" || target == "both" || !opts.AllowKeyPlain {
			return nil, ErrPassphraseRequired
		}
	}
	id := opts.ID
	if id == "" {
		var err error
		id, err = crypto.NewID()
		if err != nil {
			return nil, err
		}
	}
	if opts.Trigger == "" {
		opts.Trigger = "manual"
	}
	if err := os.MkdirAll(opts.OutDir, 0o700); err != nil {
		return nil, err
	}

	emit("stdout", "[stage:snapshot] capturing consistent database and service inventory")
	stage, err := os.MkdirTemp("", "sysbk-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stage)

	components := []string{}
	var domains []string
	var svcCount int
	if opts.DB != nil {
		if err := opts.DB.Checkpoint(ctx); err != nil {
			return nil, err
		}
		snapDB := filepath.Join(stage, "state")
		if _, err := opts.DB.SQL().ExecContext(ctx, "VACUUM INTO ?", snapDB); err != nil {
			return nil, fmt.Errorf("snapshot database: %w", err)
		}
		components = append(components, "database")
		if svcs, err := opts.DB.ListServices(ctx, "", ""); err == nil {
			svcCount = len(svcs)
			components = append(components, "services")
		}
		if doms, err := opts.DB.ListDomains(ctx, ""); err == nil {
			for _, d := range doms {
				domains = append(domains, d.Hostname)
			}
		}
		components = append(components, "settings")
	}
	if opts.DumpHook != nil {
		dumpDir := filepath.Join(stage, "dumps")
		if err := os.MkdirAll(dumpDir, 0o700); err == nil {
			if err := opts.DumpHook(ctx, dumpDir, emit); err != nil {
				return nil, err
			}
			components = append(components, "dumps")
		}
	}

	// Stage compressed payload tar stream so we compute exact payload digest in constant memory.
	payloadPath := filepath.Join(stage, "payload.tgz")
	pf, err := os.OpenFile(payloadPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	pHash := sha256.New()
	gz := gzip.NewWriter(io.MultiWriter(pf, pHash))
	tw := tar.NewWriter(gz)
	var totalBytes int64
	addFile := func(arcName, srcPath string) error {
		f, err := os.OpenFile(srcPath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		fi, err := f.Stat()
		if err != nil || !fi.Mode().IsRegular() {
			return nil
		}
		totalBytes += fi.Size()
		if err := tw.WriteHeader(&tar.Header{Name: arcName, Typeflag: tar.TypeReg, Size: fi.Size(), Mode: 0o600, ModTime: fi.ModTime()}); err != nil {
			return err
		}
		_, err = io.Copy(tw, io.LimitReader(f, fi.Size()))
		return err
	}
	if opts.DB != nil {
		if err := addFile("state", filepath.Join(stage, "state")); err != nil {
			_ = tw.Close()
			_ = gz.Close()
			_ = pf.Close()
			return nil, err
		}
	}
	if opts.ConfigPath != "" {
		if _, err := os.Stat(opts.ConfigPath); err == nil {
			if err := addFile("config", opts.ConfigPath); err != nil {
				_ = tw.Close()
				_ = gz.Close()
				_ = pf.Close()
				return nil, err
			}
		}
	}
	if opts.DataDir != "" {
		for _, sub := range []string{"mounts", "volumes", "certs"} {
			root := filepath.Join(opts.DataDir, sub)
			if _, err := os.Stat(root); err != nil {
				continue
			}
			components = append(components, sub)
			err := filepath.WalkDir(root, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				rel, rErr := filepath.Rel(opts.DataDir, p)
				if rErr != nil {
					return nil
				}
				return addFile(filepath.ToSlash(rel), p)
			})
			if err != nil {
				_ = tw.Close()
				_ = gz.Close()
				_ = pf.Close()
				return nil, err
			}
		}
	}
	dumpRoot := filepath.Join(stage, "dumps")
	if _, err := os.Stat(dumpRoot); err == nil {
		_ = filepath.WalkDir(dumpRoot, func(p string, d fs.DirEntry, wErr error) error {
			if wErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			rel, rErr := filepath.Rel(stage, p)
			if rErr != nil {
				return nil
			}
			return addFile(filepath.ToSlash(rel), p)
		})
	}
	if err := tw.Close(); err != nil {
		_ = gz.Close()
		_ = pf.Close()
		return nil, err
	}
	if err := gz.Close(); err != nil {
		_ = pf.Close()
		return nil, err
	}
	if err := pf.Close(); err != nil {
		return nil, err
	}
	payloadSHA := hex.EncodeToString(pHash.Sum(nil))

	// Generate fresh random data key and wrap both data key and master key securely in header.
	emit("stdout", "[stage:encrypt] wrapping encryption keys and streaming authenticated archive")
	dataKey := make([]byte, crypto.KeySize)
	if _, err := io.ReadFull(rand.Reader, dataKey); err != nil {
		return nil, err
	}
	masterBytes, err := readMasterKeyBytes(opts.KeyPath)
	if err != nil && opts.KeyPath != "" {
		return nil, err
	}

	kdf := SystemKDF{Algorithm: "argon2id", Memory: sysKDFMem, Time: sysKDFTime, Threads: sysKDFThreads}
	if len(masterBytes) == crypto.KeySize {
		sum := sha256.Sum256(masterBytes)
		kdf.MasterCheck = base64.RawStdEncoding.EncodeToString(sum[:])
		direct, err := wrapBytes(masterBytes, dataKey, sysWrapAAD+":direct")
		if err != nil {
			return nil, err
		}
		kdf.DirectMaster = direct
	}
	if strings.TrimSpace(opts.Passphrase) != "" {
		salt := make([]byte, 32)
		if _, err := io.ReadFull(rand.Reader, salt); err != nil {
			return nil, err
		}
		kek := derivePassphraseKey(opts.Passphrase, salt, kdf.Memory, kdf.Time, kdf.Threads)
		wd, err := wrapBytes(kek, dataKey, sysWrapAAD+":data")
		if err != nil {
			return nil, err
		}
		kdf.SaltB64 = base64.RawStdEncoding.EncodeToString(salt)
		kdf.WrappedData = wd
		if len(masterBytes) == crypto.KeySize {
			wm, err := wrapBytes(kek, masterBytes, sysWrapAAD+":master")
			if err != nil {
				return nil, err
			}
			kdf.WrappedMaster = wm
		}
	}

	manifest := SystemManifest{
		ID:            id,
		SchemaVersion: 1,
		EngineVersion: opts.EngineVersion,
		Arch:          runtime.GOARCH,
		CreatedAt:     start.Format(time.RFC3339),
		DurationMS:    time.Since(start).Milliseconds(),
		ServiceCount:  svcCount,
		TotalBytes:    totalBytes,
		PayloadSHA256: payloadSHA,
		Encrypted:     true,
		Trigger:       opts.Trigger,
		Components:    components,
		Domains:       domains,
		KDF:           kdf,
	}
	hBytes, err := json.Marshal(manifest)
	if err != nil {
		return nil, err
	}

	relKey := FormatStructuredPath("system", "instance", "full", start, true)
	if safeID := sanitizePart(id, ""); safeID != "" {
		relKey = strings.TrimSuffix(relKey, "_enc.tar.gz.enc") + "_" + safeID + "_enc.tar.gz.enc"
	}
	localPath := filepath.Join(opts.OutDir, relKey)
	if err := os.MkdirAll(filepath.Dir(localPath), 0o700); err != nil {
		return nil, err
	}
	outFile, err := os.OpenFile(localPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, err
	}
	fHash := sha256.New()
	mw := io.MultiWriter(outFile, fHash)

	var pre [9]byte
	copy(pre[0:4], SystemMagic)
	pre[4] = SystemFormatVer
	binary.BigEndian.PutUint32(pre[5:9], uint32(len(hBytes)))
	if _, err := mw.Write(pre[:]); err != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, err
	}
	if _, err := mw.Write(hBytes); err != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, err
	}

	streamCipher, err := crypto.NewCipher(dataKey)
	if err != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, err
	}
	inPay, err := os.Open(payloadPath)
	if err != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, err
	}
	encErr := streamCipher.EncryptStream(inPay, mw, crypto.AAD("system", "backup", id), crypto.DefaultChunkSize)
	_ = inPay.Close()
	if encErr != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, encErr
	}
	if err := outFile.Sync(); err != nil {
		_ = outFile.Close()
		_ = os.Remove(localPath)
		return nil, err
	}
	if err := outFile.Close(); err != nil {
		_ = os.Remove(localPath)
		return nil, err
	}
	fi, _ := os.Stat(localPath)
	var arcSize int64
	if fi != nil {
		arcSize = fi.Size()
	}
	arcSHA := hex.EncodeToString(fHash.Sum(nil))
	_ = WriteManifest(localPath, Manifest{
		SchemaVersion: 1,
		Scope:         "system",
		EntityID:      "instance",
		Engine:        "full",
		Timestamp:     start.UTC().Format("20060102T150405Z"),
		SizeBytes:     arcSize,
		SHA256:        arcSHA,
		Encrypted:     true,
		Components:    components,
	})

	entry := &SystemEntry{
		ID:            id,
		Key:           relKey,
		Location:      target,
		ProviderID:    opts.ProviderID,
		CreatedAt:     manifest.CreatedAt,
		DurationMS:    time.Since(start).Milliseconds(),
		SizeBytes:     arcSize,
		SHA256:        arcSHA,
		PayloadSHA256: payloadSHA,
		Encrypted:     true,
		Trigger:       opts.Trigger,
		ServiceCount:  svcCount,
		SchemaVersion: manifest.SchemaVersion,
		EngineVersion: manifest.EngineVersion,
		Arch:          manifest.Arch,
		Domains:       domains,
	}

	if opts.VerifyAfter {
		emit("stdout", "[stage:verify] decrypting and verifying full archive digest")
		if _, err := VerifySystemArchive(localPath, opts.Passphrase, masterBytes); err != nil {
			_ = os.Remove(localPath)
			_ = os.Remove(localPath + ".manifest.json")
			return nil, err
		}
		entry.Verified = true
	}

	if (target == "remote" || target == "both") && opts.ProviderID != "" && opts.DB != nil {
		emit("stdout", "[stage:upload] uploading verified archive to remote object storage")
		rk, _, err := Upload(ctx, opts.DB, opts.Cipher, opts.ProviderID, localPath, relKey)
		if err != nil {
			if target == "remote" {
				_ = os.Remove(localPath)
				_ = os.Remove(localPath + ".manifest.json")
			}
			return nil, err
		}
		entry.RemoteKey = rk
		if target == "remote" {
			_ = os.Remove(localPath)
			_ = os.Remove(localPath + ".manifest.json")
		}
	}

	emit("stdout", "[stage:done] full-system backup completed")
	return entry, nil
}

// VerifySystemArchive validates header unwrapping, every authenticated chunk, and full payload SHA-256 digest.
func VerifySystemArchive(archivePath, passphrase string, masterKey []byte) (*SystemManifest, error) {
	f, err := os.OpenFile(archivePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	m, err := readSystemHeader(f)
	if err != nil {
		return nil, err
	}
	dk, _, err := unwrapKeys(m, passphrase, masterKey)
	if err != nil {
		return nil, err
	}
	sc, err := crypto.NewCipher(dk)
	if err != nil {
		return nil, err
	}
	h := sha256.New()
	if err := sc.DecryptStream(f, h, crypto.AAD("system", "backup", m.ID)); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrTamperedArchive, err)
	}
	got := hex.EncodeToString(h.Sum(nil))
	if m.PayloadSHA256 != "" && !strings.EqualFold(got, m.PayloadSHA256) {
		return nil, ErrTamperedArchive
	}
	return m, nil
}

// AnalyzeSystemRestore runs dry-run integrity, passphrase, space, and compatibility checks without modifying live state.
func AnalyzeSystemRestore(archivePath, passphrase string, masterKey []byte, freeBytes int64) SystemRestoreReport {
	rep := SystemRestoreReport{Allowed: true}
	m, err := InspectSystemArchive(archivePath)
	if err != nil {
		rep.Allowed = false
		rep.Blocks = append(rep.Blocks, err.Error())
		return rep
	}
	rep.Manifest = m
	if _, _, err := unwrapKeys(m, passphrase, masterKey); err != nil {
		rep.Allowed = false
		rep.Blocks = append(rep.Blocks, err.Error())
	}
	fi, _ := os.Stat(archivePath)
	var arcSz int64
	if fi != nil {
		arcSz = fi.Size()
	}
	required := max(arcSz, m.TotalBytes)*2 + (64 << 20)
	if freeBytes > 0 && freeBytes < required {
		rep.Allowed = false
		rep.Blocks = append(rep.Blocks, "insufficient free disk space for safe full-system restore")
	}
	if m.Arch != "" && !strings.EqualFold(m.Arch, runtime.GOARCH) {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("architecture mismatch (%s vs %s)", m.Arch, runtime.GOARCH))
	}
	rep.Warnings = append(rep.Warnings, "destructive operation: live state, volumes, certificates, and settings will be replaced after an emergency snapshot")
	return rep
}

func extractSystemPayload(archivePath, passphrase string, masterKey []byte, stage string) (*SystemManifest, []byte, error) {
	f, err := os.OpenFile(archivePath, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	m, err := readSystemHeader(f)
	if err != nil {
		return nil, nil, err
	}
	dk, recoveredMaster, err := unwrapKeys(m, passphrase, masterKey)
	if err != nil {
		return nil, nil, err
	}
	sc, err := crypto.NewCipher(dk)
	if err != nil {
		return nil, nil, err
	}
	payPath := filepath.Join(stage, "payload.tgz")
	pf, err := os.OpenFile(payPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, nil, err
	}
	h := sha256.New()
	decErr := sc.DecryptStream(f, io.MultiWriter(pf, h), crypto.AAD("system", "backup", m.ID))
	_ = pf.Close()
	if decErr != nil {
		return nil, nil, fmt.Errorf("%w: %v", ErrTamperedArchive, decErr)
	}
	if m.PayloadSHA256 != "" && !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), m.PayloadSHA256) {
		return nil, nil, ErrTamperedArchive
	}

	in, err := os.Open(payPath)
	if err != nil {
		return nil, nil, err
	}
	defer in.Close()
	gz, err := gzip.NewReader(in)
	if err != nil {
		return nil, nil, err
	}
	defer gz.Close()
	tr := tar.NewReader(io.LimitReader(gz, MaxSystemPayloadBytes+1))
	var total int64
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if hdr.Typeflag == tar.TypeSymlink || hdr.Typeflag == tar.TypeLink {
			return nil, nil, errors.New("disallowed link entry in full-system archive")
		}
		clean := filepath.Clean(strings.ReplaceAll(hdr.Name, "\\", "/"))
		if clean == "." || strings.HasPrefix(clean, "..") || strings.HasPrefix(clean, "/") || strings.ContainsRune(clean, '\x00') {
			return nil, nil, errors.New("unsafe entry in full-system archive")
		}
		if hdr.Size < 0 || hdr.Size > MaxSystemPayloadBytes-total {
			return nil, nil, errors.New("archive payload exceeds allowed size")
		}
		dst := filepath.Join(stage, "files", clean)
		if !strings.HasPrefix(dst, filepath.Join(stage, "files")+string(os.PathSeparator)) {
			return nil, nil, errors.New("extracted entry escaped staging sandbox")
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return nil, nil, err
		}
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC|syscall.O_NOFOLLOW, 0o600)
		if err != nil {
			return nil, nil, err
		}
		n, cErr := io.Copy(out, io.LimitReader(tr, hdr.Size+1))
		_ = out.Close()
		if cErr != nil || n != hdr.Size {
			return nil, nil, errors.New("failed extracting full-system entry")
		}
		total += n
	}
	if _, err := io.Copy(io.Discard, io.LimitReader(gz, 1<<20)); err != nil {
		return nil, nil, ErrTamperedArchive
	}
	return m, recoveredMaster, nil
}

func atomicCopyFile(src, dst string, mode os.FileMode) error {
	if dst == "" {
		return nil
	}
	if _, err := os.Stat(src); err != nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	in, err := os.OpenFile(src, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".rst-*")
	if err != nil {
		return err
	}
	tp := tmp.Name()
	if _, err := io.Copy(tmp, in); err != nil {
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

func writeBytesAtomic(dst string, data []byte, mode os.FileMode) error {
	if dst == "" || len(data) == 0 {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(dst), ".key-*")
	if err != nil {
		return err
	}
	tp := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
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

func applyStagedFiles(stageRoot, dataDir, dbPath, keyPath, cfgPath string, masterKey []byte) error {
	filesRoot := filepath.Join(stageRoot, "files")
	if len(masterKey) == crypto.KeySize && keyPath != "" {
		if err := writeBytesAtomic(keyPath, masterKey, 0o600); err != nil {
			return err
		}
	}
	if err := atomicCopyFile(filepath.Join(filesRoot, "config"), cfgPath, 0o600); err != nil {
		return err
	}
	if err := atomicCopyFile(filepath.Join(filesRoot, "state"), dbPath, 0o600); err != nil {
		return err
	}
	if dataDir != "" {
		for _, sub := range []string{"mounts", "volumes", "certs"} {
			srcRoot := filepath.Join(filesRoot, sub)
			if _, err := os.Stat(srcRoot); err != nil {
				continue
			}
			err := filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, wErr error) error {
				if wErr != nil || d.IsDir() || d.Type()&os.ModeSymlink != 0 {
					return nil
				}
				rel, rErr := filepath.Rel(filesRoot, p)
				if rErr != nil {
					return nil
				}
				return atomicCopyFile(p, filepath.Join(dataDir, rel), 0o600)
			})
			if err != nil {
				return err
			}
		}
	}
	return nil
}

func verifyRestoredDB(ctx context.Context, dbPath string) error {
	if dbPath == "" {
		return nil
	}
	if _, err := os.Stat(dbPath); err != nil {
		return nil
	}
	db, err := core.Open(ctx, dbPath)
	if err != nil {
		return err
	}
	defer db.Close()
	var integ string
	if err := db.SQL().QueryRowContext(ctx, "PRAGMA integrity_check;").Scan(&integ); err != nil || strings.ToLower(integ) != "ok" {
		return fmt.Errorf("database integrity check failed: %s %v", integ, err)
	}
	rows, err := db.SQL().QueryContext(ctx, "PRAGMA foreign_key_check;")
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("database foreign key check failed")
	}
	return nil
}

// RestoreSystemArchive performs safe full-system restore with automatic emergency snapshot rollback on failure.
func RestoreSystemArchive(ctx context.Context, opts RestoreSystemOpts, emit jobs.Emit) (SystemRestoreResult, error) {
	if emit == nil {
		emit = func(_, _ string) {}
	}
	var res SystemRestoreResult
	emit("stdout", "[stage:verify] verifying archive integrity and unwrapping encryption header")
	stage, err := os.MkdirTemp("", "sysrst-*")
	if err != nil {
		return res, err
	}
	defer os.RemoveAll(stage)

	manifest, recoveredMaster, err := extractSystemPayload(opts.ArchivePath, opts.Passphrase, opts.MasterKey, stage)
	if err != nil {
		return res, err
	}
	res.EngineVersion = manifest.EngineVersion
	res.Arch = manifest.Arch
	res.ServiceCount = manifest.ServiceCount
	res.Domains = manifest.Domains

	// Create mandatory local emergency safety snapshot before touching live state.
	var safetyPath string
	var safetyPass string
	if !opts.SkipSafety && opts.DBPath != "" {
		if _, sErr := os.Stat(opts.DBPath); sErr == nil {
			emit("stdout", "[stage:safety] creating local emergency pre-restore safety snapshot")
			sDir := opts.SafetyDir
			if sDir == "" {
				sDir = stage
			}
			var liveDB *core.DB
			if d, dErr := core.Open(ctx, opts.DBPath); dErr == nil {
				liveDB = d
			}
			safetyPass, _ = crypto.NewToken()
			ent, sErr := CreateSystemBackup(ctx, CreateSystemOpts{
				DB:            liveDB,
				DataDir:       opts.DataDir,
				KeyPath:       opts.KeyPath,
				ConfigPath:    opts.ConfigPath,
				OutDir:        sDir,
				EngineVersion: manifest.EngineVersion,
				Passphrase:    safetyPass,
				Trigger:       "safety",
				Target:        "local",
			}, nil)
			if liveDB != nil {
				_ = liveDB.Close()
			}
			if sErr != nil {
				return res, fmt.Errorf("emergency safety snapshot failed: %w", sErr)
			}
			safetyPath = filepath.Join(sDir, ent.Key)
			res.SafetyPath = safetyPath
		}
	}

	rollback := func() {
		if safetyPath == "" {
			return
		}
		emit("stdout", "[stage:rollback] restoring local emergency safety snapshot")
		rbStage, rErr := os.MkdirTemp("", "sysrb-*")
		if rErr != nil {
			return
		}
		defer os.RemoveAll(rbStage)
		if _, rbMaster, err := extractSystemPayload(safetyPath, safetyPass, nil, rbStage); err == nil {
			_ = applyStagedFiles(rbStage, opts.DataDir, opts.DBPath, opts.KeyPath, opts.ConfigPath, rbMaster)
			res.RolledBack = true
		}
		if opts.ResumeHook != nil {
			_ = opts.ResumeHook(ctx, emit)
		}
	}

	if opts.PauseHook != nil {
		emit("stdout", "[stage:pause] pausing managed workloads before atomic restore")
		if err := opts.PauseHook(ctx, emit); err != nil {
			rollback()
			return res, err
		}
	}

	emit("stdout", "[stage:apply] atomically restoring database, keys, volumes, mounts, and certificates")
	if opts.SimulateFailAt == "apply" {
		rollback()
		return res, errors.New("simulated mid-restore apply failure")
	}
	if err := applyStagedFiles(stage, opts.DataDir, opts.DBPath, opts.KeyPath, opts.ConfigPath, recoveredMaster); err != nil {
		rollback()
		return res, err
	}

	emit("stdout", "[stage:check] running database integrity and foreign key checks")
	if opts.SimulateFailAt == "check" {
		rollback()
		return res, errors.New("simulated mid-restore integrity failure")
	}
	if err := verifyRestoredDB(ctx, opts.DBPath); err != nil {
		rollback()
		return res, err
	}

	if opts.PostSyncHook != nil {
		emit("stdout", "[stage:sync] refreshing runtime addresses, reverse proxy, and firewall state")
		if err := opts.PostSyncHook(ctx, manifest, emit); err != nil {
			rollback()
			return res, err
		}
	}
	if opts.ResumeHook != nil {
		emit("stdout", "[stage:boot] starting restored workloads in dependency order")
		if err := opts.ResumeHook(ctx, emit); err != nil {
			rollback()
			return res, err
		}
	}
	res.Restored = true
	emit("stdout", "[stage:done] full-system restore completed cleanly")
	return res, nil
}
