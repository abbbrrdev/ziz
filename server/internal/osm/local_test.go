package osm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Two lines as `osmium export -f geojsonseq -a type,id` writes them (RS-prefixed).
const sample = "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.43,51.14]},"properties":{"@type":"node","@id":11,"name":"Хинкальная","amenity":"restaurant","cuisine":"georgian","phone":"+7 701 111 22 33","addr:street":"Кунаева","addr:housenumber":"10"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[71.40,51.10],[71.42,51.10],[71.42,51.12],[71.40,51.12],[71.40,51.10]]]},"properties":{"@type":"area","@id":22,"name":"Barber King","shop":"hairdresser"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[76.9,43.2]},"properties":{"@type":"node","@id":33,"name":"Алматинская хинкальная","amenity":"restaurant","cuisine":"georgian"}}
not json
`

func TestLocal(t *testing.T) {
	path := filepath.Join(t.TempDir(), "places.geojsonseq")
	if err := os.WriteFile(path, []byte(sample), 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewLocal(path)
	ctx, now := context.Background(), time.Now()

	ps, err := l.Search(ctx, "грузинский ресторан", 51.128, 71.43, 20000, 5, now)
	if err != nil || len(ps) != 1 || ps[0].Name != "Хинкальная" || ps[0].Phones[0] != "+77011112233" || ps[0].Address != "Кунаева, 10" {
		t.Fatalf("georgian in Astana: %+v %v", ps, err) // the Almaty one is out of radius
	}
	ps, _ = l.Search(ctx, "барбершоп", 51.128, 71.43, 20000, 5, now)
	if len(ps) != 1 || ps[0].Name != "Barber King" || ps[0].URL != "https://www.openstreetmap.org/way/22" || ps[0].Lat < 51.10 || ps[0].Lat > 51.12 {
		t.Fatalf("barber (polygon centroid): %+v", ps)
	}
	if n, _, err := l.Count(); n != 3 || err != nil {
		t.Fatalf("count = %d %v", n, err)
	}

	// the file changes (weekly update) → reloaded without a restart
	time.Sleep(10 * time.Millisecond)
	first := sample[:strings.Index(sample[1:], "\x1e")+1] // only the first place
	if err := os.WriteFile(path, []byte(first), 0o600); err != nil {
		t.Fatal(err)
	}
	os.Chtimes(path, now.Add(time.Hour), now.Add(time.Hour))
	if n, _, _ := l.Count(); n != 1 {
		t.Fatalf("after update count = %d", n)
	}
	// a broken update keeps the previous index
	os.WriteFile(path, []byte("garbage\n"), 0o600)
	os.Chtimes(path, now.Add(2*time.Hour), now.Add(2*time.Hour))
	if n, _, err := l.Count(); n != 1 || err != nil {
		t.Fatalf("after broken update count = %d %v", n, err)
	}
}

func TestFinderFallsBackWhenNoExtract(t *testing.T) {
	f := Finder{Local: NewLocal(filepath.Join(t.TempDir(), "missing")), Overpass: &Client{}}
	_, err := f.Search(context.Background(), "кафе", 51, 71, 1000, 3, time.Now())
	if err == nil {
		t.Fatal("no extract and no mirrors must fail")
	}
}

func TestBakerySearchAndTransliteration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "places.geojsonseq")
	data := `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.43,51.14]},"properties":{"@type":"node","@id":1,"name":"Булочная Руми","shop":"bakery"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[76.9,43.2]},"properties":{"@type":"node","@id":2,"name":"Sweet House","shop":"confectionery"}}
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewLocal(path)
	for _, tc := range []struct {
		query    string
		lat, lon float64
		name     string
	}{
		{"пекарня", 51.14, 71.43, "Булочная Руми"},
		{"торты", 43.2, 76.9, "Sweet House"},
		{"кондитерская", 43.2, 76.9, "Sweet House"},
		{"bakery rumi", 51.14, 71.43, "Булочная Руми"},
		{"руми", 51.14, 71.43, "Булочная Руми"},
		{"swee", 43.2, 76.9, "Sweet House"},
	} {
		got, err := l.Search(context.Background(), tc.query, tc.lat, tc.lon, 5000, 5, time.Now())
		if err != nil || len(got) != 1 || got[0].Name != tc.name {
			t.Errorf("%s: %+v, %v", tc.query, got, err)
		}
	}
}

func TestEmptyIndexAndUnavailableFallbackIsError(t *testing.T) {
	path := filepath.Join(t.TempDir(), "empty")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	f := Finder{Local: NewLocal(path), Overpass: &Client{}}
	if _, err := f.Search(context.Background(), "торты", 51, 71, 1000, 3, time.Now()); err == nil {
		t.Fatal("empty index and unavailable fallback must not look like no results")
	}
}

func TestMissingIndexAndEmptyOverpassIsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"elements":[]}`))
	}))
	defer server.Close()
	client := New()
	client.URLs = []string{server.URL}
	f := Finder{Local: NewLocal(filepath.Join(t.TempDir(), "missing")), Overpass: client}
	if _, err := f.Search(context.Background(), "торты", 51, 71, 1000, 3, time.Now()); err == nil {
		t.Fatal("missing index and empty Overpass must return an error for web fallback")
	}
}

func TestRealBakeryAndAddressQueries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "places.geojsonseq")
	data := `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.43,51.14]},"properties":{"@type":"node","@id":1,"name":"Тәп-Тәтті","shop":"confectionery"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[71.44,51.14]},"properties":{"@type":"node","@id":2,"name":"TapTatti","shop":"bakery"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[71.45,51.14]},"properties":{"@type":"node","@id":3,"name":"Del Papa","amenity":"restaurant","addr:street":"Республики","addr:housenumber":"10"}}
{"type":"Feature","geometry":{"type":"Point","coordinates":[71.46,51.14]},"properties":{"@type":"node","@id":4,"name":"Del Papa","amenity":"restaurant","addr:street":"Республики","addr:housenumber":"20"}}
`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	l := NewLocal(path)
	for _, tc := range []struct {
		query string
		count int
	}{
		{"торты на заказ", 2}, {"кондитерская торты", 2},
		{"Тәп-Тәтті", 2}, {"TapTatti", 2}, {"Del Papa Respubliki 10", 1},
	} {
		got, err := l.Search(context.Background(), tc.query, 51.14, 71.43, 5000, 5, time.Now())
		if err != nil || len(got) != tc.count {
			t.Errorf("%s: %+v, %v", tc.query, got, err)
		}
	}
}
