package osm

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A tiny Astana: a building with an address, a mall around a café, a
// street, a district polygon.
const geoContext = "\x1e" + `{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[71.4300,51.1300],[71.4304,51.1300],[71.4304,51.1303],[71.4300,51.1303],[71.4300,51.1300]]]},"properties":{"building":"yes","addr:street":"проспект Мангилик Ел","addr:housenumber":"55"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Polygon","coordinates":[[[71.4100,51.1300],[71.4120,51.1300],[71.4120,51.1315],[71.4100,51.1315],[71.4100,51.1300]]]},"properties":{"shop":"mall","name":"Хан Шатыр"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"LineString","coordinates":[[71.4500,51.1400],[71.4600,51.1400]]},"properties":{"highway":"residential","name":"улица Кенесары"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"MultiPolygon","coordinates":[[[[71.30,51.00],[71.60,51.00],[71.60,51.20],[71.30,51.20],[71.30,51.00]]]]},"properties":{"boundary":"administrative","admin_level":"9","name":"Есиль"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.4,51.1]},"properties":{"boundary":"administrative","admin_level":"2","name":"Казахстан"}}
`

const geoPlaces = "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.4302,51.1301]},"properties":{"@type":"node","@id":1,"name":"Тәп-Тәтті","shop":"confectionery","phone":"+77051112233","opening_hours":"08:00-21:00"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.4110,51.1307]},"properties":{"@type":"node","@id":2,"name":"Тәп-Тәтті","shop":"confectionery","phone":"+77051112244"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.4550,51.1405]},"properties":{"@type":"node","@id":3,"name":"Тәп-Тәтті","shop":"confectionery","phone":"+77051112255"}}
` + "\x1e" + `{"type":"Feature","geometry":{"type":"Point","coordinates":[71.4400,51.1600]},"properties":{"@type":"node","@id":4,"name":"Тәп-Тәтті","shop":"confectionery","addr:street":"Сарайшык","addr:housenumber":"5"}}
`

func TestEnrichFileGivesAddresses(t *testing.T) {
	dir := t.TempDir()
	pp, cp, out := filepath.Join(dir, "p"), filepath.Join(dir, "c"), filepath.Join(dir, "out")
	_ = os.WriteFile(pp, []byte(geoPlaces), 0o600)
	_ = os.WriteFile(cp, []byte(geoContext), 0o600)
	st, err := EnrichFile(pp, cp, out)
	if err != nil {
		t.Fatal(err)
	}
	if st.Places != 4 || st.House != 1 || st.Street != 1 || st.HadAddress != 1 || st.NoAddress != 1 || st.Landmark != 1 {
		t.Fatalf("stats %+v", st)
	}
	got, err := NewLocal(out).Search(context.Background(), "Тәп-Тәтті", 51.13, 71.43, 30000, 10, time.Now())
	if err != nil || len(got) != 4 {
		t.Fatalf("search: %v %d", err, len(got))
	}
	by := map[string]string{}
	for _, p := range got {
		by[p.ID] = p.Address + "|" + p.Landmark + "|" + p.District
	}
	want := map[string]string{
		"osm:node/1": "пр. Мангилик Ел 55||район Есиль", // no addr:* — nearest building
		"osm:node/2": "|ТРЦ Хан Шатыр|район Есиль",      // inside a mall
		"osm:node/3": "ул. Кенесары||район Есиль",       // street only
		"osm:node/4": "Сарайшык 5||район Есиль",         // own address kept
	}
	for id, w := range want {
		if by[id] != w {
			t.Errorf("%s = %q, want %q", id, by[id], w)
		}
	}
}

func TestLookupFarFromEverything(t *testing.T) {
	g := &Geocoder{}
	if err := g.LoadFile(writeTemp(t, geoContext), nil); err != nil {
		t.Fatal(err)
	}
	if r := g.Lookup(52.0, 76.0); r != (GeoResult{}) {
		t.Fatalf("got %+v", r)
	}
	if r := g.Lookup(51.1301, 71.4302); r.Address() != "пр. Мангилик Ел 55" {
		t.Fatalf("got %+v", r)
	}
}

func writeTemp(t *testing.T, s string) string {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestFormatAddressShortensStreetType(t *testing.T) {
	g := GeoResult{Street: "Абая даңғылы", House: "10"}
	if !strings.HasPrefix(g.Address(), "Абая") {
		t.Fatal(g.Address())
	}
}
