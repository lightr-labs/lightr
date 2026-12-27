package docker

import (
	"bufio"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"

	"github.com/moby/moby/client"

	"engine/jobs"
)

// ErrRepoMismatch indicates a webhook image override tried to leave the service's locked repository.
var ErrRepoMismatch = errors.New("image repository does not match service base repository")

var (
	validTagRe    = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	validDigestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// ImageLoader abstracts Docker image loading and tagging for zero-buffering artifact uploads.
type ImageLoader interface {
	LoadImage(ctx context.Context, r io.Reader, emit jobs.Emit) (string, error)
	TagImage(ctx context.Context, src, dst string) error
}

// BaseRepo extracts the canonical lowercase repository portion of an image reference,
// stripping any @digest or :tag while preserving registry host ports (e.g. host:5000/org/app).
func BaseRepo(ref string) string {
	s := strings.TrimSpace(ref)
	if idx := strings.IndexByte(s, '@'); idx >= 0 {
		s = s[:idx]
	}
	lastSlash := strings.LastIndexByte(s, '/')
	lastColon := strings.LastIndexByte(s, ':')
	if lastColon > lastSlash {
		s = s[:lastColon]
	}
	return strings.ToLower(strings.TrimSpace(s))
}

// MaxDecompressBytes bounds decompressed image uploads to prevent gzip bombs.
var MaxDecompressBytes int64 = 4 << 30 // 4 GiB

type limitReadCloser struct {
	r   io.Reader
	c   io.Closer
	rem int64
}

func (l *limitReadCloser) Read(p []byte) (int, error) {
	if l.rem <= 0 {
		var b [1]byte
		if n, _ := l.r.Read(b[:]); n > 0 {
			return 0, errors.New("decompressed stream exceeds maximum allowed size")
		}
		return 0, io.EOF
	}
	if int64(len(p)) > l.rem {
		p = p[:l.rem]
	}
	n, err := l.r.Read(p)
	l.rem -= int64(n)
	return n, err
}

func (l *limitReadCloser) Close() error {
	if l.c != nil {
		return l.c.Close()
	}
	return nil
}

// ResolveHookImage validates a webhook image or tag override against the service's configured
// base image repository. Any cross-repository override fails closed with ErrRepoMismatch.
func ResolveHookImage(baseImage, overrideImage, tag string) (string, error) {
	ov := strings.TrimSpace(overrideImage)
	tg := strings.TrimSpace(tag)
	base := BaseRepo(baseImage)

	if ov != "" {
		if strings.ContainsAny(ov, " \t\r\n;'\"`$|&<>") || strings.Count(ov, "@") > 1 {
			return "", errors.New("invalid characters in image reference")
		}
		if base == "" {
			return "", fmt.Errorf("%w: service has no configured base image repository", ErrRepoMismatch)
		}
		if got := BaseRepo(ov); got == "" || got != base {
			return "", fmt.Errorf("%w: got %q, allowed %q", ErrRepoMismatch, got, base)
		}
		if idx := strings.IndexByte(ov, '@'); idx >= 0 {
			if !validDigestRe.MatchString(ov[idx+1:]) {
				return "", fmt.Errorf("invalid image digest %q", ov[idx+1:])
			}
		} else {
			lastSlash := strings.LastIndexByte(ov, '/')
			lastColon := strings.LastIndexByte(ov, ':')
			if lastColon > lastSlash && !validTagRe.MatchString(ov[lastColon+1:]) {
				return "", fmt.Errorf("invalid image tag %q", ov[lastColon+1:])
			}
		}
		return ov, nil
	}
	if tg != "" {
		if base == "" {
			return "", fmt.Errorf("%w: service has no configured base image repository", ErrRepoMismatch)
		}
		if validDigestRe.MatchString(tg) {
			return base + "@" + tg, nil
		}
		if !validTagRe.MatchString(tg) {
			return "", fmt.Errorf("invalid image tag %q", tg)
		}
		return base + ":" + tg, nil
	}
	return "", nil
}

// AutoDecompress peeks the first two bytes of r to detect gzip magic bytes (0x1f 0x8b)
// and wraps it in a streaming gzip reader without buffering the whole payload in memory.
func AutoDecompress(r io.Reader) (out io.Reader, isGzip bool, closer io.Closer, err error) {
	br := bufio.NewReaderSize(r, 64*1024)
	magic, peekErr := br.Peek(2)
	if peekErr != nil && !errors.Is(peekErr, io.EOF) && !errors.Is(peekErr, bufio.ErrBufferFull) {
		return nil, false, nil, peekErr
	}
	if len(magic) == 2 && magic[0] == 0x1f && magic[1] == 0x8b {
		gz, err := gzip.NewReader(br)
		if err != nil {
			return nil, true, nil, fmt.Errorf("invalid gzip stream: %w", err)
		}
		lr := &limitReadCloser{r: gz, c: gz, rem: MaxDecompressBytes}
		return lr, true, lr, nil
	}
	return br, false, nil, nil
}

// ParseLoadedImage reads Docker ImageLoad NDJSON output line by line and extracts the
// loaded image reference or ID.
func ParseLoadedImage(r io.Reader, emit jobs.Emit) (string, error) {
	var loaded string
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 16*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev struct {
			Stream      string `json:"stream"`
			Error       string `json:"error"`
			ErrorDetail struct {
				Message string `json:"message"`
			} `json:"errorDetail"`
		}
		if json.Unmarshal([]byte(line), &ev) != nil {
			continue
		}
		if ev.Error != "" {
			return "", errors.New(ev.Error)
		}
		if ev.ErrorDetail.Message != "" {
			return "", errors.New(ev.ErrorDetail.Message)
		}
		msg := strings.TrimSpace(ev.Stream)
		if msg != "" && emit != nil {
			emit("stdout", "[stage:upload] "+msg)
		}
		if after, ok := strings.CutPrefix(msg, "Loaded image: "); ok {
			loaded = strings.TrimSpace(after)
		} else if after, ok := strings.CutPrefix(msg, "Loaded image ID: "); ok && loaded == "" {
			loaded = strings.TrimSpace(after)
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	if loaded == "" {
		return "", errors.New("docker image load did not report a loaded image reference")
	}
	return loaded, nil
}

// LoadImage streams a docker-save tarball directly into Docker Engine ImageLoad.
func (c *Client) LoadImage(ctx context.Context, r io.Reader, emit jobs.Emit) (string, error) {
	resp, err := c.cli.ImageLoad(ctx, r, client.ImageLoadWithQuiet(false))
	if err != nil {
		return "", err
	}
	defer resp.Close()
	return ParseLoadedImage(resp, emit)
}

// TagImage applies target tag to an existing image source reference.
func (c *Client) TagImage(ctx context.Context, src, dst string) error {
	_, err := c.cli.ImageTag(ctx, client.ImageTagOptions{Source: src, Target: dst})
	return err
}
