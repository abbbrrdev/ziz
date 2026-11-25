package app

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/netguard"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/watch"
)

// domainRateLimit is the task's own "запросы к одному домену — не чаще 1 в
// 5 с суммарно" — shared across every watch, not per watch, so two people
// watching the same site don't double its load.
const domainRateLimit = 5 * time.Second

// watchManager implements agent.WatchActions and runs the background
// polling loop (see watchListings in serve.go's startWatchers). Delivery of
// a match is plain text through the ordinary router — not a rich card —
// since the one thing that matters here is a reliable, undeduplicated
// notification; "Не то"/"Остановить" are handled as ordinary chat replies
// (watch_cancel, and the model excluding a description next time), not
// buttons.
type watchManager struct {
	a       *app
	r       router
	store   *watch.Store
	http    *http.Client
	sources watch.Registry

	domainMu   sync.Mutex
	domainNext map[string]time.Time
}

func newWatchManager(a *app, r router, st *watch.Store) *watchManager {
	client := netguard.NewHTTPClient(20 * time.Second)
	return &watchManager{
		a:     a,
		r:     r,
		store: st,
		http:  client,
		sources: watch.Registry{
			"feed":               watch.FeedSource{HTTP: client},
			watch.SourceNBKRates: watch.NBKRateSource{HTTP: client},
		},
		domainNext: map[string]time.Time{},
	}
}

// CreateNBKRate starts a threshold watch for the fixed official NBK RSS
// source. Access was verified before adding this source (see watch.md), so a
// person never supplies an arbitrary URL under the National Bank's name.
func (wm *watchManager) CreateNBKRate(_ context.Context, owner, query, currency string, threshold float64, direction string) (watch.Watch, error) {
	if n, limit := wm.store.CountActive(owner), wm.a.cfg.WatchersPerUser; n >= limit {
		return watch.Watch{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] already %d active watches (limit %d) — stop one (watch_cancel) to add a new one", n, limit)
	}
	now := wm.a.now()
	return wm.store.Create(watch.Watch{
		Owner: owner, Query: query, Source: watch.SourceNBKRates, URL: watch.NBKRatesURL,
		Currency: strings.ToUpper(strings.TrimSpace(currency)), Threshold: threshold, ThresholdDirection: strings.ToLower(strings.TrimSpace(direction)),
		ExpiresAt: now.AddDate(0, 0, wm.a.cfg.WatchExpiryDays),
	})
}

// Create implements agent.WatchActions.
func (wm *watchManager) Create(ctx context.Context, owner, query, rawURL string, priceMin, priceMax float64) (watch.Watch, error) {
	if n, limit := wm.store.CountActive(owner), wm.a.cfg.WatchersPerUser; n >= limit {
		return watch.Watch{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] already %d active watches (limit %d) — stop one (watch_cancel) to add a new one", n, limit)
	}
	ok, reason, err := watch.CheckAccess(ctx, wm.http, rawURL)
	if err != nil {
		return watch.Watch{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] doesn't look like a working link: %w", err)
	}
	if !ok {
		return watch.Watch{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] can't watch this site: %s", reason)
	}
	now := wm.a.now()
	return wm.store.Create(watch.Watch{
		Owner: owner, Query: query, Source: "feed", URL: rawURL,
		PriceMin: priceMin, PriceMax: priceMax,
		ExpiresAt: now.AddDate(0, 0, wm.a.cfg.WatchExpiryDays),
	})
}

// List implements agent.WatchActions.
func (wm *watchManager) List(owner string) []watch.Watch { return wm.store.List(owner) }

// Cancel implements agent.WatchActions: resolves fragment by substring
// match on the person's own active watches, so "хватит следить за аренду"
// works without the model ever seeing an opaque id.
func (wm *watchManager) Cancel(owner, fragment string) ([]string, error) {
	matches := wm.store.FindActiveByQuery(owner, fragment)
	if len(matches) == 0 {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] no active watch with that description found")
	}
	if len(matches) > 1 {
		names := make([]string, len(matches))
		for i, m := range matches {
			names[i] = m.Query
		}
		return names, nil
	}
	if err := wm.store.Cancel(owner, matches[0].ID); err != nil {
		return nil, err
	}
	return []string{matches[0].Query}, nil
}

// watchListings is the background poller started from startWatchers
// (serve.go) when ZIZ_WATCHERS=on. It ticks every minute; whether any given
// Watch is actually due depends on its own NextCheck (internal/watch.Store).
func (a *app) watchListings(ctx context.Context, wm *watchManager) {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		wm.tick(ctx)
	}
}

func (wm *watchManager) tick(ctx context.Context) {
	now := wm.a.now()
	for _, exp := range wm.store.Sweep(now) {
		text := fmt.Sprintf("Наблюдение «%s» истекло (прошло %d дней) — если всё ещё актуально, попроси завести его заново.",
			exp.Query, wm.a.cfg.WatchExpiryDays)
		if err := wm.r.Send(ctx, exp.Owner, text); err == nil {
			_ = wm.a.store.AppendHistory(exp.Owner, store.Turn{Role: "assistant", Text: text, At: now})
		}
	}
	for _, w := range wm.store.Due(now) {
		wm.checkOne(ctx, w, now)
	}
}

// checkOne fetches, hard-filters, dedups, soft-matches and notifies for a
// single due Watch. Quiet hours and a global proactive opt-out skip the
// whole check (same as internal/app/recipe.go's hourly trigger) rather than
// fetch and then discard — next tick tries again.
func (wm *watchManager) checkOne(ctx context.Context, w watch.Watch, now time.Time) {
	u := wm.a.store.User(w.Owner, 0)
	if !u.ProactiveEnabled() || mail.QuietHours(now.In(wm.a.cfg.Location)) {
		return
	}
	if !wm.allowDomain(w.URL, now) {
		return // domain-throttled this minute; retried on the next tick, NextCheck untouched
	}
	defer func() { _ = wm.store.Touch(w.ID, now) }()

	src, ok := wm.sources.Get(w.Source)
	if !ok {
		wm.a.log.Warn("watch: unknown source", "id", w.ID, "source", w.Source)
		return
	}
	items, err := src.Fetch(ctx, w)
	if err != nil {
		wm.a.log.Warn("watch: fetch", "id", w.ID, "url", w.URL, "err", err)
		return
	}
	if w.IsThresholdWatch() {
		wm.checkThreshold(ctx, w, items, now)
		return
	}
	for _, it := range items {
		if !w.MatchHard(it) {
			continue
		}
		hash := it.Hash()
		if wm.store.Seen(w.ID, hash) {
			continue
		}
		if !wm.store.NotifyBudgetLeft(w.ID, now, wm.a.cfg.WatchMaxDay) {
			break
		}
		matched, reason, err := wm.a.agent.JudgeWatchItem(ctx, w.Query, it)
		if err != nil {
			wm.a.log.Warn("watch: judge", "id", w.ID, "err", err)
			continue
		}
		if !matched {
			continue
		}
		text := notifyText(w, it, reason)
		if err := wm.r.Send(ctx, w.Owner, text); err != nil {
			wm.a.log.Warn("watch: notify", "id", w.ID, "err", err)
			continue
		}
		_ = wm.a.store.AppendHistory(w.Owner, store.Turn{Role: "assistant", Text: text, At: now})
		if err := wm.store.RecordMatch(w.ID, hash, now); err != nil {
			wm.a.log.Warn("watch: record match", "id", w.ID, "err", err)
		}
	}
}

// checkThreshold notifies when the rate/price enters the requested side of
// the boundary. A later reversal records the reset silently, so the next
// entry alerts exactly once again. задача 47 added a second case on top of
// that NBK-rate shape: a watch with ReNotifyDropFraction > 0 (flights) also
// re-alerts while staying on the same side, if the value has fallen a
// further ReNotifyDropFraction below whatever it was at the last alert —
// "следи и скажи... и при снижении ещё на 10%+".
func (wm *watchManager) checkThreshold(ctx context.Context, w watch.Watch, items []watch.Item, now time.Time) {
	if len(items) != 1 || items[0].Price <= 0 {
		wm.a.log.Warn("watch: threshold source returned no rate", "id", w.ID)
		return
	}
	value := items[0].Price
	met := w.ThresholdMatches(value)
	known, wasMet, lastNotified, err := wm.store.ThresholdState(w.ID)
	if err != nil {
		wm.a.log.Warn("watch: threshold state", "id", w.ID, "err", err)
		return
	}
	if !known {
		if err := wm.store.RecordThresholdState(w.ID, met); err != nil {
			wm.a.log.Warn("watch: record threshold state", "id", w.ID, "err", err)
		}
		return
	}
	if !met {
		if wasMet { // a reversal back over the boundary — reset for the next crossing
			if err := wm.store.RecordThresholdState(w.ID, false); err != nil {
				wm.a.log.Warn("watch: reset threshold state", "id", w.ID, "err", err)
			}
		}
		return
	}
	freshCrossing := !wasMet
	furtherDrop := wasMet && w.ReNotifyDropFraction > 0 && lastNotified > 0 && value <= lastNotified*(1-w.ReNotifyDropFraction)
	if !freshCrossing && !furtherDrop {
		return
	}
	if !wm.store.NotifyBudgetLeft(w.ID, now, wm.a.cfg.WatchMaxDay) {
		if freshCrossing {
			_ = wm.store.RecordThresholdState(w.ID, true)
		}
		return
	}
	text := thresholdNotifyText(w, items[0])
	if err := wm.r.Send(ctx, w.Owner, text); err != nil {
		wm.a.log.Warn("watch: threshold notify", "id", w.ID, "err", err)
		return // retain the prior state and retry on the next poll
	}
	_ = wm.a.store.AppendHistory(w.Owner, store.Turn{Role: "assistant", Text: text, At: now})
	if err := wm.store.RecordThresholdCrossing(w.ID, true, value, now); err != nil {
		wm.a.log.Warn("watch: record threshold crossing", "id", w.ID, "err", err)
	}
}

func thresholdNotifyText(w watch.Watch, it watch.Item) string {
	if w.Source == watch.SourceFlights {
		return fmt.Sprintf("🔔 Нашёл дешевле: %s\n%.0f ₸ — %s\n\nЦены из кэша Aviasales, точная цена — на сайте при покупке.\nСкажи «перестань следить за билетами», если больше не актуально.",
			w.Query, it.Price, it.URL)
	}
	direction := "выше"
	if w.ThresholdDirection == "below" {
		direction = "ниже"
	}
	return fmt.Sprintf("🔔 Курс %s Нацбанка РК %s %.2f ₸\nСейчас: %.2f ₸ за 1 %s.\n\nСкажи «хватит следить за %s», если больше не актуально.",
		w.Currency, direction, w.Threshold, it.Price, w.Currency, w.Query)
}

func notifyText(w watch.Watch, it watch.Item, reason string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "🔔 Новое по «%s»\n**%s**", w.Query, strings.TrimSpace(it.Title))
	if d := strings.TrimSpace(it.Description); d != "" {
		if len(d) > 240 {
			d = d[:240] + "…"
		}
		fmt.Fprintf(&b, "\n%s", d)
	}
	if it.Price > 0 {
		fmt.Fprintf(&b, "\nЦена: %.0f ₸", it.Price)
	}
	if it.URL != "" {
		fmt.Fprintf(&b, "\nОткрыть: %s", it.URL)
	}
	b.WriteString("\n\nСкажи «хватит следить за " + w.Query + "», если больше не актуально.")
	return b.String()
}

// allowDomain enforces the shared per-domain rate limit (domainRateLimit),
// recording the attempt even when it's refused isn't needed — a refusal
// means no request was made at all.
func (wm *watchManager) allowDomain(rawURL string, now time.Time) bool {
	host := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		host = u.Host
	}
	wm.domainMu.Lock()
	defer wm.domainMu.Unlock()
	if next, ok := wm.domainNext[host]; ok && now.Before(next) {
		return false
	}
	wm.domainNext[host] = now.Add(domainRateLimit)
	return true
}
