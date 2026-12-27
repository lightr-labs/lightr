package git

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"engine/core"
	"engine/crypto"
)

var validGHRepoRe = regexp.MustCompile(`^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$`)

const maxGitJSONBytes = 4 << 20 // 4 MiB cap

func safeGitHTTPClient() *http.Client {
	return &http.Client{
		Timeout:       15 * time.Second,
		Transport:     crypto.SafeTransport(false),
		CheckRedirect: crypto.SafeCheckRedirect(false),
	}
}

type Repo struct {
	FullName      string `json:"full_name"`
	CloneURL      string `json:"clone_url"`
	DefaultBranch string `json:"default_branch"`
	Private       bool   `json:"private"`
	UpdatedAt     string `json:"updated_at,omitempty"`
}

func formatGitHTTPError(provider string, status int, body []byte) error {
	switch status {
	case http.StatusUnauthorized:
		return fmt.Errorf("%s authentication failed (401): token may be expired or invalid", provider)
	case http.StatusForbidden:
		if strings.Contains(strings.ToLower(string(body)), "rate limit") {
			return fmt.Errorf("%s rate limit exceeded (403): retry shortly", provider)
		}
		return fmt.Errorf("%s access denied (403): check repository permissions and scopes", provider)
	case http.StatusTooManyRequests:
		return fmt.Errorf("%s rate limit exceeded (429): retry shortly", provider)
	default:
		return fmt.Errorf("%s API error %d", provider, status)
	}
}

func normalizeRepoSlug(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimSuffix(s, ".git")
	if strings.Contains(s, "://") {
		if u, err := url.Parse(s); err == nil {
			s = strings.Trim(u.Path, "/")
		}
	}
	return s
}

func ListRepos(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID string) ([]Repo, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	cfg, err := ResolveConfig(p, cipher)
	if err != nil {
		return nil, err
	}
	cli := safeGitHTTPClient()
	switch strings.ToLower(strings.TrimSpace(p.Driver)) {
	case "github", "github_pat":
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			base = "https://api.github.com"
		}
		if err := crypto.CheckURL(ctx, base, false); err != nil {
			return nil, fmt.Errorf("invalid github base_url: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/user/repos?per_page=100&sort=updated", nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if cfg.Secret != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("github", resp.StatusCode, body)
		}
		var raw []struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
			UpdatedAt     string `json:"updated_at"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw))
		for _, r := range raw {
			out = append(out, Repo{
				FullName:      r.FullName,
				CloneURL:      r.CloneURL,
				DefaultBranch: r.DefaultBranch,
				Private:       r.Private,
				UpdatedAt:     r.UpdatedAt,
			})
		}
		return out, nil

	case "gitlab":
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			base = "https://gitlab.com"
		}
		if err := crypto.CheckURL(ctx, base, false); err != nil {
			return nil, fmt.Errorf("invalid gitlab base_url: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v4/projects?membership=true&per_page=100&order_by=last_activity_at", nil)
		if err != nil {
			return nil, err
		}
		if cfg.Secret != "" {
			req.Header.Set("PRIVATE-TOKEN", cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("gitlab", resp.StatusCode, body)
		}
		var raw []struct {
			Path         string `json:"path_with_namespace"`
			HTTPURL      string `json:"http_url_to_repo"`
			Branch       string `json:"default_branch"`
			Visibility   string `json:"visibility"`
			LastActivity string `json:"last_activity_at"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw))
		for _, r := range raw {
			out = append(out, Repo{
				FullName:      r.Path,
				CloneURL:      r.HTTPURL,
				DefaultBranch: r.Branch,
				Private:       r.Visibility != "public",
				UpdatedAt:     r.LastActivity,
			})
		}
		return out, nil

	case "gitea":
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			return nil, fmt.Errorf("gitea base_url is required")
		}
		if err := crypto.CheckURL(ctx, base, false); err != nil {
			return nil, fmt.Errorf("invalid gitea base_url: %w", err)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/user/repos?limit=100", nil)
		if err != nil {
			return nil, err
		}
		if cfg.Secret != "" {
			req.Header.Set("Authorization", "token "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("gitea", resp.StatusCode, body)
		}
		var raw []struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
			UpdatedAt     string `json:"updated_at"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw))
		for _, r := range raw {
			out = append(out, Repo{
				FullName:      r.FullName,
				CloneURL:      r.CloneURL,
				DefaultBranch: r.DefaultBranch,
				Private:       r.Private,
				UpdatedAt:     r.UpdatedAt,
			})
		}
		return out, nil

	case "bitbucket":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.bitbucket.org/2.0/repositories?role=member&pagelen=100", nil)
		if err != nil {
			return nil, err
		}
		if cfg.Username != "" && cfg.Secret != "" {
			req.SetBasicAuth(cfg.Username, cfg.Secret)
		} else if cfg.Secret != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("bitbucket", resp.StatusCode, body)
		}
		var raw struct {
			Values []struct {
				FullName  string `json:"full_name"`
				IsPrivate bool   `json:"is_private"`
				UpdatedOn string `json:"updated_on"`
				MainBranch struct {
					Name string `json:"name"`
				} `json:"mainbranch"`
				Links struct {
					Clone []struct {
						Name string `json:"name"`
						Href string `json:"href"`
					} `json:"clone"`
				} `json:"links"`
			} `json:"values"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw.Values))
		for _, r := range raw.Values {
			cloneURL := ""
			for _, cl := range r.Links.Clone {
				if cl.Name == "https" {
					cloneURL = cl.Href
					break
				}
			}
			out = append(out, Repo{
				FullName:      r.FullName,
				CloneURL:      cloneURL,
				DefaultBranch: r.MainBranch.Name,
				Private:       r.IsPrivate,
				UpdatedAt:     r.UpdatedOn,
			})
		}
		return out, nil

	default:
		return []Repo{}, nil
	}
}

func ListBranches(ctx context.Context, db *core.DB, cipher *crypto.Cipher, providerID, repo string) ([]string, error) {
	p, err := db.GetProvider(ctx, providerID)
	if err != nil {
		return nil, err
	}
	slug := normalizeRepoSlug(repo)
	if slug == "" {
		return []string{}, nil
	}
	cfg, err := ResolveConfig(p, cipher)
	if err != nil {
		return nil, err
	}
	cli := safeGitHTTPClient()
	switch strings.ToLower(strings.TrimSpace(p.Driver)) {
	case "github", "github_pat":
		if !validGHRepoRe.MatchString(slug) {
			return nil, fmt.Errorf("invalid repository slug %q", slug)
		}
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			base = "https://api.github.com"
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/repos/%s/branches?per_page=100", base, slug), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if cfg.Secret != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("github", resp.StatusCode, body)
		}
		var raw []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(raw))
		for _, b := range raw {
			out = append(out, b.Name)
		}
		return out, nil

	case "gitlab":
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			base = "https://gitlab.com"
		}
		if err := crypto.CheckURL(ctx, base, false); err != nil {
			return nil, fmt.Errorf("invalid gitlab base_url: %w", err)
		}
		enc := url.PathEscape(slug)
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v4/projects/%s/repository/branches?per_page=100", base, enc), nil)
		if err != nil {
			return nil, err
		}
		if cfg.Secret != "" {
			req.Header.Set("PRIVATE-TOKEN", cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("gitlab", resp.StatusCode, body)
		}
		var raw []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(raw))
		for _, b := range raw {
			out = append(out, b.Name)
		}
		return out, nil

	case "gitea":
		if !validGHRepoRe.MatchString(slug) {
			return nil, fmt.Errorf("invalid repository slug %q", slug)
		}
		base := strings.TrimRight(cfg.BaseURL, "/")
		if base == "" {
			return nil, fmt.Errorf("gitea base_url is required")
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("%s/api/v1/repos/%s/branches?limit=100", base, slug), nil)
		if err != nil {
			return nil, err
		}
		if cfg.Secret != "" {
			req.Header.Set("Authorization", "token "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("gitea", resp.StatusCode, body)
		}
		var raw []struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(raw))
		for _, b := range raw {
			out = append(out, b.Name)
		}
		return out, nil

	case "bitbucket":
		if !validGHRepoRe.MatchString(slug) {
			return nil, fmt.Errorf("invalid repository slug %q", slug)
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.bitbucket.org/2.0/repositories/%s/refs/branches?pagelen=100", slug), nil)
		if err != nil {
			return nil, err
		}
		if cfg.Username != "" && cfg.Secret != "" {
			req.SetBasicAuth(cfg.Username, cfg.Secret)
		} else if cfg.Secret != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Secret)
		}
		resp, err := cli.Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(io.LimitReader(resp.Body, maxGitJSONBytes))
		if err != nil {
			return nil, err
		}
		if resp.StatusCode >= 300 {
			return nil, formatGitHTTPError("bitbucket", resp.StatusCode, body)
		}
		var raw struct {
			Values []struct {
				Name string `json:"name"`
			} `json:"values"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(raw.Values))
		for _, b := range raw.Values {
			out = append(out, b.Name)
		}
		return out, nil

	default:
		return []string{"main"}, nil
	}
}
