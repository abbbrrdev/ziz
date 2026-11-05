package rates

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

const sample = `<?xml version="1.0" encoding="utf-8"?>
<rss version="2.0">
<channel>
<title>Official exchange rates of National Bank of Republic Kazakhstan</title>
<item><title>AUD</title><pubDate>05.11.2026</pubDate><description>317.49</description><quant>1</quant><index>UP</index><change>+1.21</change><link></link></item>
<item><title>USD</title><pubDate>05.11.2026</pubDate><description>452.91</description><quant>1</quant><index>DOWN</index><change>-0.35</change><link></link></item>
<item><title>EUR</title><pubDate>05.11.2026</pubDate><description>509.43</description><quant>1</quant><index>UP</index><change>+2.73</change><link></link></item>
<item><title>RUB</title><pubDate>05.11.2026</pubDate><description>5.53</description><quant>1</quant><index>DOWN</index><change>-0.05</change><link></link></item>
<item><title>AMD</title><pubDate>05.11.2026</pubDate><description>12.58</description><quant>10</quant><index>DOWN</index><change>-0.08</change><link></link></item>
</channel>
</rss>`

func TestRates(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(sample))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), FeedURL: srv.URL}

	rs, err := c.Rates(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 {
		t.Fatalf("got %d rates, want 3 (USD/EUR/RUB only): %+v", len(rs), rs)
	}
	if rs["USD"].KZT != 452.91 || rs["USD"].Change != -0.35 {
		t.Fatalf("USD: %+v", rs["USD"])
	}
	if rs["EUR"].KZT != 509.43 || rs["EUR"].Change != 2.73 {
		t.Fatalf("EUR: %+v", rs["EUR"])
	}
	if rs["RUB"].KZT != 5.53 {
		t.Fatalf("RUB: %+v", rs["RUB"])
	}
}

func TestRatesHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), FeedURL: srv.URL}
	if _, err := c.Rates(context.Background()); err == nil {
		t.Fatal("expected error")
	}
}

func TestRatesEmptyFeed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss version="2.0"><channel></channel></rss>`))
	}))
	defer srv.Close()
	c := &Client{HTTP: srv.Client(), FeedURL: srv.URL}
	if _, err := c.Rates(context.Background()); err == nil {
		t.Fatal("expected error for empty feed")
	}
}
