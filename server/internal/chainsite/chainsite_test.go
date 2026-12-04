package chainsite

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

const contacts = `<html><body><h1>Наши кондитерские</h1>
<ul><li>Астана, проспект Мәңгілік Ел, д. 55 <br>тел.: +7 (705) 111-22-33</li>
<li>ул. Кенесары 40/1, ТЦ Кенесары<br>8 705 111 22 44</li>
<li>Сарайшык көшесі 5 — +7 705 111 22 55</li></ul>
<script>var x = "ул. Скрипт 1";</script></body></html>`

func TestAddressesFromContactsPageCachedAndMatched(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /admin\n"))
		case "/contacts":
			w.Write([]byte(contacts))
		case "/":
			w.Write([]byte("<html>Торты на заказ</html>"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	c := New(filepath.Join(t.TempDir(), "chainsites.json"))
	c.Now = func() time.Time { return now }
	got := c.Addresses(context.Background(), srv.URL+"/")
	if len(got) != 3 {
		t.Fatalf("entries %+v", got)
	}
	if got[0].Phones[0] != "+77051112233" || got[1].Phones[0] != "+77051112244" {
		t.Fatalf("phones %+v", got)
	}
	// The branch from OSM: street from geocoding, no number → the site's entry.
	e, ok := Match(got, "", "пр. Мангилик Ел")
	if !ok || Tidy(e.Address) != "пр. Мәңгілік Ел 55" {
		t.Fatalf("match %+v %v → %q", e, ok, Tidy(e.Address))
	}
	if e, ok := Match(got, "+7 705 111 22 55", ""); !ok || Tidy(e.Address) != "Сарайшык көшесі 5" {
		t.Fatalf("phone match %+v %v", e, ok)
	}
	if _, ok := Match(got, "", "ул. Абая"); ok {
		t.Fatal("unexpected match")
	}

	before := hits.Load()
	c2 := New(c.Path) // a restart reads the cache file
	c2.Now = func() time.Time { return now.Add(6 * 24 * time.Hour) }
	if len(c2.Addresses(context.Background(), srv.URL)) != 3 || hits.Load() != before {
		t.Fatal("cache not used within 7 days")
	}
	c2.Now = func() time.Time { return now.Add(8 * 24 * time.Hour) }
	c2.Addresses(context.Background(), srv.URL)
	if hits.Load() == before {
		t.Fatal("cache not refreshed after 7 days")
	}
}

func TestRobotsAndForbiddenHosts(t *testing.T) {
	var pages atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.Write([]byte("User-agent: *\nDisallow: /\n"))
			return
		}
		pages.Add(1)
		w.Write([]byte(contacts))
	}))
	defer srv.Close()
	if got := New("").Addresses(context.Background(), srv.URL); got != nil || pages.Load() != 0 {
		t.Fatalf("robots.txt ignored: %v, %d pages", got, pages.Load())
	}
	for _, u := range []string{"https://2gis.kz/astana/firm/1", "https://yandex.kz/maps/org/1", "https://instagram.com/taptatti", "ftp://x.kz"} {
		if Allowed(u) {
			t.Fatalf("%s allowed", u)
		}
	}
}
