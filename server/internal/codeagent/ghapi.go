package codeagent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// gh is a minimal GitHub REST v3 client: just the few calls codeagent needs
// (create issue, comment, read the issue timeline for a linked PR, close an
// issue, open a PR). The token is the person's own GitHub OAuth token from
// internal/connector — no separate app credential.
type gh struct {
	HTTP    *http.Client
	BaseURL string // default https://api.github.com
	Token   string
}

func newGH(httpClient *http.Client, baseURL, token string) *gh {
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 20 * time.Second}
	}
	if baseURL == "" {
		baseURL = "https://api.github.com"
	}
	return &gh{HTTP: httpClient, BaseURL: strings.TrimRight(baseURL, "/"), Token: token}
}

func (g *gh) do(ctx context.Context, method, path string, body any, out any) error {
	var r io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		r = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, g.BaseURL+path, r)
	if err != nil {
		return redact.Secret(err, g.Token)
	}
	req.Header.Set("Authorization", "Bearer "+g.Token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := g.HTTP.Do(req)
	if err != nil {
		return redact.Secret(err, g.Token)
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("github: нет доступа (HTTP %d) — переподключи GitHub", resp.StatusCode)
	}
	if resp.StatusCode == http.StatusNotFound {
		return fmt.Errorf("github: репозиторий не найден или нет доступа (HTTP 404)")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("github: HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(b)))
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

type ghIssue struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
	Title   string `json:"title"`
}

func (g *gh) createIssue(ctx context.Context, repo, title, body string) (ghIssue, error) {
	var out ghIssue
	err := g.do(ctx, http.MethodPost, "/repos/"+repo+"/issues", map[string]string{"title": title, "body": body}, &out)
	return out, err
}

func (g *gh) comment(ctx context.Context, repo string, issue int, body string) error {
	return g.do(ctx, http.MethodPost, fmt.Sprintf("/repos/%s/issues/%d/comments", repo, issue), map[string]string{"body": body}, nil)
}

func (g *gh) closeIssue(ctx context.Context, repo string, issue int) error {
	return g.do(ctx, http.MethodPatch, fmt.Sprintf("/repos/%s/issues/%d", repo, issue), map[string]string{"state": "closed"}, nil)
}

// linkedPR is a pull request GitHub's own cross-reference tracking found for
// an issue — the normal "Development" sidebar mechanism, read through the
// issue timeline API.
type linkedPR struct {
	Number  int
	HTMLURL string
	Title   string
	State   string
}

func (g *gh) linkedPR(ctx context.Context, repo string, issue int) (linkedPR, bool, error) {
	var events []struct {
		Event  string `json:"event"`
		Source struct {
			Type  string `json:"type"`
			Issue struct {
				Number      int    `json:"number"`
				HTMLURL     string `json:"html_url"`
				Title       string `json:"title"`
				State       string `json:"state"`
				PullRequest any    `json:"pull_request"`
			} `json:"issue"`
		} `json:"source"`
	}
	if err := g.do(ctx, http.MethodGet, fmt.Sprintf("/repos/%s/issues/%d/timeline?per_page=100", repo, issue), nil, &events); err != nil {
		return linkedPR{}, false, err
	}
	for _, e := range events {
		if e.Event != "cross-referenced" || e.Source.Type != "issue" || e.Source.Issue.PullRequest == nil {
			continue
		}
		s := e.Source.Issue
		return linkedPR{Number: s.Number, HTMLURL: s.HTMLURL, Title: s.Title, State: s.State}, true, nil
	}
	return linkedPR{}, false, nil
}

type ghPR struct {
	Number  int    `json:"number"`
	HTMLURL string `json:"html_url"`
}

// createPR opens a pull request from head into base (usually the repo's
// default branch; GitHub defaults to it when base is empty is NOT supported
// by the API, so callers must pass it).
func (g *gh) createPR(ctx context.Context, repo, head, base, title, body string) (ghPR, error) {
	var out ghPR
	err := g.do(ctx, http.MethodPost, "/repos/"+repo+"/pulls", map[string]string{"head": head, "base": base, "title": title, "body": body}, &out)
	return out, err
}

func (g *gh) repoInfo(ctx context.Context, repo string) (private bool, defaultBranch string, err error) {
	var out struct {
		Private       bool   `json:"private"`
		DefaultBranch string `json:"default_branch"`
	}
	if err := g.do(ctx, http.MethodGet, "/repos/"+repo, nil, &out); err != nil {
		return false, "", err
	}
	if out.DefaultBranch == "" {
		out.DefaultBranch = "main"
	}
	return out.Private, out.DefaultBranch, nil
}

func (g *gh) defaultBranch(ctx context.Context, repo string) (string, error) {
	_, db, err := g.repoInfo(ctx, repo)
	return db, err
}

// OpenPR opens a pull request from branch into repo's default branch — used
// by internal/app once a desktop-mode diff is pushed (ConfirmPush /
// code_task_push). httpClient/baseURL may be zero-valued to use the real
// GitHub API; tests pass an httptest server.
func OpenPR(ctx context.Context, httpClient *http.Client, baseURL, token, repo, branch, title, body string) (string, error) {
	g := newGH(httpClient, baseURL, token)
	base, err := g.defaultBranch(ctx, repo)
	if err != nil {
		return "", err
	}
	pr, err := g.createPR(ctx, repo, branch, base, title, body)
	if err != nil {
		return "", err
	}
	return pr.HTMLURL, nil
}

// ParseGitHubRemote turns a git remote URL (SSH or HTTPS) into "owner/repo".
func ParseGitHubRemote(remote string) (string, error) {
	remote = strings.TrimSpace(remote)
	remote = strings.TrimSuffix(remote, ".git")
	switch {
	case strings.HasPrefix(remote, "git@github.com:"):
		return strings.TrimPrefix(remote, "git@github.com:"), nil
	case strings.HasPrefix(remote, "https://github.com/"), strings.HasPrefix(remote, "http://github.com/"):
		u, err := url.Parse(remote)
		if err != nil {
			return "", err
		}
		return strings.TrimPrefix(u.Path, "/"), nil
	}
	return "", fmt.Errorf("не похоже на GitHub-репозиторий: %q", remote)
}
