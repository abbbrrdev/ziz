package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/google"
)

// connectedClassroom spins up fake OAuth and Classroom servers, connects
// "tg:1" to them, and wires the result into a. Returns the fake Classroom
// mux so tests can add routes.
func connectedClassroom(t *testing.T, a *Agent) *http.ServeMux {
	t.Helper()
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": strings.Join(classroomScopes, " "),
		})
	}))
	t.Cleanup(oauth.Close)

	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL

	raw, err := gsvc.Connect("tg:1", classroomScopes)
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
	a.SetClassroom(&classroom.Client{HTTP: srv.Client(), BaseURL: srv.URL})
	return mux
}

// Without SetClassroom (ZIZ_CLASSROOM off), the Classroom tools are never
// registered at all — same pattern as internal/agent/gov.go — so the model
// never even sees them in its tool list.
func TestClassroomToolsWithoutConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	for _, name := range []string{"connect_classroom", "classroom_assignments"} {
		res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
			claude.Block{Type: "tool_use", ID: "x", Name: name, Input: json.RawMessage(`{}`)})
		if !res.IsError || !strings.Contains(res.Content, "unknown tool") {
			t.Fatalf("%s without classroom configured = %+v", name, res)
		}
	}
}

func TestConnectClassroomWithoutGoogleConfigured(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetClassroom(nil)
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_classroom", Input: json.RawMessage(`{}`)})
	if !res.IsError || !strings.Contains(res.Content, "off") {
		t.Fatalf("%+v", res)
	}
}

func TestConnectClassroomReturnsURLThenAlreadyConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedClassroom(t, a)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "connect_classroom", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "connect_url") {
		t.Fatalf("%+v", res)
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "connect_classroom", Input: json.RawMessage(`{}`)})
	if res.IsError || !strings.Contains(res.Content, "already_connected") {
		t.Fatalf("%+v", res)
	}
}

func classroomFixture(mux *http.ServeMux) {
	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{
			{"id": "c1", "name": "Алгебра"}, {"id": "c2", "name": "История"},
		}})
	})
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w1", "title": "Домашка 5 (скоро)", "dueDate": map[string]int{"year": 2026, "month": 11, "day": 5}},
			{"id": "w2", "title": "Домашка 6 (далеко)", "dueDate": map[string]int{"year": 2027, "month": 1, "day": 10}},
			{"id": "w3", "title": "Прошедшее", "dueDate": map[string]int{"year": 2026, "month": 10, "day": 1}},
		}})
	})
	mux.HandleFunc("GET /courses/c2/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w4", "title": "Эссе про войну", "dueDate": map[string]int{"year": 2026, "month": 11, "day": 4}},
		}})
	})
}

func TestClassroomAssignmentsAllCourses(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{}) // now = 2026-11-03 21:00 Asia/Almaty
	mux := connectedClassroom(t, a)
	classroomFixture(mux)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "classroom_assignments", Input: json.RawMessage(`{}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "Прошедшее") {
		t.Fatalf("overdue assignment should be excluded: %s", res.Content)
	}
	if !strings.Contains(res.Content, "Домашка 5") || !strings.Contains(res.Content, "Домашка 6") || !strings.Contains(res.Content, "Эссе про войну") {
		t.Fatalf("missing upcoming assignments: %s", res.Content)
	}
	// Soonest due date (w4, Nov 4) should come before the later one (w2, Jan 10).
	if strings.Index(res.Content, "Эссе про войну") > strings.Index(res.Content, "Домашка 6") {
		t.Fatalf("assignments not sorted by due date: %s", res.Content)
	}
}

func TestClassroomAssignmentsFilteredByDaysAndCourse(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{}) // now = 2026-11-03 21:00 Asia/Almaty
	mux := connectedClassroom(t, a)
	classroomFixture(mux)

	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "classroom_assignments", Input: json.RawMessage(`{"days":7}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "Домашка 6") {
		t.Fatalf("assignment due in January should be outside a 7-day window: %s", res.Content)
	}
	if !strings.Contains(res.Content, "Домашка 5") || !strings.Contains(res.Content, "Эссе про войну") {
		t.Fatalf("missing assignments within the week: %s", res.Content)
	}

	res = a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "y", Name: "classroom_assignments", Input: json.RawMessage(`{"course":"Алгебра"}`)})
	if res.IsError {
		t.Fatalf("%+v", res)
	}
	if strings.Contains(res.Content, "Эссе про войну") {
		t.Fatalf("course filter should exclude the other course: %s", res.Content)
	}
	if !strings.Contains(res.Content, "Домашка 5") {
		t.Fatalf("course filter should keep the matching course: %s", res.Content)
	}
}

func TestClassroomAssignmentsNotConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	connectedClassroom(t, a) // connects tg:1 only
	res := a.runTool(context.Background(), toolCtx{handle: "tg:2", city: 1, now: a.now()},
		claude.Block{Type: "tool_use", ID: "x", Name: "classroom_assignments", Input: json.RawMessage(`{}`)})
	if !res.IsError || !strings.Contains(res.Content, "connect_classroom") {
		t.Fatalf("%+v", res)
	}
}
