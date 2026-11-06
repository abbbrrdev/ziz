package osm

import (
	"context"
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
