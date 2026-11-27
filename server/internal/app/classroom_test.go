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
	"testing"
	"time"

	"github.com/rauan/ziz/internal/classroom"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/google"
	"github.com/rauan/ziz/internal/store"
)

func newClassroomTestApp(t *testing.T) (*app, *http.ServeMux) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeClassroomCourses + " " + google.ScopeClassroomCourseWorkMe,
		})
	}))
	t.Cleanup(oauth.Close)
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testMailSecretKey(),
		func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL

	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	classroomClient := &classroom.Client{HTTP: srv.Client(), BaseURL: srv.URL}

	watch, err := classroom.OpenWatch(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}

	a := &app{cfg: &config.Config{Location: loc}, log: log, store: st,
		google: gsvc, classroom: classroomClient, classroomWatch: watch,
		clock: func() time.Time { return time.Date(2026, time.November, 3, 21, 0, 0, 0, loc) }}
	return a, mux
}

func connectClassroomHandle(t *testing.T, gsvc *google.Service, handle string) {
	t.Helper()
	raw, err := gsvc.Connect(handle, []string{google.ScopeClassroomCourses, google.ScopeClassroomCourseWorkMe})
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if _, _, err := testGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
}

func TestPollClassroomSchedulesDayBeforeReminder(t *testing.T) {
	a, mux := newClassroomTestApp(t)
	connectClassroomHandle(t, a.google, "tg:1")

	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{{"id": "c1", "name": "Алгебра"}}})
	})
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w1", "title": "Домашка 5", "dueDate": map[string]int{"year": 2026, "month": 11, "day": 20}},
		}})
	})

	a.pollClassroom(context.Background(), "tg:1")

	reminders := a.store.PendingReminders("tg:1")
	if len(reminders) != 1 {
		t.Fatalf("reminders = %+v", reminders)
	}
	if !strings.Contains(reminders[0].Text, "Домашка 5") || !strings.Contains(reminders[0].Text, "Алгебра") {
		t.Fatalf("reminder text = %q", reminders[0].Text)
	}
	if reminders[0].At.Day() != 19 { // one day before the Nov 20 deadline
		t.Fatalf("reminder time = %v, want the 19th", reminders[0].At)
	}
}

func TestPollClassroomNoDuplicateOnRepeatedPoll(t *testing.T) {
	a, mux := newClassroomTestApp(t)
	connectClassroomHandle(t, a.google, "tg:1")

	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{{"id": "c1", "name": "Алгебра"}}})
	})
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w1", "title": "Домашка 5", "dueDate": map[string]int{"year": 2026, "month": 11, "day": 20}},
		}})
	})

	a.pollClassroom(context.Background(), "tg:1")
	a.pollClassroom(context.Background(), "tg:1")
	a.pollClassroom(context.Background(), "tg:1")

	if reminders := a.store.PendingReminders("tg:1"); len(reminders) != 1 {
		t.Fatalf("polling three times should not duplicate the reminder, got %+v", reminders)
	}
}

func TestPollClassroomSkipsOverdueAssignment(t *testing.T) {
	a, mux := newClassroomTestApp(t)
	connectClassroomHandle(t, a.google, "tg:1")

	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{{"id": "c1", "name": "Алгебра"}}})
	})
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w0", "title": "Старое", "dueDate": map[string]int{"year": 2026, "month": 10, "day": 1}},
		}})
	})

	a.pollClassroom(context.Background(), "tg:1")

	if reminders := a.store.PendingReminders("tg:1"); len(reminders) != 0 {
		t.Fatalf("an overdue assignment should not get a reminder: %+v", reminders)
	}
}

func TestPollClassroomSkipsWithoutScopes(t *testing.T) {
	a, mux := newClassroomTestApp(t)
	// "tg:2" never connected Classroom at all.
	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		t.Fatal("must not call the Classroom API for a handle without the scopes")
	})
	a.pollClassroom(context.Background(), "tg:2")
}

func TestPollClassroomMovedDeadlineRemindsAgain(t *testing.T) {
	a, mux := newClassroomTestApp(t)
	connectClassroomHandle(t, a.google, "tg:1")

	due := 20
	mux.HandleFunc("GET /courses", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courses": []map[string]string{{"id": "c1", "name": "Алгебра"}}})
	})
	mux.HandleFunc("GET /courses/c1/courseWork", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"courseWork": []map[string]any{
			{"id": "w1", "title": "Домашка 5", "dueDate": map[string]int{"year": 2026, "month": 11, "day": due}},
		}})
	})

	a.pollClassroom(context.Background(), "tg:1")
	due = 25 // the teacher pushed the deadline back
	a.pollClassroom(context.Background(), "tg:1")

	reminders := a.store.PendingReminders("tg:1")
	if len(reminders) != 2 {
		t.Fatalf("a moved deadline should get its own reminder, got %+v", reminders)
	}
}
