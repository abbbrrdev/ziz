package calendar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/google"
)

func testServiceKey() []byte {
	k := make([]byte, 32)
	for i := range k {
		k[i] = byte(i)
	}
	return k
}

func testURLFunc(path string) string { return "https://ziz.example.kz" + path }

func TestServiceProviderWithoutGoogle(t *testing.T) {
	svc, err := NewService(t.TempDir(), testKey, time.UTC, nil, testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	_, source := svc.Provider("tg:1")
	if source != SourceZiz {
		t.Fatalf("source = %q, want ziz when Google isn't configured", source)
	}
	if _, err := svc.ConnectGoogle("tg:1"); err == nil {
		t.Fatal("expected error connecting Google when it isn't configured")
	}
}

func TestServiceProviderPicksGoogleOnceConnected(t *testing.T) {
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeCalendarEvents,
		})
	}))
	defer oauth.Close()
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testServiceKey(), testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL

	loc, _ := time.LoadLocation("Asia/Almaty")
	svc, err := NewService(t.TempDir(), testKey, loc, gsvc, testURLFunc)
	if err != nil {
		t.Fatal(err)
	}

	_, source := svc.Provider("tg:1")
	if source != SourceZiz {
		t.Fatalf("before connecting, should still be ziz, got %q", source)
	}

	raw, err := svc.ConnectGoogle("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:] // short /oauth/google/start/<state> link now, not a query param
	_, binding, ok := gsvc.BeginAuthorization(state)
	if !ok {
		t.Fatal("failed to begin authorization")
	}
	if _, _, err := gsvc.Callback(context.Background(), "code", state, binding); err != nil {
		t.Fatal(err)
	}

	_, source = svc.Provider("tg:1")
	if source != SourceGoogle {
		t.Fatalf("after connecting with the calendar scope, source = %q, want google", source)
	}
	// a different, unconnected handle must still fall back to the built-in calendar
	if _, source := svc.Provider("tg:2"); source != SourceZiz {
		t.Fatalf("unconnected handle source = %q", source)
	}
}

func TestServiceImportsBirthdaysFromConnectedGoogle(t *testing.T) {
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access-1", "refresh_token": "refresh-1", "expires_in": 3600,
			"scope": google.ScopeCalendarEvents,
		})
	}))
	defer oauth.Close()
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "c1", ClientSecret: "s1", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testServiceKey(), testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL
	svc, err := NewService(t.TempDir(), testKey, time.UTC, gsvc, testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := svc.ConnectGoogle("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	state := u.Path[strings.LastIndex(u.Path, "/")+1:]
	_, binding, ok := gsvc.BeginAuthorization(state)
	if !ok {
		t.Fatal("failed to begin authorization")
	}
	if _, _, err := gsvc.Callback(context.Background(), "code", state, binding); err != nil {
		t.Fatal(err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"summary": "Birthday: Dana", "eventType": "birthday", "start": map[string]string{"date": "2026-03-14"}},
		}})
	})
	svc.GoogleClient = testClient(t, mux)
	svc.now = func() time.Time { return time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC) }
	got, err := svc.ImportBirthdays(context.Background(), "tg:1")
	if err != nil || len(got) != 1 || got[0] != (Birthday{Name: "Dana", Birthday: "03-14"}) {
		t.Fatalf("import = %+v, %v", got, err)
	}
}

func TestServiceICSURLAndResolveToken(t *testing.T) {
	svc, err := NewService(t.TempDir(), testKey, time.UTC, nil, testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	link, err := svc.ICSURL("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(link, "https://ziz.example.kz/cal/") || !strings.HasSuffix(link, ".ics") {
		t.Fatalf("link = %q", link)
	}
	token := strings.TrimSuffix(strings.TrimPrefix(link, "https://ziz.example.kz/cal/"), ".ics")
	handle, ok := svc.ResolveToken(token)
	if !ok || handle != "tg:1" {
		t.Fatalf("handle=%q ok=%v", handle, ok)
	}
	if _, ok := svc.ResolveToken("garbage"); ok {
		t.Fatal("unknown token must not resolve")
	}
}

func TestServiceFeedRendersLocalEvents(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	svc, err := NewService(t.TempDir(), testKey, loc, nil, testURLFunc)
	if err != nil {
		t.Fatal(err)
	}
	fixedNow := time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC)
	svc.now = func() time.Time { return fixedNow }

	start := fixedNow.Add(48 * time.Hour)
	if _, err := svc.Local.Create("tg:1", Event{Title: "Стрижка", Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	// an event far in the future (outside the 180-day feed window) must not appear
	farStart := fixedNow.AddDate(1, 0, 0)
	if _, err := svc.Local.Create("tg:1", Event{Title: "Через год", Start: farStart, End: farStart.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	feed := svc.Feed("tg:1")
	if !strings.Contains(feed, "SUMMARY:Стрижка") {
		t.Fatalf("feed missing the event:\n%s", feed)
	}
	if strings.Contains(feed, "Через год") {
		t.Fatalf("feed should not include events outside its window:\n%s", feed)
	}
	if !strings.Contains(feed, "BEGIN:VTIMEZONE") {
		t.Fatal("feed must carry a VTIMEZONE block")
	}
}
