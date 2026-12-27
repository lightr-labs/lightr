package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"

	"engine/core"
	"engine/crypto"
)

type StorageConfig struct {
	Endpoint       string `json:"endpoint,omitempty"`
	Region         string `json:"region,omitempty"`
	Bucket         string `json:"bucket"`
	Prefix         string `json:"prefix,omitempty"`
	ForcePathStyle bool   `json:"force_path_style,omitempty"`
	AccessKey      string `json:"access_key,omitempty"`
	SecretKey      string `json:"secret_key,omitempty"`
	AllowPrivateIP bool   `json:"allow_private_ip,omitempty"`
}

func ResolveStorage(p *core.Provider, cipher *crypto.Cipher) (StorageConfig, error) {
	raw := p.ConfigPlain
	if p.Encrypted && p.ConfigEnc != "" {
		pt, err := cipher.Decrypt(p.ConfigEnc, crypto.AAD("providers", "config_enc", p.ID))
		if err != nil {
			return StorageConfig{}, err
		}
		raw = pt
	}
	var cfg StorageConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return StorageConfig{}, err
	}
	if cfg.Region == "" {
		if p.Driver == "r2" {
			cfg.Region = "auto"
		} else {
			cfg.Region = "us-east-1"
		}
	}
	if p.Driver == "minio" {
		cfg.ForcePathStyle = true
	}
	return cfg, nil
}

// MaxDownloadBytes caps remote backup artifact downloads.
var MaxDownloadBytes int64 = 10 << 30 // 10 GiB

func validateObjectKey(prefix, key string) error {
	if strings.ContainsRune(key, '\x00') || strings.Contains(key, "\\") || strings.TrimSpace(key) == "" {
		return fmt.Errorf("invalid object key %q", key)
	}
	for _, seg := range strings.Split(key, "/") {
		if seg == ".." {
			return fmt.Errorf("object key traversal rejected: %q", key)
		}
	}
	p := strings.Trim(prefix, "/")
	if p != "" {
		k := strings.TrimLeft(key, "/")
		if !strings.HasPrefix(k, p+"/") {
			return fmt.Errorf("object key %q escapes configured prefix %q", key, p)
		}
	}
	return nil
}

func newS3(ctx context.Context, cfg StorageConfig) (*s3.Client, error) {
	if cfg.Endpoint != "" {
		if err := crypto.CheckURL(ctx, cfg.Endpoint, cfg.AllowPrivateIP); err != nil {
			return nil, err
		}
	}
	opts := []func(*awsconfig.LoadOptions) error{awsconfig.WithRegion(cfg.Region)}
	if cfg.AccessKey != "" || cfg.SecretKey != "" {
		opts = append(opts, awsconfig.WithCredentialsProvider(credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, "")))
	} else {
		// Disable ambient host/env/IMDS credential fallback by default.
		opts = append(opts, awsconfig.WithCredentialsProvider(aws.AnonymousCredentials{}))
	}
	ac, err := awsconfig.LoadDefaultConfig(ctx, opts...)
	if err != nil {
		return nil, err
	}
	hc := &http.Client{
		Transport:     crypto.SafeTransport(cfg.AllowPrivateIP),
		Timeout:       60 * time.Second,
		CheckRedirect: crypto.SafeCheckRedirect(cfg.AllowPrivateIP),
	}
	return s3.NewFromConfig(ac, func(o *s3.Options) {
		o.HTTPClient = hc
		if cfg.Endpoint != "" {
			o.BaseEndpoint = aws.String(strings.TrimRight(cfg.Endpoint, "/"))
		}
		o.UsePathStyle = cfg.ForcePathStyle
	}), nil
}

func joinKey(prefix, key string) string {
	p, k := strings.Trim(prefix, "/"), strings.TrimLeft(key, "/")
	if p == "" {
		return k
	}
	return p + "/" + k
}

func TestStorage(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID string) error {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	cfg, err := ResolveStorage(p, cipher)
	if err != nil {
		return err
	}
	cli, err := newS3(ctx, cfg)
	if err != nil {
		return err
	}
	if _, err := cli.HeadBucket(ctx, &s3.HeadBucketInput{Bucket: aws.String(cfg.Bucket)}); err != nil {
		return fmt.Errorf("HeadBucket: %w", err)
	}
	key := joinKey(cfg.Prefix, fmt.Sprintf(".lightr-probe-%d", time.Now().UnixNano()))
	if _, err := cli.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(cfg.Bucket), Key: aws.String(key), Body: bytes.NewReader([]byte("ok"))}); err != nil {
		return fmt.Errorf("probe PutObject: %w", err)
	}
	if _, err := cli.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(cfg.Bucket), Key: aws.String(key)}); err != nil {
		return fmt.Errorf("probe DeleteObject: %w", err)
	}
	return nil
}

func Upload(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, localPath, objectKey string) (string, int64, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return "", 0, err
	}
	cfg, err := ResolveStorage(p, cipher)
	if err != nil {
		return "", 0, err
	}
	cli, err := newS3(ctx, cfg)
	if err != nil {
		return "", 0, err
	}
	f, err := os.Open(localPath)
	if err != nil {
		return "", 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", 0, err
	}
	key := joinKey(cfg.Prefix, objectKey)
	if err := validateObjectKey(cfg.Prefix, key); err != nil {
		return "", 0, err
	}
	if _, err := cli.PutObject(ctx, &s3.PutObjectInput{Bucket: aws.String(cfg.Bucket), Key: aws.String(key), Body: f, ContentLength: aws.Int64(info.Size())}); err != nil {
		return "", 0, err
	}
	return key, info.Size(), nil
}

func Download(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, objectKey, localPath string) error {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	cfg, err := ResolveStorage(p, cipher)
	if err != nil {
		return err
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
	if err := os.MkdirAll(filepath.Dir(localPath), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(localPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	n, cErr := io.Copy(f, io.LimitReader(out.Body, MaxDownloadBytes+1))
	closeErr := f.Close()
	if cErr != nil {
		_ = os.Remove(localPath)
		return cErr
	}
	if closeErr != nil {
		_ = os.Remove(localPath)
		return closeErr
	}
	if n > MaxDownloadBytes {
		_ = os.Remove(localPath)
		return fmt.Errorf("backup download exceeds max size (%d bytes)", MaxDownloadBytes)
	}
	return nil
}

func Delete(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, objectKey string) error {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return err
	}
	cfg, err := ResolveStorage(p, cipher)
	if err != nil {
		return err
	}
	if err := validateObjectKey(cfg.Prefix, objectKey); err != nil {
		return err
	}
	cli, err := newS3(ctx, cfg)
	if err != nil {
		return err
	}
	_, err = cli.DeleteObject(ctx, &s3.DeleteObjectInput{Bucket: aws.String(cfg.Bucket), Key: aws.String(objectKey)})
	return err
}
