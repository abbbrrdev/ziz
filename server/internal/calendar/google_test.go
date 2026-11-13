package calendar

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func testClient(t *testing.T, mux *http.ServeMux) *GoogleClient {
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &GoogleClient{HTTP: srv.Client(), BaseURL: srv.URL}
}

func almaty(t *testing.T) *time.Location {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	return loc
}

func TestGoogleList(t *testing.T) {
	loc := almaty(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			t.Fatalf("auth header = %q", r.Header.Get("Authorization"))
		}
		if r.URL.Query().Get("singleEvents") != "true" {
			t.Fatal("must expand recurring events")
		}
		json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"id": "g1", "summary": "Ужин", "location": "Кунаева 10",
				"start": map[string]string{"dateTime": "2026-11-13T19:00:00+05:00"},
				"end":   map[string]string{"dateTime": "2026-11-13T21:00:00+05:00"}},
		}})
	})
	c := testClient(t, mux)
	from := time.Date(2026, 11, 13, 0, 0, 0, 0, loc)
	got, err := c.List(context.Background(), "tok", from, from.AddDate(0, 0, 1), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Title != "Ужин" || got[0].Location != "Кунаева 10" {
		t.Fatalf("%+v", got)
	}
	if got[0].Start.Hour() != 19 || got[0].Start.Location().String() != loc.String() {
		t.Fatalf("start = %v", got[0].Start)
	}
}

func TestGoogleListBirthdays(t *testing.T) {
	loc := almaty(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" || r.URL.Query().Get("eventTypes") != "birthday" {
			t.Fatalf("birthday request = auth:%q query:%v", r.Header.Get("Authorization"), r.URL.Query())
		}
		json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{
			{"summary": "День рождения: Дана", "eventType": "birthday", "start": map[string]string{"date": "2027-03-14"}},
			{"summary": "Birthday: Alex", "eventType": "birthday", "start": map[string]string{"date": "2027-04-01"}},
			{"summary": "День рождения: Дана", "eventType": "birthday", "start": map[string]string{"date": "2027-03-14"}},
			{"summary": "Ужин", "eventType": "default", "start": map[string]string{"date": "2027-03-15"}},
		}})
	})
	c := testClient(t, mux)
	got, err := c.ListBirthdays(context.Background(), "tok", time.Date(2027, 3, 1, 10, 0, 0, 0, loc), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != (Birthday{Name: "Дана", Birthday: "03-14"}) || got[1] != (Birthday{Name: "Alex", Birthday: "04-01"}) {
		t.Fatalf("birthdays = %+v", got)
	}
}

func TestGoogleFreeBusy(t *testing.T) {
	loc := almaty(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /freeBusy", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Items []map[string]string
		}
		json.NewDecoder(r.Body).Decode(&in)
		if len(in.Items) != 1 || in.Items[0]["id"] != "primary" {
			t.Fatalf("items = %+v", in.Items)
		}
		json.NewEncoder(w).Encode(map[string]any{"calendars": map[string]any{"primary": map[string]any{
			"busy": []map[string]string{{"start": "2026-11-13T12:00:00+05:00", "end": "2026-11-13T13:00:00+05:00"}},
		}}})
	})
	c := testClient(t, mux)
	from := time.Date(2026, 11, 13, 0, 0, 0, 0, loc)
	got, err := c.FreeBusy(context.Background(), "tok", from, from.AddDate(0, 0, 1), loc)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Start.Hour() != 12 {
		t.Fatalf("%+v", got)
	}
}

func TestGoogleCreateUpdateDelete(t *testing.T) {
	loc := almaty(t)
	var created, updated gEvent
	var deletedID string
	mux := http.NewServeMux()
	mux.HandleFunc("POST /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&created)
		created.ID = "g1"
		json.NewEncoder(w).Encode(created)
	})
	mux.HandleFunc("PATCH /calendars/primary/events/g1", func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&updated)
		updated.ID = "g1"
		json.NewEncoder(w).Encode(updated)
	})
	mux.HandleFunc("DELETE /calendars/primary/events/g1", func(w http.ResponseWriter, r *http.Request) {
		deletedID = "g1"
		w.WriteHeader(http.StatusNoContent)
	})
	c := testClient(t, mux)
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, loc)

	e, err := c.Create(context.Background(), "tok", Event{Title: "Стрижка", Start: start, End: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "g1" || e.Title != "Стрижка" {
		t.Fatalf("%+v", e)
	}
	if !strings.Contains(created.Start.DateTime, "+05:00") {
		t.Fatalf("expected Almaty offset in request, got %q", created.Start.DateTime)
	}

	e.Title = "Стрижка (перенесена)"
	e2, err := c.Update(context.Background(), "tok", e)
	if err != nil {
		t.Fatal(err)
	}
	if e2.Title != "Стрижка (перенесена)" {
		t.Fatalf("%+v", e2)
	}

	if err := c.Delete(context.Background(), "tok", "g1"); err != nil {
		t.Fatal(err)
	}
	if deletedID != "g1" {
		t.Fatal("delete request never arrived")
	}
}

func TestGoogleGet(t *testing.T) {
	loc := almaty(t)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendars/primary/events/g1", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"id": "g1", "summary": "Ужин",
			"start": map[string]string{"dateTime": "2026-11-13T19:00:00+05:00"},
			"end":   map[string]string{"dateTime": "2026-11-13T21:00:00+05:00"}})
	})
	c := testClient(t, mux)
	e, err := c.Get(context.Background(), "tok", "g1", loc)
	if err != nil || e.Title != "Ужин" {
		t.Fatalf("e=%+v err=%v", e, err)
	}
}

func TestGoogleErrorStatusSurfaced(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		w.Write([]byte(`{"error":"invalid token"}`))
	})
	c := testClient(t, mux)
	if _, err := c.List(context.Background(), "bad", time.Now(), time.Now().Add(time.Hour), time.UTC); err == nil {
		t.Fatal("expected error on 401")
	}
}

func TestGoogleProvider(t *testing.T) {
	loc := almaty(t)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /calendars/primary/events", func(w http.ResponseWriter, r *http.Request) {
		var g gEvent
		json.NewDecoder(r.Body).Decode(&g)
		g.ID = "g1"
		json.NewEncoder(w).Encode(g)
	})
	client := testClient(t, mux)
	p := googleProvider{client: client, tokenFn: func(context.Context) (string, error) { return "tok", nil }, loc: loc}

	start := time.Date(2026, 11, 13, 19, 0, 0, 0, loc)
	e, err := p.Create(context.Background(), Event{Title: "Бронь", Start: start, End: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID != "g1" {
		t.Fatalf("%+v", e)
	}
}

func TestGoogleProviderTokenError(t *testing.T) {
	p := googleProvider{client: NewGoogleClient(), tokenFn: func(context.Context) (string, error) { return "", http.ErrServerClosed }, loc: time.UTC}
	if _, err := p.List(context.Background(), time.Now(), time.Now()); err == nil {
		t.Fatal("expected token error to propagate")
	}
}
