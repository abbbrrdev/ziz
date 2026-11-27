package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/voice"
	"github.com/rauan/ziz/internal/weather"
)

func newCalendarTestApp(t *testing.T) (*app, *store.Store) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ag := agent.New(&stubLLM{text: "Готово"}, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	calSvc, err := calendar.NewService(t.TempDir(), testKey, loc, nil, func(p string) string { return "https://ziz.example.kz" + p })
	if err != nil {
		t.Fatal(err)
	}
	ag.SetCalendar(calSvc)
	a := &app{cfg: &config.Config{Location: loc, AllowedHandles: map[string]bool{}}, log: log, store: st, agent: ag, calendar: calSvc}
	return a, st
}

func TestHandleICSFeedUnknownToken(t *testing.T) {
	a, _ := newCalendarTestApp(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /cal/{file}", a.handleICSFeed)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/cal/not-a-real-token.ics")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", resp.StatusCode)
	}
}

func TestHandleICSFeedKnownToken(t *testing.T) {
	a, _ := newCalendarTestApp(t)
	// Keep the fixture in the future: ICS feeds intentionally omit past events.
	start := time.Now().In(a.cfg.Location).AddDate(0, 0, 7).Truncate(time.Minute)
	if _, err := a.calendar.Local.Create("tg:1", calendar.Event{Title: "Стрижка", Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	link, err := a.calendar.ICSURL("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	path := strings.TrimPrefix(link, "https://ziz.example.kz")

	mux := http.NewServeMux()
	mux.HandleFunc("GET /cal/{file}", a.handleICSFeed)
	srv := httptest.NewServer(mux)
	defer srv.Close()

	resp, err := http.Get(srv.URL + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/calendar") {
		t.Fatalf("content-type = %q", ct)
	}
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "SUMMARY:Стрижка") {
		t.Fatalf("feed missing the event:\n%s", body)
	}
}

func TestScheduleCallEventCreatesEventAndReminder(t *testing.T) {
	a, st := newCalendarTestApp(t)
	// The leave reminder is deliberately not created for a booking whose leave
	// time is already past. Keep this booking comfortably ahead of the wall
	// clock so the assertion is independent of the date the test runs.
	start := time.Now().In(a.cfg.Location).Add(2 * time.Hour).Truncate(time.Minute)
	req := voice.Request{Owner: "tg:1", Business: "Хинкальная"}
	res := voice.Result{Status: "confirmed", Summary: "Столик на 4", StartsAt: start.Format("2006-01-02 15:04"), Address: "Кунаева 10", People: 4}

	a.scheduleCallEvent(context.Background(), req, res)

	provider, _ := a.calendar.Provider("tg:1")
	from := time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, a.cfg.Location)
	events, err := provider.List(context.Background(), from, from.AddDate(0, 0, 1))
	if err != nil || len(events) != 1 || events[0].Title != "Хинкальная" || events[0].Location != "Кунаева 10" {
		t.Fatalf("events=%+v err=%v", events, err)
	}
	if !strings.Contains(events[0].Notes, "на 4 человек") {
		t.Fatalf("notes = %q", events[0].Notes)
	}
	if reminders := st.PendingReminders("tg:1"); len(reminders) != 1 {
		t.Fatalf("expected a leave reminder, got %+v", reminders)
	}
}

func TestScheduleCallEventIgnoresBadStartsAt(t *testing.T) {
	a, _ := newCalendarTestApp(t)
	req := voice.Request{Owner: "tg:1", Business: "Хинкальная"}
	res := voice.Result{Status: "confirmed", Summary: "x", StartsAt: "garbage"}

	a.scheduleCallEvent(context.Background(), req, res) // must not panic

	provider, _ := a.calendar.Provider("tg:1")
	events, _ := provider.List(context.Background(), time.Now().AddDate(-1, 0, 0), time.Now().AddDate(1, 0, 0))
	if len(events) != 0 {
		t.Fatalf("no event should have been created from a bad starts_at: %+v", events)
	}
}

func TestScheduleCallEventNoopWithoutCalendar(t *testing.T) {
	a, _ := newCalendarTestApp(t)
	a.calendar = nil
	a.scheduleCallEvent(context.Background(), voice.Request{Owner: "tg:1"}, voice.Result{Status: "confirmed", StartsAt: "2026-11-13 19:00"}) // must not panic
}
