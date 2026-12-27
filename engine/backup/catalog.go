package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"engine/core"
	"engine/crypto"
	"engine/docker"
)

var (
	structuredNameRe = regexp.MustCompile(`^([a-z]+)_([A-Za-z0-9-]+)_([a-z0-9-]+)_(\d{8}T\d{6}Z)(?:_[A-Za-z0-9-]+)?(_enc)?\.(?:tar\.gz|gz)(?:\.enc)?$`)
	validScopeSet    = map[string]bool{"system": true, "org": true, "project": true, "database": true, "service": true, "volume": true}
)

// Manifest stores self-describing metadata alongside every structured backup archive.
type Manifest struct {
	SchemaVersion int      `json:"schema_version"`
	Scope         string   `json:"scope"`
	EntityID      string   `json:"entity_id"`
	Engine        string   `json:"engine"`
	MajorVersion  int      `json:"major_version,omitempty"`
	Timestamp     string   `json:"timestamp"`
	SizeBytes     int64    `json:"size_bytes"`
	SHA256        string   `json:"sha256"`
	Encrypted     bool     `json:"encrypted"`
	Components    []string `json:"components,omitempty"`
}

// CatalogEntry represents an automatically discovered backup archive and its health flags.
type CatalogEntry struct {
	Location    string    `json:"location"` // local | remote
	Key         string    `json:"key"`
	Scope       string    `json:"scope,omitempty"`
	EntityID    string    `json:"entity_id,omitempty"`
	Engine      string    `json:"engine,omitempty"`
	Timestamp   string    `json:"timestamp,omitempty"`
	Encrypted   bool      `json:"encrypted"`
	SizeBytes   int64     `json:"size_bytes"`
	Manifest    *Manifest `json:"manifest,omitempty"`
	Flags       []string  `json:"flags,omitempty"` // malformed | incomplete | orphaned | unencrypted | external
}

// RestoreReport summarizes pre-restore compatibility checks, blocking issues, and warnings.
type RestoreReport struct {
	Allowed  bool     `json:"allowed"`
	Blocks   []string `json:"blocks,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
	Impact   string   `json:"impact"`
}

func sanitizePart(s, fallback string) string {
	low := strings.ToLower(strings.TrimSpace(s))
	var b strings.Builder
	for _, r := range low {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return fallback
	}
	return b.String()
}

// FormatStructuredPath builds a deterministic hierarchical archive key encoding scope, entity, engine, UTC time, and encryption state.
func FormatStructuredPath(scope, entityID, engine string, ts time.Time, encrypted bool) string {
	sc := sanitizePart(scope, "service")
	if !validScopeSet[sc] {
		sc = "service"
	}
	en := sanitizePart(entityID, "default")
	eg := sanitizePart(engine, "generic")
	stamp := ts.UTC().Format("20060102T150405Z")
	encSuffix := ""
	ext := ".tar.gz"
	if encrypted {
		encSuffix = "_enc"
		ext = ".tar.gz.enc"
	}
	return fmt.Sprintf("%s/%s/%s_%s_%s_%s%s%s", sc, en, sc, en, eg, stamp, encSuffix, ext)
}

// ParseStructuredName parses a structured archive name without failing on legacy or external items.
func ParseStructuredName(rawKey string) (scope, entityID, engine, ts string, encrypted bool, ok bool) {
	base := filepath.Base(strings.ReplaceAll(rawKey, "\\", "/"))
	m := structuredNameRe.FindStringSubmatch(base)
	if len(m) == 0 {
		return "", "", "", "", false, false
	}
	scope, entityID, engine, ts = m[1], m[2], m[3], m[4]
	encrypted = m[5] != "" || strings.HasSuffix(strings.ToLower(base), ".enc")
	return scope, entityID, engine, ts, encrypted, true
}

func WriteManifest(archivePath string, m Manifest) error {
	b, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(archivePath+".manifest.json", b, 0o600)
}

func ReadManifest(archivePath string) (*Manifest, error) {
	b, err := os.ReadFile(archivePath + ".manifest.json")
	if err != nil {
		return nil, err
	}
	var m Manifest
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// ScanLocal walks local backup storage and surfaces structured, malformed, incomplete, orphaned, or external archives.
func ScanLocal(rootDir string, knownEntities map[string]bool) []CatalogEntry {
	out := []CatalogEntry{}
	if rootDir == "" {
		return out
	}
	_ = filepath.WalkDir(rootDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".manifest.json") {
			return nil
		}
		if !strings.HasSuffix(name, ".gz") && !strings.HasSuffix(name, ".enc") {
			return nil
		}
		rel, rErr := filepath.Rel(rootDir, p)
		if rErr != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		info, iErr := d.Info()
		var sz int64
		if iErr == nil {
			sz = info.Size()
		}
		entry := CatalogEntry{Location: "local", Key: rel, SizeBytes: sz}
		sc, en, eg, ts, enc, ok := ParseStructuredName(rel)
		if ok {
			entry.Scope, entry.EntityID, entry.Engine, entry.Timestamp, entry.Encrypted = sc, en, eg, ts, enc
		} else {
			entry.Encrypted = strings.HasSuffix(strings.ToLower(name), ".enc")
			entry.Flags = append(entry.Flags, "malformed")
		}
		if sz == 0 {
			entry.Flags = append(entry.Flags, "incomplete")
		}
		if !entry.Encrypted {
			entry.Flags = append(entry.Flags, "unencrypted")
		}
		if m, mErr := ReadManifest(p); mErr == nil {
			entry.Manifest = m
			if m.Encrypted {
				entry.Encrypted = true
			}
		} else {
			entry.Flags = append(entry.Flags, "external")
		}
		if knownEntities != nil && entry.EntityID != "" && !knownEntities[entry.EntityID] && entry.Scope != "system" {
			entry.Flags = append(entry.Flags, "orphaned")
		}
		out = append(out, entry)
		return nil
	})
	return out
}

// ScanRemote lists configured object storage keys and parses structured names cleanly.
func ScanRemote(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID string, knownEntities map[string]bool) ([]CatalogEntry, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cfg, err := ResolveStorage(p, cipher)
	if err != nil {
		return nil, err
	}
	cli, err := newS3(ctx, cfg)
	if err != nil {
		return nil, err
	}
	in := &s3.ListObjectsV2Input{Bucket: aws.String(cfg.Bucket)}
	if strings.Trim(cfg.Prefix, "/") != "" {
		in.Prefix = aws.String(strings.Trim(cfg.Prefix, "/") + "/")
	}
	res, err := cli.ListObjectsV2(ctx, in)
	if err != nil {
		return nil, err
	}
	out := make([]CatalogEntry, 0, len(res.Contents))
	for _, obj := range res.Contents {
		key := aws.ToString(obj.Key)
		if strings.HasSuffix(key, ".manifest.json") {
			continue
		}
		sz := aws.ToInt64(obj.Size)
		entry := CatalogEntry{Location: "remote", Key: key, SizeBytes: sz}
		sc, en, eg, ts, enc, ok := ParseStructuredName(key)
		if ok {
			entry.Scope, entry.EntityID, entry.Engine, entry.Timestamp, entry.Encrypted = sc, en, eg, ts, enc
		} else {
			entry.Encrypted = strings.HasSuffix(strings.ToLower(key), ".enc")
			entry.Flags = append(entry.Flags, "malformed")
		}
		if sz == 0 {
			entry.Flags = append(entry.Flags, "incomplete")
		}
		if !entry.Encrypted {
			entry.Flags = append(entry.Flags, "unencrypted")
		}
		if knownEntities != nil && entry.EntityID != "" && !knownEntities[entry.EntityID] && entry.Scope != "system" {
			entry.Flags = append(entry.Flags, "orphaned")
		}
		out = append(out, entry)
	}
	return out, nil
}

// AnalyzeRestore computes blocking integrity failures and non-fatal warnings before any restore executes.
func AnalyzeRestore(entry CatalogEntry, archiveSHA string, targetEngine, targetVersion string, hasKey bool, freeBytes int64) RestoreReport {
	rep := RestoreReport{
		Allowed: true,
		Impact:  fmt.Sprintf("restoring %s archive (%d bytes) will overwrite target state", entry.Scope, entry.SizeBytes),
	}
	if entry.SizeBytes == 0 {
		rep.Blocks = append(rep.Blocks, "archive is empty or incomplete")
	}
	if entry.Manifest != nil && entry.Manifest.SHA256 != "" && archiveSHA != "" && !strings.EqualFold(entry.Manifest.SHA256, archiveSHA) {
		rep.Blocks = append(rep.Blocks, "checksum integrity verification failed")
	}
	if entry.Encrypted && !hasKey {
		rep.Blocks = append(rep.Blocks, "encrypted archive requires an available master encryption key")
	}
	required := entry.SizeBytes*2 + (64 << 20)
	if freeBytes > 0 && freeBytes < required {
		rep.Blocks = append(rep.Blocks, "insufficient free disk space for safe restore staging")
	}
	if targetEngine != "" && entry.Engine != "" && !strings.EqualFold(targetEngine, entry.Engine) {
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("engine mismatch between archive (%s) and target (%s)", entry.Engine, targetEngine))
	}
	if entry.Manifest != nil && entry.Manifest.MajorVersion > 0 && targetVersion != "" {
		if tm, ok := docker.ParseMajor(targetVersion); ok && tm != entry.Manifest.MajorVersion {
			rep.Warnings = append(rep.Warnings, fmt.Sprintf("major version mismatch (%d vs %d)", entry.Manifest.MajorVersion, tm))
		}
	}
	if targetEngine != "" {
		rep.Warnings = append(rep.Warnings, "destructive operation: live target data will be overwritten after a safety snapshot")
	}
	for _, fl := range entry.Flags {
		if fl == "unencrypted" || fl == "external" || fl == "orphaned" || fl == "malformed" {
			rep.Warnings = append(rep.Warnings, "archive flagged as "+fl)
		}
	}
	if len(rep.Blocks) > 0 {
		rep.Allowed = false
	}
	return rep
}

// ValidateSafeKey rejects path traversal or absolute escape in structured archive keys.
func ValidateSafeKey(key string) error {
	if strings.ContainsRune(key, '\x00') || strings.TrimSpace(key) == "" || strings.HasPrefix(key, "/") || strings.Contains(key, "\\") {
		return errors.New("invalid archive key")
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == ".." {
			return errors.New("archive key traversal denied")
		}
	}
	return nil
}
