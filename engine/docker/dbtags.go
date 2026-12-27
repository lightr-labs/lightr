package docker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const dbTagCacheTTL = 18 * time.Hour

var (
	regMu         sync.RWMutex
	regCache      map[string][]string
	regCacheUntil time.Time
	regTransport  http.RoundTripper

	cleanStdTagRe = regexp.MustCompile(`^(\d+)(?:\.(\d+))?$`)
	cleanPGVecRe  = regexp.MustCompile(`^pg(\d+)$`)
)

// SetRegistryTransport overrides the outbound transport used for tag resolution (used in tests).
func SetRegistryTransport(rt http.RoundTripper) {
	regMu.Lock()
	regTransport = rt
	regCache = nil
	regCacheUntil = time.Time{}
	regMu.Unlock()
}

func dockerHubRepo(image string) string {
	if strings.Contains(image, "/") {
		return image
	}
	return "library/" + image
}

func parseVersionParts(tag string) (major, minor int, ok bool) {
	s := strings.ToLower(strings.TrimSpace(tag))
	if m := cleanPGVecRe.FindStringSubmatch(s); len(m) == 2 {
		maj, err := strconv.Atoi(m[1])
		return maj, 0, err == nil && maj >= 14
	}
	if m := cleanStdTagRe.FindStringSubmatch(s); len(m) == 3 {
		maj, err := strconv.Atoi(m[1])
		if err != nil {
			return 0, 0, false
		}
		min := 0
		if m[2] != "" {
			min, _ = strconv.Atoi(m[2])
		}
		return maj, min, true
	}
	return 0, 0, false
}

// FilterOfficialDBTags keeps strictly clean, stable, non-Alpine release tags sorted newest first.
func FilterOfficialDBTags(engine string, rawTags []string, minMajor int, maxCount int) []string {
	if maxCount <= 0 {
		maxCount = 5
	}
	eng := strings.ToLower(strings.TrimSpace(engine))
	seen := make(map[string]struct{})
	type cand struct {
		tag   string
		major int
		minor int
	}
	var cands []cand
	for _, raw := range rawTags {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t == "" || strings.Contains(t, "alpine") || strings.Contains(t, "rc") ||
			strings.Contains(t, "beta") || strings.Contains(t, "alpha") || strings.Contains(t, "dev") {
			continue
		}
		if eng == "pgvector" {
			if !cleanPGVecRe.MatchString(t) {
				continue
			}
		} else {
			if !cleanStdTagRe.MatchString(t) {
				continue
			}
		}
		maj, min, ok := parseVersionParts(t)
		if !ok || maj < minMajor {
			continue
		}
		if _, dup := seen[t]; dup {
			continue
		}
		seen[t] = struct{}{}
		cands = append(cands, cand{tag: t, major: maj, minor: min})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].major != cands[j].major {
			return cands[i].major > cands[j].major
		}
		if cands[i].minor != cands[j].minor {
			return cands[i].minor > cands[j].minor
		}
		return len(cands[i].tag) < len(cands[j].tag)
	})
	if len(cands) > maxCount {
		cands = cands[:maxCount]
	}
	out := make([]string, 0, len(cands))
	for _, c := range cands {
		out = append(out, c.tag)
	}
	return out
}

func minMajorForEngine(engine string) int {
	switch engine {
	case "postgres", "pgvector":
		return 15
	case "mysql":
		return 8
	case "mariadb":
		return 10
	case "redis":
		return 7
	case "valkey":
		return 8
	case "mongo":
		return 7
	case "clickhouse":
		return 25
	default:
		return 1
	}
}

func fetchRepoTags(ctx context.Context, image string, rt http.RoundTripper) []string {
	c, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	url := "https://hub.docker.com/v2/repositories/" + dockerHubRepo(image) + "/tags?page_size=100&ordering=last_updated"
	req, err := http.NewRequestWithContext(c, http.MethodGet, url, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Accept", "application/json")
	cli := &http.Client{Timeout: 4 * time.Second}
	if rt != nil {
		cli.Transport = rt
	}
	resp, err := cli.Do(req)
	if err != nil || resp.StatusCode != http.StatusOK {
		if resp != nil {
			_ = resp.Body.Close()
		}
		return nil
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return nil
	}
	var parsed struct {
		Results []struct {
			Name string `json:"name"`
		} `json:"results"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil
	}
	tags := make([]string, 0, len(parsed.Results))
	for _, r := range parsed.Results {
		tags = append(tags, r.Name)
	}
	return tags
}

// ListDBEnginesLive returns the database engine catalog enriched with cached official
// registry tags (18h TTL) and falling back cleanly to up-to-date non-Alpine defaults.
func ListDBEnginesLive(ctx context.Context) []DBEngine {
	base := ListDBEngines()
	regMu.RLock()
	cached := regCache
	valid := time.Now().Before(regCacheUntil) && len(cached) > 0
	rt := regTransport
	regMu.RUnlock()

	if !valid {
		next := make(map[string][]string, len(base))
		for _, eng := range base {
			raw := fetchRepoTags(ctx, eng.Image, rt)
			if len(raw) == 0 {
				continue
			}
			filtered := FilterOfficialDBTags(eng.Name, raw, minMajorForEngine(eng.Name), 6)
			if len(filtered) > 0 {
				// Keep fallback major tags merged cleanly only if missing, ensuring floor stability.
				if eng.Name == "mysql" {
					// Never re-introduce EOL 8.0 as a live recommendation.
					clean := filtered[:0]
					for _, t := range filtered {
						if t != "8.0" {
							clean = append(clean, t)
						}
					}
					filtered = clean
				}
				if len(filtered) > 0 {
					next[eng.Name] = filtered
				}
			}
		}
		regMu.Lock()
		regCache = next
		regCacheUntil = time.Now().Add(dbTagCacheTTL)
		cached = next
		regMu.Unlock()
	}

	out := make([]DBEngine, 0, len(base))
	for _, eng := range base {
		cp := eng
		if tags := cached[eng.Name]; len(tags) > 0 {
			cp.SupportedVersions = tags
			cp.DefaultVer = tags[0]
		}
		cp.VolumePath = DBVolumePath(cp.Name, cp.DefaultVer)
		out = append(out, cp)
	}
	return out
}
