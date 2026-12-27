package backup

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"engine/core"
	"engine/crypto"
)

const (
	SettingSystemPolicy = "system_backup_policy"
	SettingSystemIndex  = "system_backup_index"
)

// SystemPolicy holds platform-owner scheduling, target, verification, and FIFO retention settings.
type SystemPolicy struct {
	Enabled        bool   `json:"enabled"`
	Cron           string `json:"cron"`
	Timezone       string `json:"timezone"`
	Target         string `json:"target"` // local | remote | both
	ProviderID     string `json:"provider_id,omitempty"`
	VerifyAfter    bool   `json:"verify_after"`
	RetentionCount int    `json:"retention_count"`
	MaxAgeDays     int    `json:"max_age_days"`
	PassphraseEnc  string `json:"-"`
	HasPassphrase  bool   `json:"has_passphrase"`
}

// SystemEntry records one saved full-system backup inside the persistent chronological index.
type SystemEntry struct {
	ID            string   `json:"id"`
	Key           string   `json:"key"`
	RemoteKey     string   `json:"remote_key,omitempty"`
	Location      string   `json:"location"` // local | remote | both
	ProviderID    string   `json:"provider_id,omitempty"`
	CreatedAt     string   `json:"created_at"`
	DurationMS    int64    `json:"duration_ms"`
	SizeBytes     int64    `json:"size_bytes"`
	SHA256        string   `json:"sha256"`
	PayloadSHA256 string   `json:"payload_sha256"`
	Encrypted     bool     `json:"encrypted"`
	Verified      bool     `json:"verified"`
	Trigger       string   `json:"trigger"` // cron | manual
	Pinned        bool     `json:"pinned"`
	ServiceCount  int      `json:"service_count"`
	SchemaVersion int      `json:"schema_version"`
	EngineVersion string   `json:"engine_version"`
	Arch          string   `json:"arch"`
	Domains       []string `json:"domains,omitempty"`
}

// SystemTimeline summarizes full-system backup health, schedule timing, capacity, and history.
type SystemTimeline struct {
	TotalCount     int           `json:"total_count"`
	RetentionLimit int           `json:"retention_limit"`
	LatestAt       string        `json:"latest_at,omitempty"`
	LatestStatus   string        `json:"latest_status,omitempty"`
	PreviousAt     string        `json:"previous_at,omitempty"`
	NextRunAt      string        `json:"next_run_at,omitempty"`
	TotalBytes     int64         `json:"total_bytes"`
	Entries        []SystemEntry `json:"entries"`
}

func DefaultSystemPolicy() SystemPolicy {
	return SystemPolicy{
		Enabled:        false,
		Cron:           "0 3 * * *",
		Timezone:       "UTC",
		Target:         "local",
		VerifyAfter:    true,
		RetentionCount: 7,
		MaxAgeDays:     0,
	}
}

func ValidateSystemPolicy(p *SystemPolicy) error {
	if p.Timezone == "" {
		p.Timezone = "UTC"
	}
	if _, err := time.LoadLocation(p.Timezone); err != nil {
		return fmt.Errorf("invalid timezone %q", p.Timezone)
	}
	if p.Target == "" {
		p.Target = "local"
	}
	if p.Target != "local" && p.Target != "remote" && p.Target != "both" {
		return errors.New("target must be local, remote, or both")
	}
	if p.Cron == "" {
		p.Cron = "0 3 * * *"
	}
	if len(strings.Fields(p.Cron)) != 5 {
		return errors.New("cron expression must have 5 fields")
	}
	if p.RetentionCount < 1 {
		p.RetentionCount = 1
	}
	if p.MaxAgeDays < 0 {
		return errors.New("max_age_days must be non-negative")
	}
	if (p.Target == "remote" || p.Target == "both") && strings.TrimSpace(p.ProviderID) == "" {
		return errors.New("provider_id is required for remote storage target")
	}
	return nil
}

func LoadSystemPolicy(ctx context.Context, db *core.DB) SystemPolicy {
	p := DefaultSystemPolicy()
	if db == nil {
		return p
	}
	if st, err := db.GetSetting(ctx, SettingSystemPolicy); err == nil && strings.TrimSpace(st.Value) != "" {
		var raw struct {
			SystemPolicy
			PassphraseEnc string `json:"passphrase_enc"`
		}
		if json.Unmarshal([]byte(st.Value), &raw) == nil {
			p = raw.SystemPolicy
			p.PassphraseEnc = raw.PassphraseEnc
			p.HasPassphrase = raw.PassphraseEnc != ""
		}
	}
	return p
}

func SaveSystemPolicy(ctx context.Context, db *core.DB, p SystemPolicy) (SystemPolicy, error) {
	if err := ValidateSystemPolicy(&p); err != nil {
		return p, err
	}
	p.HasPassphrase = p.PassphraseEnc != ""
	type stored struct {
		SystemPolicy
		PassphraseEnc string `json:"passphrase_enc,omitempty"`
	}
	b, err := json.Marshal(stored{SystemPolicy: p, PassphraseEnc: p.PassphraseEnc})
	if err != nil {
		return p, err
	}
	if _, err := db.SetSetting(ctx, SettingSystemPolicy, string(b)); err != nil {
		return p, err
	}
	return p, nil
}

func LoadSystemIndex(ctx context.Context, db *core.DB) []SystemEntry {
	out := []SystemEntry{}
	if db == nil {
		return out
	}
	if st, err := db.GetSetting(ctx, SettingSystemIndex); err == nil && strings.TrimSpace(st.Value) != "" {
		_ = json.Unmarshal([]byte(st.Value), &out)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func SaveSystemIndex(ctx context.Context, db *core.DB, entries []SystemEntry) error {
	sort.Slice(entries, func(i, j int) bool { return entries[i].CreatedAt > entries[j].CreatedAt })
	b, err := json.Marshal(entries)
	if err != nil {
		return err
	}
	_, err = db.SetSetting(ctx, SettingSystemIndex, string(b))
	return err
}

func BuildSystemTimeline(entries []SystemEntry, pol SystemPolicy, nextRun string) SystemTimeline {
	sorted := make([]SystemEntry, len(entries))
	copy(sorted, entries)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].CreatedAt > sorted[j].CreatedAt })
	tl := SystemTimeline{
		TotalCount:     len(sorted),
		RetentionLimit: pol.RetentionCount,
		NextRunAt:      nextRun,
		Entries:        sorted,
	}
	for _, e := range sorted {
		tl.TotalBytes += e.SizeBytes
	}
	if len(sorted) > 0 {
		tl.LatestAt = sorted[0].CreatedAt
		if sorted[0].Verified {
			tl.LatestStatus = "verified"
		} else {
			tl.LatestStatus = "completed"
		}
	}
	if len(sorted) > 1 {
		tl.PreviousAt = sorted[1].CreatedAt
	}
	return tl
}

// ApplySystemRetention executes strict verify-before-prune FIFO retention while protecting
// pinned snapshots, the last remaining verified healthy backup, and metadata on remote delete failure.
func ApplySystemRetention(ctx context.Context, db *core.DB, cipher *crypto.Cipher, backupsDir string, pol SystemPolicy, newlyVerified bool) (kept []SystemEntry, deleted []string, firstErr error) {
	entries := LoadSystemIndex(ctx, db)
	if !newlyVerified || len(entries) <= 1 {
		return entries, nil, nil
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].CreatedAt < entries[j].CreatedAt }) // oldest first for FIFO

	verifiedCount := 0
	for _, e := range entries {
		if e.Verified {
			verifiedCount++
		}
	}
	now := time.Now().UTC()
	var remain []SystemEntry
	currentCount := len(entries)

	for _, e := range entries {
		shouldDelete := false
		if pol.RetentionCount > 0 && currentCount > pol.RetentionCount {
			shouldDelete = true
		}
		if !shouldDelete && pol.MaxAgeDays > 0 {
			if ts, err := time.Parse(time.RFC3339, e.CreatedAt); err == nil {
				if now.Sub(ts) > time.Duration(pol.MaxAgeDays)*24*time.Hour {
					shouldDelete = true
				}
			}
		}
		if !shouldDelete || e.Pinned || (e.Verified && verifiedCount <= 1) {
			remain = append(remain, e)
			continue
		}
		// Never remove index metadata if remote deletion fails.
		if e.RemoteKey != "" && e.ProviderID != "" {
			if err := Delete(ctx, db, cipher, e.ProviderID, e.RemoteKey); err != nil {
				if firstErr == nil {
					firstErr = err
				}
				remain = append(remain, e)
				continue
			}
		}
		if backupsDir != "" && e.Key != "" {
			localPath := filepath.Join(backupsDir, e.Key)
			_ = os.Remove(localPath)
			_ = os.Remove(localPath + ".manifest.json")
		}
		deleted = append(deleted, e.ID)
		currentCount--
		if e.Verified {
			verifiedCount--
		}
	}
	_ = SaveSystemIndex(ctx, db, remain)
	sort.Slice(remain, func(i, j int) bool { return remain[i].CreatedAt > remain[j].CreatedAt })
	return remain, deleted, firstErr
}

// DiscoverRemoteDirect lists full-system backups using temporary SSRF-checked object storage credentials.
func DiscoverRemoteDirect(ctx context.Context, cfg StorageConfig) ([]CatalogEntry, error) {
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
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
	var out []CatalogEntry
	for _, obj := range res.Contents {
		key := aws.ToString(obj.Key)
		if strings.HasSuffix(key, ".manifest.json") {
			continue
		}
		sc, en, eg, ts, enc, ok := ParseStructuredName(key)
		if !ok || sc != "system" {
			continue
		}
		out = append(out, CatalogEntry{
			Location:  "remote",
			Key:       key,
			Scope:     sc,
			EntityID:  en,
			Engine:    eg,
			Timestamp: ts,
			Encrypted: enc,
			SizeBytes: aws.ToInt64(obj.Size),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Timestamp > out[j].Timestamp })
	return out, nil
}

// DownloadRemoteDirect downloads one archive using temporary SSRF-checked object storage credentials.
func DownloadRemoteDirect(ctx context.Context, cfg StorageConfig, objectKey, dstPath string) error {
	if cfg.Region == "" {
		cfg.Region = "us-east-1"
	}
	if err := validateObjectKey(cfg.Prefix, objectKey); err != nil {
		return err
	}
	cli, err := newS3(ctx, cfg)
	if err != nil {
		return err
	}
	out, err := cli.GetObject(ctx, &s3.GetObjectInput{Bucket: aws.String(cfg.Bucket), Key: aws.String(objectKey)})
	if err != nil {
		return err
	}
	defer out.Body.Close()
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, cErr := io.Copy(f, io.LimitReader(out.Body, MaxDownloadBytes+1))
	_ = f.Close()
	if cErr != nil || n > MaxDownloadBytes {
		_ = os.Remove(dstPath)
		if cErr != nil {
			return cErr
		}
		return fmt.Errorf("download exceeds maximum allowed size")
	}
	return nil
}
