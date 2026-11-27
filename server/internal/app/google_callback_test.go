package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// newGoogleCallbackTestApp wires just enough of *app to exercise
// handleGoogleCallback's branching for a product that isn't mail: a Google
// OAuth service and an agent that records the dispatcher's internal
// "[... подключён]" nudge as the last prompt it was asked to answer.
func newGoogleCallbackTestApp(t *testing.T) (*app, *google.Service, *stubLLM) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: "Готово, подключил!"}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)

	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"access_token": "a1", "refresh_token": "r1", "expires_in": 3600})
	}))
	t.Cleanup(oauth.Close)
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testMailSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}

	a := &app{log: log, store: st, agent: ag, google: gsvc, actions: actions, oauthIdentityClient: &http.Client{Transport: identityTestTransport{}}}
	return a, gsvc, llm
}

func callbackState(t *testing.T, gsvc *google.Service, handle string, scopes []string) string {
	t.Helper()
	raw, err := gsvc.Connect(handle, scopes)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	return u.Path[strings.LastIndex(u.Path, "/")+1:]
}

func TestHandleGoogleCallbackBranchesByProduct(t *testing.T) {
	cases := []struct {
		name   string
		scopes []string
		want   string
	}{
		{"calendar", []string{google.ScopeCalendarEvents}, "Google Calendar подключён"},
		{"tasks", []string{google.ScopeTasks}, "Google Задачи подключены"},
		{"classroom", []string{google.ScopeClassroomCourses, google.ScopeClassroomCourseWorkMe}, "Google Classroom подключён"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			a, gsvc, llm := newGoogleCallbackTestApp(t)
			state := callbackState(t, gsvc, "tg:1", tc.scopes)

			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var wg sync.WaitGroup
			sender := &fakeSender{}
			d := &dispatcher{ctx: ctx, a: a, out: sender, queues: map[string]chan dispatchMsg{}, wg: &wg}

			req := httptest.NewRequest(http.MethodGet, "/oauth/google/callback?code=abc&state="+state, nil)
			_, binding, _ := gsvc.BeginAuthorization(state)
			req.AddCookie(&http.Cookie{Name: oauthBindingCookieName("google", state), Value: binding})
			w := httptest.NewRecorder()
			a.handleGoogleCallback(w, req, d)

			if w.Code != http.StatusOK {
				t.Fatalf("status = %d, body=%s", w.Code, w.Body.String())
			}
			waitForSent(t, sender, 2)
			if prompt := llm.lastPrompt(); !strings.Contains(prompt, tc.want) {
				t.Fatalf("internal nudge should mention %q, prompt was: %s", tc.want, prompt)
			}
		})
	}
}

func testGoogleCallback(s *google.Service, ctx context.Context, code, state string) (string, []string, error) {
	_, binding, _ := s.BeginAuthorization(state)
	return s.Callback(ctx, code, state, binding)
}
