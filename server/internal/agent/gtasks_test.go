package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/gtasks"
)

// connectedTasks spins up fake OAuth and Tasks servers, connects "tg:1" to
// them, and wires the result into a. Returns the fake Tasks mux so tests can
// add routes.
func connectedTasks(t *testing.T, a *Agent) *http.ServeMux {
	t.Helper()
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeTasks,
		})
	}))
	t.Cleanup(oauth.Close)

	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL

	raw, err := gsvc.Connect("tg:1", gtasksScopes)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if _, _, err := testAgentGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)

	a.google = gsvc
	a.SetGTasks(&gtasks.Client{HTTP: srv.Client(), BaseURL: srv.URL})
	return mux
}

// Without SetGTasks (ZIZ_GTASKS off), the Tasks tools are never registered
// at all — same pattern as internal/agent/gov.go — so the model never even
// sees them in its tool list.
func TestTasksToolsWithoutGTasksConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"connect_tasks", "tasks_list", "tasks_add", "tasks_done"} {
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name, Input: json.RawMessage(`{"title":"x","id":"x"}`)})
		if !res.IsError || !strings.Contains(res.Content, "unknown tool") {
			t.Fatalf("%s without gtasks configured = %+v", name, res)
		}
	}
}

// Once registered, a.gtasks can still be nil in a misconfigured server
// (SetGTasks called with a nil client never happens in app/main.go, but the
// run functions guard it anyway) — exercised via a.google == nil below.
func TestConnectTasksWithoutGoogleConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetGTasks(nil)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_tasks", Input: json.RawMessage(`{}`)})
	if !res.IsError || !strings.Contains(res.Content, "disabled") {
		t.Fatalf("%+v", res)
	}
}

func TestConnectTasksReturnsURLThenAlreadyConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedTasks(t, a)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_tasks", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "connect_url") {
		t.Fatalf("%+v", res)
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "connect_tasks", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "already_connected") {
		t.Fatalf("%+v", res)
	}
}

func TestTasksListAddDone(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	mux := connectedTasks(t, a)

	mux.HandleFunc("GET /tasks", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"id": "t1", "title": "Купить подарок", "status": "needsAction"},
		}})
	})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "tasks_list", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "Купить подарок") {
		t.Fatalf("list: %+v", res)
	}

	var gotTitle string
	mux.HandleFunc("POST /tasks", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Title string }
		json.NewDecoder(r.Body).Decode(&in)
		gotTitle = in.Title
		json.NewEncoder(w).Encode(map[string]any{"id": "t2", "title": in.Title, "status": "needsAction"})
	})
	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "tasks_add", Input: json.RawMessage(`{"title":"Купить подарок"}`)})
	if res.IsError || gotTitle != "Купить подарок" {
		t.Fatalf("add: %+v gotTitle=%q", res, gotTitle)
	}

	mux.HandleFunc("PATCH /tasks/t2", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "t2", "title": "Купить подарок", "status": "completed"})
	})
	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "z", Name: "tasks_done", Input: json.RawMessage(`{"id":"t2"}`)})
	if res.IsError || !strings.Contains(res.Content, `"completed":true`) {
		t.Fatalf("done: %+v", res)
	}
}

func TestTasksListNotConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedTasks(t, a) // connects tg:1 only
	res := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "tasks_list", Input: json.RawMessage(`{}`)})
	if !res.IsError || !strings.Contains(res.Content, "connect_tasks") {
		t.Fatalf("%+v", res)
	}
}
