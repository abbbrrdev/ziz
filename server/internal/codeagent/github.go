package codeagent

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

// GitHubRunner runs a task by creating a GitHub issue and mentioning the
// agent (@codex / @claude / @cursor) — their own GitHub integration (not
// Ziz) does the actual work and opens the PR. Ziz only watches for it.
type GitHubRunner struct {
	Store *Store
	// Token returns the owner's GitHub OAuth access token (already
	// refreshed if needed) — internal/connector, connector name "github".
	Token func(ctx context.Context, owner string) (string, error)
	HTTP  *http.Client
	// BaseURL overrides https://api.github.com — tests point it at an httptest server.
	BaseURL string
	// Notify is called whenever a background Poll resolves a task (PR found
	// or gave up waiting) — the caller tells the person in chat.
	Notify func(Row)
	Now    func() time.Time
	// StaleAfter is how long with no linked PR before Status adds an
	// "is the agent even connected?" hint. Default 15 minutes.
	StaleAfter time.Duration
}

func (r *GitHubRunner) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r *GitHubRunner) staleAfter() time.Duration {
	if r.StaleAfter > 0 {
		return r.StaleAfter
	}
	return 15 * time.Minute
}

func (r *GitHubRunner) client(token string) *gh { return newGH(r.HTTP, r.BaseURL, token) }

// RepoPublic reports whether repo is publicly visible — used to warn before
// a task's text goes into an issue anyone can read.
func (r *GitHubRunner) RepoPublic(ctx context.Context, owner, repo string) (bool, error) {
	repo, err := splitRepo(repo)
	if err != nil {
		return false, err
	}
	token, err := r.Token(ctx, owner)
	if err != nil {
		return false, err
	}
	private, _, err := r.client(token).repoInfo(ctx, repo)
	if err != nil {
		return false, err
	}
	return !private, nil
}

func splitRepo(repo string) (string, error) {
	repo = strings.TrimSpace(repo)
	parts := strings.Split(repo, "/")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" || strings.ContainsAny(repo, " \t\n") {
		return "", fmt.Errorf("repo должен быть в виде owner/repo, получил %q", repo)
	}
	return repo, nil
}

func (r *GitHubRunner) Start(ctx context.Context, t Task) (Result, error) {
	repo, err := splitRepo(t.Repo)
	if err != nil {
		return Result{}, err
	}
	if strings.TrimSpace(t.Text) == "" {
		return Result{}, errors.New("нужен текст задачи")
	}
	m := mention(t.Agent)
	if m == "" {
		return Result{}, fmt.Errorf("агент %q не поддерживается", t.Agent)
	}
	if r.Token == nil {
		return Result{}, errors.New("GitHub не подключён")
	}
	token, err := r.Token(ctx, t.Owner)
	if err != nil {
		return Result{}, err
	}
	c := r.client(token)
	title := t.Text
	if rs := []rune(title); len(rs) > 70 {
		title = string(rs[:70]) + "…"
	}
	issue, err := c.createIssue(ctx, repo, title, t.Text+"\n\n— задача от Ziz")
	if err != nil {
		return Result{}, err
	}
	if err := c.comment(ctx, repo, issue.Number, m+" "+t.Text); err != nil {
		return Result{}, fmt.Errorf("issue #%d создан, но не удалось упомянуть %s: %w", issue.Number, m, err)
	}
	row, err := r.Store.Create(Row{
		Owner: t.Owner, Mode: ModeGitHub, Agent: t.Agent, Task: t.Text, State: StateRunning,
		Repo: repo, Issue: issue.Number,
		Summary: fmt.Sprintf("создал issue #%d и упомянул %s: %s", issue.Number, m, issue.HTMLURL),
	})
	if err != nil {
		return Result{}, err
	}
	return row.Result(), nil
}

func (r *GitHubRunner) Status(ctx context.Context, owner, id string) (Result, error) {
	row, err := r.Store.Get(owner, id)
	if err != nil {
		return Result{}, err
	}
	if row.State.Terminal() {
		return row.Result(), nil
	}
	token, err := r.Token(ctx, owner)
	if err != nil {
		return Result{}, err
	}
	pr, found, err := r.client(token).linkedPR(ctx, row.Repo, row.Issue)
	if err != nil {
		return Result{}, err
	}
	if !found {
		res := row.Result()
		if r.now().Sub(row.Created) > r.staleAfter() {
			res.Summary = row.Summary + "; пока нет реакции — проверь: " + installHint(row.Agent)
		}
		return res, nil
	}
	row, err = r.Store.Update(owner, id, func(x *Row) error {
		x.State, x.PRURL, x.Summary = StateDone, pr.HTMLURL, "нашёл PR: "+pr.HTMLURL
		return nil
	})
	if err != nil {
		return Result{}, err
	}
	if r.Notify != nil {
		r.Notify(row)
	}
	return row.Result(), nil
}

func (r *GitHubRunner) Cancel(ctx context.Context, owner, id string) error {
	row, err := r.Store.Get(owner, id)
	if err != nil {
		return err
	}
	if row.State.Terminal() {
		return fmt.Errorf("задача уже в состоянии %q", row.State)
	}
	if token, err := r.Token(ctx, owner); err == nil {
		_ = r.client(token).closeIssue(ctx, row.Repo, row.Issue) // best effort: a courtesy signal, not a real cancel
	}
	_, err = r.Store.Update(owner, id, func(x *Row) error {
		x.State, x.Summary = StateCancelled, "отменено; issue #"+fmt.Sprint(row.Issue)+" закрыт, но агент может уже работать"
		return nil
	})
	return err
}

// Poll checks every running GitHub task once — call it from a ticker (there
// is no GitHub webhook wiring here: "опрос с паузой" per задача 28).
func (r *GitHubRunner) Poll(ctx context.Context) {
	for _, row := range r.Store.Running(ModeGitHub) {
		if _, err := r.Status(ctx, row.Owner, row.ID); err != nil {
			continue // retried next tick
		}
	}
}
