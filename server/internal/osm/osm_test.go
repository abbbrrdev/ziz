package osm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBuildQuery(t *testing.T) {
	build := func(query string, lat, lon float64, r int) (string, bool) {
		s, ok := parseQuery(query)
		return s.overpass(lat, lon, r), ok
	}
	q, ok := build("грузинский ресторан на Кунаева", 51.13, 71.43, 20000)
	if !ok {
		t.Fatal("not ok")
	}
	for _, want := range []string{`["amenity"="restaurant"]`, `[~"^(cuisine|name|name:ru)$"~"georgian|грузинский",i]`, `"к[- ]?у[- ]?н`, `(around:20000,51.13,71.43)`} {
		if !strings.Contains(q, want) {
			t.Errorf("query lacks %s:\n%s", want, q)
		}
	}
	if strings.Contains(q, `"ресторан`) || strings.Contains(q, `|на`) {
		t.Errorf("category words and stopwords must not become name filters:\n%s", q)
	}

	q, _ = build("барбершоп", 0, 0, 1000)
	if !strings.Contains(q, `"hairdresser"`) || strings.Contains(q, `bar|pub`) {
		t.Errorf("барбершоп must be a hairdresser, not a bar:\n%s", q)
	}

	q, _ = build("Хинкальная", 0, 0, 1000) // a dish in the name → Georgian place or that name
	if !strings.Contains(q, "хинкальная") || !strings.Contains(q, "georgian") {
		t.Errorf("name query:\n%s", q)
	}
	q, _ = build("Rumi", 0, 0, 1000) // just a name → search everywhere by name
	if !strings.Contains(q, `["shop"]`) || !strings.Contains(q, "r[- ]?u[- ]?m[- ]?i") {
		t.Errorf("name query:\n%s", q)
	}
	if _, ok := build("в на", 0, 0, 1000); ok {
		t.Error("nothing to search must be refused")
	}
}

func TestSearch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || !strings.Contains(r.FormValue("data"), "georgian") {
			t.Errorf("bad request: %q", r.FormValue("data"))
		}
		w.Write([]byte(`{"elements":[
			{"type":"node","id":1,"lat":51.20,"lon":71.43,"tags":{"name":"Далёкий без телефона","amenity":"restaurant","cuisine":"georgian"}},
			{"type":"way","id":2,"center":{"lat":51.14,"lon":71.43},"tags":{"name":"Хинкальная","amenity":"restaurant","cuisine":"georgian;kazakh",
				"addr:street":"Кунаева","addr:housenumber":"10","phone":"+7 701 111 22 33; 8 (7172) 00-00-00","contact:whatsapp":"+77011112233","opening_hours":"Mo-Su 11:00-23:00"}},
			{"type":"node","id":3,"lat":51.13,"lon":71.43,"tags":{"amenity":"restaurant"}}]}`))
	}))
	defer srv.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusBadGateway)
	}))
	defer down.Close()
	html := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html>rate limited</html>"))
	}))
	defer html.Close()
	c := New()
	c.URLs = []string{down.URL, html.URL, srv.URL} // the first two fail, the third answers
	ps, err := c.Search(context.Background(), "грузинский ресторан", 51.13, 71.43, 20000, 5, time.Now())
	if err != nil || len(ps) != 2 {
		t.Fatalf("ps=%+v err=%v", ps, err)
	}
	p := ps[0] // the one with a phone comes first even though it's farther than nothing
	if p.Name != "Хинкальная" || p.Address != "Кунаева, 10" || p.WhatsApp != "+77011112233" || len(p.Phones) != 2 ||
		p.Phones[1] != "+77172000000" || p.Kind != "ресторан, кухня: грузинская, казахская" || p.URL != "https://www.openstreetmap.org/way/2" {
		t.Fatalf("place = %+v", p)
	}
}

func TestAllMirrorsDown(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "busy", http.StatusGatewayTimeout)
	}))
	defer down.Close()
	c := New()
	c.URLs = []string{down.URL, down.URL}
	if _, err := c.Search(context.Background(), "кафе", 51, 71, 1000, 3, time.Now()); err == nil || !strings.Contains(err.Error(), "504") {
		t.Fatalf("err = %v", err)
	}
}
