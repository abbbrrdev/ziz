package codeagent

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeGitHub plays the three calls a GitHub-mode task needs: create issue,
// comment (the @-mention), then — once told to — answer the timeline with a
// cross-referenced PR.
type fakeGitHub struct {
	mu         sync.Mutex
	issues     int
	comments   []string
	prReady    bool
	closed     bool
	closeState string
	private    bool
}

func (f *fakeGitHub) server(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			http.Error(w, `{"message":"bad token"}`, http.StatusUnauthorized)
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/repos/rauan/ziz/issues":
			f.issues++
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"number":5,"html_url":"https://github.com/rauan/ziz/issues/5","title":"t"}`)
		case r.Method == http.MethodPost && r.URL.Path == "/repos/rauan/ziz/issues/5/comments":
			var body struct{ Body string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.comments = append(f.comments, body.Body)
			w.WriteHeader(http.StatusCreated)
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rauan/ziz/issues/5/timeline":
			w.Header().Set("Content-Type", "application/json")
			if !f.prReady {
				w.Write([]byte(`[]`))
				return
			}
			w.Write([]byte(`[{"event":"cross-referenced","source":{"type":"issue","issue":{
				"number":6,"html_url":"https://github.com/rauan/ziz/pull/6","title":"fix","state":"open","pull_request":{"url":"x"}
			}}}]`))
		case r.Method == http.MethodGet && r.URL.Path == "/repos/rauan/ziz":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"private":%v,"default_branch":"main"}`, f.private)
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/rauan/ziz/issues/5":
			var body struct{ State string }
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.closed, f.closeState = true, body.State
			w.Write([]byte(`{}`))
		default:
			http.Error(w, `{"message":"unexpected "`+r.Method+" "+r.URL.Path+`"}`, http.StatusNotFound)
		}
	}))
}

func newTestRunner(t *testing.T, srv *httptest.Server) *GitHubRunner {
	store, err := OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	return &GitHubRunner{
		Store:   store,
		BaseURL: srv.URL,
		Token:   func(ctx context.Context, owner string) (string, error) { return "tok", nil },
	}
}

// Issue → упоминание → PR найден → уведомление: the full happy path.
func TestGitHubRunnerFullFlow(t *testing.T) {
	f := &fakeGitHub{}
	srv := f.server(t)
	defer srv.Close()
	r := newTestRunner(t, srv)
	var notified []Row
	r.Notify = func(row Row) { notified = append(notified, row) }

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Repo: "rauan/ziz", Text: "почини баг с датами"})
	if err != nil {
		t.Fatal(err)
	}
	if res.State != StateRunning {
		t.Fatalf("state = %q, want running", res.State)
	}
	f.mu.Lock()
	if f.issues != 1 || len(f.comments) != 1 || !strings.HasPrefix(f.comments[0], "@claude ") {
		t.Fatalf("issue/comment not as expected: issues=%d comments=%v", f.issues, f.comments)
	}
	f.mu.Unlock()

	// before the PR shows up: still running, no notification
	st, err := r.Status(context.Background(), "tg:1", res.ID)
	if err != nil || st.State != StateRunning {
		t.Fatalf("status = %+v, err = %v", st, err)
	}
	if len(notified) != 0 {
		t.Fatalf("notified too early: %v", notified)
	}

	f.mu.Lock()
	f.prReady = true
	f.mu.Unlock()

	st, err = r.Status(context.Background(), "tg:1", res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if st.State != StateDone || st.PRURL != "https://github.com/rauan/ziz/pull/6" {
		t.Fatalf("status after PR = %+v", st)
	}
	if len(notified) != 1 || notified[0].ID != res.ID {
		t.Fatalf("notify = %v", notified)
	}

	// terminal: a second Status call must not hit the network again, it
	// should just replay the stored row.
	f.mu.Lock()
	f.prReady = false // if Status re-polled, this would flip the result back
	f.mu.Unlock()
	st, err = r.Status(context.Background(), "tg:1", res.ID)
	if err != nil || st.State != StateDone {
		t.Fatalf("terminal status should be cached: %+v, %v", st, err)
	}
}

func TestGitHubRunnerStaleHint(t *testing.T) {
	f := &fakeGitHub{}
	srv := f.server(t)
	defer srv.Close()
	r := newTestRunner(t, srv)
	now := time.Now()
	r.Now = func() time.Time { return now }
	r.StaleAfter = time.Minute

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Codex, Repo: "rauan/ziz", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	st, err := r.Status(context.Background(), "tg:1", res.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.Summary, "chatgpt.com/codex") {
		t.Fatalf("expected an install hint, got: %q", st.Summary)
	}
}

func TestGitHubRunnerCancel(t *testing.T) {
	f := &fakeGitHub{}
	srv := f.server(t)
	defer srv.Close()
	r := newTestRunner(t, srv)

	res, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Cursor, Repo: "rauan/ziz", Text: "x"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Cancel(context.Background(), "tg:1", res.ID); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	if !f.closed || f.closeState != "closed" {
		t.Fatalf("issue not closed: %v %v", f.closed, f.closeState)
	}
	f.mu.Unlock()
	if err := r.Cancel(context.Background(), "tg:1", res.ID); err == nil {
		t.Fatal("cancelling an already-cancelled task should error")
	}
	if _, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: "windsurf", Repo: "rauan/ziz", Text: "x"}); err == nil {
		t.Fatal("unsupported agent should error")
	}
	if _, err := r.Start(context.Background(), Task{Owner: "tg:1", Agent: Claude, Repo: "not-a-repo", Text: "x"}); err == nil {
		t.Fatal("bad repo should error")
	}
}

func TestOpenStorePersists(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	row, err := s.Create(Row{Owner: "tg:1", Mode: ModeGitHub, Agent: Claude, Task: "x", State: StateRunning})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir + "/code_tasks.json"); err != nil {
		t.Fatal(err)
	}
	s2, err := OpenStore(dir, make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Get("tg:1", row.ID)
	if err != nil || got.Task != "x" {
		t.Fatalf("got = %+v, err = %v", got, err)
	}
}

func TestGitHubRunnerRepoPublic(t *testing.T) {
	f := &fakeGitHub{}
	srv := f.server(t)
	defer srv.Close()
	r := newTestRunner(t, srv)

	f.private = true
	public, err := r.RepoPublic(context.Background(), "tg:1", "rauan/ziz")
	if err != nil || public {
		t.Fatalf("private repo: public=%v err=%v", public, err)
	}

	f.private = false
	public, err = r.RepoPublic(context.Background(), "tg:1", "rauan/ziz")
	if err != nil || !public {
		t.Fatalf("public repo: public=%v err=%v", public, err)
	}
}
