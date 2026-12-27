package git

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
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
	switch p.Driver {
	case "github_pat":
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://api.github.com/user/repos?per_page=100&sort=updated", nil)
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
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("github API %d", resp.StatusCode)
		}
		var raw []struct {
			FullName      string `json:"full_name"`
			CloneURL      string `json:"clone_url"`
			DefaultBranch string `json:"default_branch"`
			Private       bool   `json:"private"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxGitJSONBytes)).Decode(&raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw))
		for _, r := range raw {
			out = append(out, Repo{FullName: r.FullName, CloneURL: r.CloneURL, DefaultBranch: r.DefaultBranch, Private: r.Private})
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
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v4/projects?membership=true&per_page=100", nil)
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
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("gitlab API %d", resp.StatusCode)
		}
		var raw []struct {
			Path       string `json:"path_with_namespace"`
			HTTPURL    string `json:"http_url_to_repo"`
			Branch     string `json:"default_branch"`
			Visibility string `json:"visibility"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxGitJSONBytes)).Decode(&raw); err != nil {
			return nil, err
		}
		out := make([]Repo, 0, len(raw))
		for _, r := range raw {
			out = append(out, Repo{FullName: r.Path, CloneURL: r.HTTPURL, DefaultBranch: r.Branch, Private: r.Visibility != "public"})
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
	if p.Driver == "github_pat" && strings.Contains(repo, "/") {
		if !validGHRepoRe.MatchString(strings.TrimSpace(repo)) {
			return nil, fmt.Errorf("invalid repository slug %q", repo)
		}
		cfg, err := ResolveConfig(p, cipher)
		if err != nil {
			return nil, err
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("https://api.github.com/repos/%s/branches?per_page=100", strings.TrimSpace(repo)), nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("Accept", "application/vnd.github+json")
		if cfg.Secret != "" {
			req.Header.Set("Authorization", "Bearer "+cfg.Secret)
		}
		resp, err := safeGitHTTPClient().Do(req)
		if err != nil {
			return nil, err
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 300 {
			return nil, fmt.Errorf("github branches %d", resp.StatusCode)
		}
		var raw []struct {
			Name string `json:"name"`
		}
		if err := json.NewDecoder(io.LimitReader(resp.Body, maxGitJSONBytes)).Decode(&raw); err != nil {
			return nil, err
		}
		out := make([]string, 0, len(raw))
		for _, b := range raw {
			out = append(out, b.Name)
		}
		return out, nil
	}
	return []string{"main"}, nil
}
