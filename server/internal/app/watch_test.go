package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/watch"
	"github.com/rauan/ziz/internal/weather"
)

// newWatchTestApp builds a minimal *app wired for watchManager tests:
// llmReply is returned verbatim for every LLM call (JudgeWatchItem expects
// strict JSON), now is the fixed clock the test controls.
func newWatchTestApp(t *testing.T, llmReply string, now time.Time) (*app, *watchManager, *fakeIMessage) {
	t.Helper()
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	ws, err := watch.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	ws.SetClock(func() time.Time { return now })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	llm := &stubLLM{text: llmReply}
	ag := agent.New(llm, kino.New(), weather.New(), rates.New(), st, time.UTC, 1, log, nil)
	a := &app{
		cfg:     &config.Config{Location: time.UTC, WatchersPerUser: 5, WatchExpiryDays: 14, WatchMaxDay: 10},
		log:     log,
		store:   st,
		agent:   ag,
		watches: ws,
		clock:   func() time.Time { return now },
	}
	im := &fakeIMessage{}
	r := router{im: im}
	wm := newWatchManager(a, r, ws)
	a.watchManager = wm
	return a, wm, im
}

// newTestFeedServer starts an HTTPS test server (Watch.Validate requires an
// https:// URL) and points wm's HTTP client at its self-signed cert, so
// fetches in the test actually reach it instead of failing TLS verification
// against the real netguard client newWatchManager built by default.
func newTestFeedServer(t *testing.T, wm *watchManager, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	wm.http = srv.Client()
	wm.sources["feed"] = watch.FeedSource{HTTP: srv.Client()}
	return srv
}

func TestWatchManagerCreateEnforcesPerUserLimit(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	a, wm, _ := newWatchTestApp(t, "{}", now)
	a.cfg.WatchersPerUser = 1

	srv := newTestFeedServer(t, wm, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })

	if _, err := wm.Create(context.Background(), "tg:1", "аренда", srv.URL+"/feed.xml", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := wm.Create(context.Background(), "tg:1", "ещё одно", srv.URL+"/feed2.xml", 0, 0); err == nil {
		t.Fatal("second watch must be refused once the per-user limit is reached")
	}
}

func TestWatchManagerCreateRefusesResearchedBlockedSite(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	_, wm, _ := newWatchTestApp(t, "{}", now)
	_, err := wm.Create(context.Background(), "tg:1", "аренда", "https://krisha.kz/a/show/1", 0, 0)
	if err == nil || !strings.Contains(err.Error(), "can't watch this site") {
		t.Fatalf("err = %v, want a refusal naming the site", err)
	}
}

func TestWatchManagerCancelDisambiguatesAndSucceeds(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	_, wm, _ := newWatchTestApp(t, "{}", now)
	srv := newTestFeedServer(t, wm, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })

	if _, err := wm.Create(context.Background(), "tg:1", "аренда в Есиле", srv.URL+"/a", 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := wm.Create(context.Background(), "tg:1", "аренда в Алмалы", srv.URL+"/b", 0, 0); err != nil {
		t.Fatal(err)
	}

	matched, err := wm.Cancel("tg:1", "аренда")
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) != 2 {
		t.Fatalf("ambiguous fragment must list both: %v", matched)
	}
	if len(wm.List("tg:1")) != 2 {
		t.Fatal("an ambiguous cancel attempt must not cancel anything")
	}

	matched, err = wm.Cancel("tg:1", "есиле")
	if err != nil {
		t.Fatal(err)
	}
	if len(matched) != 1 || matched[0] != "аренда в Есиле" {
		t.Fatalf("matched = %v", matched)
	}
	if len(wm.List("tg:1")) != 1 {
		t.Fatal("cancelled watch must no longer be active")
	}

	if _, err := wm.Cancel("tg:1", "машина"); err == nil {
		t.Fatal("no match must be an error, not an empty slice")
	}
}

const rentFeed = `<?xml version="1.0"?><rss version="2.0"><channel>
<item><title>2-комнатная, Есиль</title><link>https://example.test/a/1</link><guid>a1</guid>
<description>Без посредников, 250 000 ₸</description></item>
</channel></rss>`

func TestTickDeliversMatchAndDedupsOnNextTick(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	a, wm, im := newWatchTestApp(t, `{"match": true, "reason": "подходит"}`, now)
	srv := newTestFeedServer(t, wm, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(rentFeed))
	})
	w, err := wm.Create(context.Background(), "+77011234567", "аренда в Есиле без посредников", srv.URL, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	wm.tick(context.Background())
	if len(im.sent) != 1 {
		t.Fatalf("sent = %v, want exactly one notification", im.sent)
	}
	if !strings.Contains(im.sent[0], "2-комнатная, Есиль") {
		t.Fatalf("notification text = %q", im.sent[0])
	}
	if !strings.Contains(im.sent[0], "https://example.test/a/1") {
		t.Fatalf("notification must include the listing link: %q", im.sent[0])
	}

	got, _ := a.watches.Get(w.ID)
	if got.Hits != 1 {
		t.Fatalf("Hits = %d, want 1", got.Hits)
	}

	// Force the watch due again, same feed, same item: must not re-notify.
	if err := a.watches.Touch(w.ID, now.Add(-2*watch.MinInterval)); err != nil {
		t.Fatal(err)
	}
	wm.tick(context.Background())
	if len(im.sent) != 1 {
		t.Fatalf("sent = %v, the same item must not be delivered twice", im.sent)
	}
}

func TestNBKRateThresholdAlertsOnlyOnCrossingAndAfterReset(t *testing.T) {
	start := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	_, wm, im := newWatchTestApp(t, `{"match": false, "reason": "not used for rates"}`, start)
	rate := 519.0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`<rss><channel><item><title>USD</title><description>` + strconv.FormatFloat(rate, 'f', 2, 64) + `</description><quant>1</quant></item></channel></rss>`))
	}))
	defer srv.Close()
	wm.sources[watch.SourceNBKRates] = watch.NBKRateSource{HTTP: srv.Client(), FeedURL: srv.URL}

	w, err := wm.CreateNBKRate(context.Background(), "+77011234567", "курс доллара выше 520", "USD", 520, "above")
	if err != nil {
		t.Fatal(err)
	}
	values := []float64{519, 521, 522, 519, 521}
	for i, value := range values {
		rate = value
		wm.checkOne(context.Background(), w, start.Add(time.Duration(i)*domainRateLimit))
	}
	if len(im.sent) != 2 {
		t.Fatalf("sent = %v, want alerts only for the two upward crossings", im.sent)
	}
	for _, text := range im.sent {
		if !strings.Contains(text, "Курс USD") || !strings.Contains(text, "выше 520.00") {
			t.Fatalf("threshold notification = %q", text)
		}
	}
	got, _ := wm.store.Get(w.ID)
	if got.Hits != 2 || !got.ThresholdKnown || !got.ThresholdMet {
		t.Fatalf("threshold state = %+v", got)
	}
}

func TestTickSkipsDuringQuietHours(t *testing.T) {
	quiet := time.Date(2026, 11, 14, 23, 0, 0, 0, time.UTC) // 23:00 is inside 22:00-09:00
	_, wm, im := newWatchTestApp(t, `{"match": true, "reason": "x"}`, quiet)
	srv := newTestFeedServer(t, wm, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" { // Create's own access check, unrelated to quiet hours
			http.NotFound(w, r)
			return
		}
		t.Error("quiet hours must skip the feed fetch entirely, not just the send")
	})
	if _, err := wm.Create(context.Background(), "+77011234567", "аренда", srv.URL, 0, 0); err != nil {
		t.Fatal(err)
	}
	wm.tick(context.Background())
	if len(im.sent) != 0 {
		t.Fatalf("sent = %v, want nothing during quiet hours", im.sent)
	}
}

func TestTickRespectsDailyNotificationBudget(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	a, wm, im := newWatchTestApp(t, `{"match": true, "reason": "x"}`, now)
	n := 0
	srv := newTestFeedServer(t, wm, func(w http.ResponseWriter, r *http.Request) {
		n++
		// A fresh distinct item every fetch, so the budget — not dedup — is what's tested.
		id := strconv.Itoa(n)
		w.Write([]byte(`<rss version="2.0"><channel><item><title>Item ` + id + `</title><link>https://example.test/` + id + `</link>` +
			`<guid>g` + id + `</guid><description>без посредников</description></item></channel></rss>`))
	})
	a.cfg.WatchMaxDay = 1
	w, err := wm.Create(context.Background(), "+77011234567", "без посредников", srv.URL, 0, 0)
	if err != nil {
		t.Fatal(err)
	}

	wm.tick(context.Background())
	if len(im.sent) != 1 {
		t.Fatalf("first tick: sent = %v, want 1", im.sent)
	}
	if err := a.watches.Touch(w.ID, now); err != nil {
		t.Fatal(err)
	}
	wm.tick(context.Background())
	if len(im.sent) != 1 {
		t.Fatalf("after the daily budget of 1, a second distinct item must not be sent: sent = %v", im.sent)
	}
}

func TestTickSweepsExpiredWatchesWithOneNotice(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	_, wm, im := newWatchTestApp(t, "{}", now)
	w, err := wm.store.Create(watch.Watch{
		Owner: "+77011234567", Query: "аренда", Source: "feed", URL: "https://example.test/feed",
		ExpiresAt: now.Add(-time.Hour),
	})
	if err != nil {
		t.Fatal(err)
	}
	wm.tick(context.Background())
	if len(im.sent) != 1 || !strings.Contains(im.sent[0], "истекло") {
		t.Fatalf("sent = %v", im.sent)
	}
	got, _ := wm.store.Get(w.ID)
	if got.Enabled {
		t.Fatal("expired watch must be disabled")
	}
}

func TestAllowDomainRateLimitsWithinWindow(t *testing.T) {
	now := time.Date(2026, 11, 14, 12, 0, 0, 0, time.UTC)
	_, wm, _ := newWatchTestApp(t, "{}", now)
	if !wm.allowDomain("https://example.test/a", now) {
		t.Fatal("first request to a domain must be allowed")
	}
	if wm.allowDomain("https://example.test/b", now.Add(time.Second)) {
		t.Fatal("a second request to the same domain within the rate limit must be refused")
	}
	if !wm.allowDomain("https://example.test/c", now.Add(domainRateLimit+time.Second)) {
		t.Fatal("after the rate limit window, the domain must be allowed again")
	}
	if !wm.allowDomain("https://other.test/a", now.Add(time.Second)) {
		t.Fatal("a different domain must not be limited by another domain's recent request")
	}
}
