package watch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const rssFixture = `<?xml version="1.0"?>
<rss version="2.0"><channel>
<title>Объявления</title>
<item><title>2-комнатная квартира, Есиль</title><link>https://example.test/a/1</link>
<guid>a1</guid><description>Без посредников, 250 000 ₸/мес</description></item>
<item><title>3-комнатная квартира, Алматы</title><link>https://example.test/a/2</link>
<guid>a2</guid><description>С ремонтом, 180 тыс в месяц</description></item>
</channel></rss>`

const atomFixture = `<?xml version="1.0"?>
<feed xmlns="http://www.w3.org/2005/Atom">
<entry><title>iPhone 17 Pro</title><id>b1</id><link rel="alternate" href="https://example.test/b/1"/>
<summary>Новая цена 8 млн тенге</summary></entry>
</feed>`

func TestFeedSourceParsesRSS(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != UserAgent {
			t.Errorf("User-Agent = %q, want honest %q", ua, UserAgent)
		}
		w.Write([]byte(rssFixture))
	}))
	defer srv.Close()

	src := FeedSource{HTTP: srv.Client()}
	items, err := src.Fetch(context.Background(), Watch{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 {
		t.Fatalf("got %d items, want 2: %+v", len(items), items)
	}
	if items[0].ID != "a1" || items[0].URL != "https://example.test/a/1" {
		t.Fatalf("item 0 = %+v", items[0])
	}
	if items[0].Price != 250000 {
		t.Fatalf("item 0 price = %v, want 250000 parsed from description", items[0].Price)
	}
	if items[1].Price != 180000 {
		t.Fatalf("item 1 price = %v, want 180000 (180 тыс)", items[1].Price)
	}
}

func TestFeedSourceParsesAtom(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(atomFixture))
	}))
	defer srv.Close()

	src := FeedSource{HTTP: srv.Client()}
	items, err := src.Fetch(context.Background(), Watch{URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("got %d items, want 1", len(items))
	}
	if items[0].ID != "b1" || items[0].URL != "https://example.test/b/1" {
		t.Fatalf("item = %+v", items[0])
	}
	if items[0].Price != 8_000_000 {
		t.Fatalf("price = %v, want 8000000 (8 млн)", items[0].Price)
	}
}

func TestFeedSourceRejectsNonFeedResponse(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte("<html><body>not a feed</body></html>"))
	}))
	defer srv.Close()

	src := FeedSource{HTTP: srv.Client()}
	if _, err := src.Fetch(context.Background(), Watch{URL: srv.URL}); err == nil {
		t.Fatal("non-feed HTML must not be silently accepted")
	}
}

func TestFeedSourcePropagatesHTTPStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	src := FeedSource{HTTP: srv.Client()}
	if _, err := src.Fetch(context.Background(), Watch{URL: srv.URL}); err == nil {
		t.Fatal("a 403 must surface as an error, not an empty result")
	}
}

func TestParsePriceVariants(t *testing.T) {
	cases := []struct {
		text string
		want float64
		ok   bool
	}{
		{"250 000 ₸", 250000, true},
		{"180 тыс в месяц", 180000, true},
		{"8 млн тенге", 8_000_000, true},
		{"500000 KZT", 500000, true},
		{"просто текст без цены", 0, false},
		{"3-комнатная квартира", 0, false}, // "3" alone must not be mistaken for a price
	}
	for _, c := range cases {
		got, ok := ParsePrice(c.text)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("ParsePrice(%q) = (%v, %v), want (%v, %v)", c.text, got, ok, c.want, c.ok)
		}
	}
}

func TestNBKRateSourceParsesOfficialRateFromFakeFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if ua := r.Header.Get("User-Agent"); ua != UserAgent {
			t.Errorf("User-Agent = %q, want %q", ua, UserAgent)
		}
		w.Write([]byte(`<?xml version="1.0"?><rss><channel>
			<item><title>USD</title><description>521.35</description><quant>1</quant></item>
			<item><title>RUB</title><description>6.82</description><quant>10</quant></item>
		</channel></rss>`))
	}))
	defer srv.Close()

	items, err := (NBKRateSource{HTTP: srv.Client(), FeedURL: srv.URL}).Fetch(context.Background(), Watch{Currency: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].Price != 521.35 || items[0].ID != "nbk-USD" {
		t.Fatalf("items = %+v", items)
	}
}
