package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/rauan/ziz/internal/chainsite"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/twogis"
)

var astana = kino.City{Name: "Астана", Lat: 51.13, Lon: 71.43}

func TestChainSiteFillsMissingAddresses(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nAllow: /\n"))
		case "/contacts":
			w.Write([]byte(`<li>проспект Мангилик Ел, 55, тел. +7 705 111 22 33</li><li>ул. Кенесары, 40 — 8 705 111 22 44</li>`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetPlaces(&fakeFinder{source: "OpenStreetMap", found: []places.Place{
		{ID: "1", Name: "Тәп-Тәтті", Phones: []string{"+77051112233"}, Website: site.URL, Lat: 51.12, Lon: 71.42},                                // no address
		{ID: "2", Name: "Тәп-Тәтті", Address: "ул. Кенесары", Phones: []string{"+77059999999"}, Lat: 51.16, Lon: 71.45},                          // street only
		{ID: "3", Name: "Тәп-Тәтті", Address: "Сарайшык 5", Landmark: "ТРЦ Хан Шатыр", Phones: []string{"+77050000000"}, Lat: 51.13, Lon: 71.40}, // already fine
	}})
	a.SetBranchAddressSources(chainsite.New(filepath.Join(t.TempDir(), "chainsites.json")), nil) // no ZIZ_2GIS_KEY
	got, err := a.chainBranches(context.Background(), astana, "Тәп-Тәтті", nil)
	if err != nil || len(got) != 3 {
		t.Fatalf("%v %+v", err, got)
	}
	want := []string{"пр. Мангилик Ел 55", "ул. Кенесары 40", "Сарайшык 5"}
	for i, w := range want {
		if got[i].Address != w {
			t.Errorf("branch %d address %q, want %q", i, got[i].Address, w)
		}
	}
	if got[2].Landmark != "ТРЦ Хан Шатыр" {
		t.Fatalf("landmark lost: %+v", got[2])
	}
}

func TestTwoGISOnlyForBranchesStillWithoutAddress(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"meta":{"code":200},"result":{"items":[
			{"id":"1_a","name":"Тәп-Тәтті","address_name":"Достык, 9","point":{"lat":51.1001,"lon":71.4001}},
			{"id":"2_b","name":"Другая кондитерская","address_name":"Абая, 1","point":{"lat":51.2,"lon":71.5}}]}}`))
	}))
	defer srv.Close()
	a, _ := newTestAgent(t, &scriptedLLM{})
	finder := &fakeFinder{source: "OpenStreetMap", found: []places.Place{
		{ID: "1", Name: "Тәп-Тәтті", Phones: []string{"+77051112233"}, Lat: 51.1, Lon: 71.4},
		{ID: "2", Name: "Тәп-Тәтті", Address: "Сарайшык 5", Phones: []string{"+77051112244"}, Lat: 51.13, Lon: 71.40},
	}}
	a.SetPlaces(finder)
	m := twogis.NewMetered("demo", filepath.Join(t.TempDir(), "twogis.json"), make([]byte, 32), 10, nil)
	m.Client.BaseURL = srv.URL
	a.SetBranchAddressSources(nil, m)
	for i := 0; i < 2; i++ {
		got, err := a.chainBranches(context.Background(), astana, "Тәп-Тәтті", nil)
		if err != nil || got[0].Address != "Достык, 9" || got[1].Address != "Сарайшык 5" {
			t.Fatalf("%v %+v", err, got)
		}
	}
	if calls.Load() != 1 || m.RequestsMonth() != 1 {
		t.Fatalf("2GIS calls %d, counter %d — the second search must come from the cache", calls.Load(), m.RequestsMonth())
	}
	// Every branch has an address: 2GIS is not asked at all.
	finder.found[0].Address = "ул. Кенесары 40"
	if _, err := a.chainBranches(context.Background(), astana, "Тәп-Тәтті", nil); err != nil || m.RequestsMonth() != 1 {
		t.Fatalf("2GIS asked although addresses are known: %v %d", err, m.RequestsMonth())
	}
}

func TestBranchesWithoutAnyAddressSourceStillWork(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetPlaces(&fakeFinder{source: "OpenStreetMap", found: []places.Place{
		{ID: "1", Name: "Тәп-Тәтті", Phones: []string{"+77051112233"}, District: "район Есиль", Lat: 51.1, Lon: 71.4},
	}})
	got, err := a.chainBranches(context.Background(), astana, "Тәп-Тәтті", nil)
	if err != nil || len(got) != 1 || got[0].Label() != "район Есиль" {
		t.Fatalf("%v %+v", err, got)
	}
}
