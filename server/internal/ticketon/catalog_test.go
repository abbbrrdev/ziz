package ticketon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const eventsJSON = `{"data":[{
  "event_id":12642,"name":"Бажа кинода","slug":"tckt2-bazha-kinoda",
  "age_category":{"name":"16+"},
  "detail":{"min_price_with_service_fee":1100,"venue_name":"Арман 3D (пр. Достык)"}
}],"meta":{"current_page":1,"page_size":24,"total_items":35,"total_pages":2}}`

func TestMoviesParsesListingAndCityFilter(t *testing.T) {
	var gotCity string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotCity = r.URL.Query().Get("city")
		if r.URL.Query().Get("category") != "cinema" {
			t.Errorf("category = %q, want cinema", r.URL.Query().Get("category"))
		}
		w.Write([]byte(eventsJSON))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	movies, pages, err := c.Movies(context.Background(), "almaty", 1, 24)
	if err != nil {
		t.Fatal(err)
	}
	if gotCity != "almaty" {
		t.Fatalf("city param = %q, want almaty", gotCity)
	}
	if pages != 2 {
		t.Fatalf("totalPages = %d, want 2", pages)
	}
	if len(movies) != 1 || movies[0].EventID != 12642 || movies[0].Name != "Бажа кинода" ||
		movies[0].Age != "16+" || movies[0].MinPrice != 1100 || movies[0].Venue != "Арман 3D (пр. Достык)" {
		t.Fatalf("unexpected movie: %+v", movies)
	}
}

const eventDetailJSON = `{"id":"6af294fc5662585a4edd606a","event_id":13158,"name":"Соңыра","slug":"sonyra-kz",
 "age_category":{"id":"6883532c211414e83769146a","name":"16+","min_age":16},
 "attributes":{"ru":{"Режиссер":"Дархан Карипов","Продолжительность":"95 минут"}},
 "available_for_purchase":true,"has_sessions":true}`

func TestMovieDetailResolvesEventID(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(eventDetailJSON))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	m, err := c.MovieDetail(context.Background(), "sonyra-kz")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/catalog/v2/event/sonyra-kz" {
		t.Fatalf("path = %q", gotPath)
	}
	if m.EventID != 13158 || m.Name != "Соңыра" || m.MinAge != 16 || !m.Available || !m.HasSessions {
		t.Fatalf("unexpected detail: %+v", m)
	}
	if m.Attributes["Режиссер"] != "Дархан Карипов" {
		t.Fatalf("attributes = %+v", m.Attributes)
	}
}

func TestEventSlugResolvesIDToSlug(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Write([]byte(`{"slug":"golodnye-igry-rassvet-zhatvy-kz"}`))
	}))
	defer srv.Close()

	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	slug, err := c.EventSlug(context.Background(), 13156)
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/catalog/v1/event/slug/13156" {
		t.Fatalf("path = %q", gotPath)
	}
	if slug != "golodnye-igry-rassvet-zhatvy-kz" {
		t.Fatalf("slug = %q", slug)
	}
}
