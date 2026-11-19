// Package watch lets a person say "следи за этим для меня" — a standing
// check for a new rental listing, a price drop, or new tickets — without
// Ziz polling anything a site's own rules forbid. A Watch is channel- and
// model-neutral: internal/app schedules it, fetches via a Source, and
// turns a match into a rich.Options card; internal/agent exposes it as
// watch_create/watch_list/watch_cancel and judges free-text match quality
// for items that pass the hard (coded) filters below.
package watch

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"strings"
	"time"
)

// Item is one result a Source returns for a Watch — a single rental
// listing, product offer, or event. ID should be the source's own stable
// identifier (e.g. a listing id) when available; Hash falls back to URL so
// a source that has no separate id still dedups correctly.
type Item struct {
	ID          string
	Title       string
	Description string
	Price       float64 // 0 means unknown, not free
	URL         string
	ImageURL    string
}

// Hash identifies "the same item at this price" for dedup — the task's own
// "хэш id+цена" rule: a price change on an already-seen item is a new,
// notification-worthy fact, not a duplicate.
func (it Item) Hash() string {
	id := it.ID
	if id == "" {
		id = it.URL
	}
	sum := sha256.Sum256([]byte(id + "|" + strconv.FormatFloat(it.Price, 'f', 2, 64)))
	return hex.EncodeToString(sum[:])
}

// Watch is one standing check, persisted in data/watches.json.
type Watch struct {
	ID    string
	Owner string // handle: tg:, wa:, +7…
	Query string // free-text description of what counts as a match, e.g.
	// "2 комнаты в Есиле до 250 тысяч, без посредников" — used both for
	// display and as the prompt for the soft (model) match of anything that
	// passes the hard filters below.
	Source string // registered Source name, e.g. "feed"
	URL    string // the feed/page this Watch polls

	// Currency, Threshold and ThresholdDirection describe a threshold watch
	// (official NBK currency rate, or задача 47's flight price). Empty for
	// ordinary RSS/Atom watches.
	Currency           string // ISO 4217 code, currently e.g. USD, or "KZT" for flights
	Threshold          float64
	ThresholdDirection string // "above" or "below"
	ThresholdKnown     bool   // a first observation seeds state, never alerts
	ThresholdMet       bool   // whether the last observed value matched direction

	// LastNotifiedValue/ReNotifyDropFraction (задача 47) let a threshold
	// watch alert more than once while staying on the same side of its
	// threshold — "скажи, когда дешевле X" should fire again if the price
	// then drops a further ReNotifyDropFraction (e.g. 0.10 = 10%) below
	// whatever it was at the last alert, not just once on the first
	// crossing. 0 disables this (the NBK rate watch's plain crossing-only
	// behaviour, unchanged).
	LastNotifiedValue    float64
	ReNotifyDropFraction float64

	// Params is a JSON blob for whatever a specific threshold Source needs
	// beyond the generic fields above — задача 47's flights.Query
	// (origin/destination/dates), in particular. "" for feed/nbk_rates.
	Params string

	// Hard filters: cheap, exact, resolved in code before any model call.
	// Zero means "no constraint" — an Item with Price == 0 (unknown) always
	// passes both, since there's nothing to compare.
	PriceMax float64
	PriceMin float64

	Interval time.Duration

	Seen map[string]bool // Item.Hash() already notified, never repeats

	LastCheck time.Time
	NextCheck time.Time
	Hits      int // total matches ever notified

	// NotifiedDate/NotifiedToday enforce the per-watch daily notification
	// cap (task: "не больше ZIZ_WATCH_MAX_DAY в день на наблюдение") —
	// reset whenever the date rolls over.
	NotifiedDate  string
	NotifiedToday int

	Enabled   bool
	CreatedAt time.Time
	ExpiresAt time.Time // auto-expiry: Due/active checks stop past this
}

// Active reports whether w should still be checked: enabled and not past
// its auto-expiry.
func (w Watch) Active(now time.Time) bool {
	return w.Enabled && (w.ExpiresAt.IsZero() || now.Before(w.ExpiresAt))
}

// MatchHard applies the coded part of the task's two-tier matching ("жёсткие
// фильтры — кодом; мягкие — моделью"): price bounds only, since that's the
// one filter every source can report uniformly. An item with no known price
// always passes — there's nothing to reject it on.
func (w Watch) MatchHard(it Item) bool {
	if it.Price <= 0 {
		return true
	}
	if w.PriceMax > 0 && it.Price > w.PriceMax {
		return false
	}
	if w.PriceMin > 0 && it.Price < w.PriceMin {
		return false
	}
	return true
}

// IsThresholdWatch reports whether this watch must notify only on a
// crossing (and, if ReNotifyDropFraction > 0, a further improvement after
// that), rather than treating each changed feed item as a new listing.
// Generalized past just SourceNBKRates once задача 47 added a second
// threshold source (flights) — any source that sets Threshold/
// ThresholdDirection gets this behaviour, not a hardcoded source name.
func (w Watch) IsThresholdWatch() bool {
	return w.Threshold > 0 && w.ThresholdDirection != ""
}

// ThresholdMatches reports whether value is on the alerting side of the
// threshold. A value exactly at the threshold does not satisfy "выше".
func (w Watch) ThresholdMatches(value float64) bool {
	if w.ThresholdDirection == "below" {
		return value < w.Threshold
	}
	return value > w.Threshold
}

var (
	ErrEmptyQuery = errors.New("опиши, за чем следить")
	ErrBadURL     = errors.New("нужна https-ссылка на страницу или фид")
)

// Validate checks the fields a person (via the model) controls, before
// Store.Create ever writes anything to disk.
func (w Watch) Validate() error {
	if strings.TrimSpace(w.Query) == "" {
		return ErrEmptyQuery
	}
	if !strings.HasPrefix(w.URL, "https://") {
		return ErrBadURL
	}
	if w.PriceMax > 0 && w.PriceMin > 0 && w.PriceMin > w.PriceMax {
		return errors.New("минимальная цена больше максимальной")
	}
	if w.Source == SourceNBKRates {
		if len(strings.TrimSpace(w.Currency)) != 3 {
			return errors.New("для курса нужен трёхбуквенный код валюты")
		}
		if w.Threshold <= 0 {
			return errors.New("для курса нужен положительный порог")
		}
		if w.ThresholdDirection != "above" && w.ThresholdDirection != "below" {
			return errors.New("направление порога курса: above или below")
		}
	}
	if w.Source == SourceFlights {
		if w.Threshold <= 0 {
			return errors.New("для слежения за билетами нужна положительная цена-порог")
		}
		if w.ThresholdDirection != "below" {
			return errors.New("слежение за билетами всегда ждёт снижения цены (below)")
		}
		if strings.TrimSpace(w.Params) == "" {
			return errors.New("для слежения за билетами нужны маршрут и даты")
		}
	}
	return nil
}

// bumpNotified increments today's notification count for now's date,
// resetting the counter on a new day. Call sites hold the Store's lock.
func (w *Watch) bumpNotified(now time.Time) {
	today := now.Format(time.DateOnly)
	if w.NotifiedDate != today {
		w.NotifiedDate, w.NotifiedToday = today, 0
	}
	w.NotifiedToday++
}

// notifiedOutOfBudget reports whether w has already hit maxPerDay for now's
// date.
func (w Watch) notifiedOutOfBudget(now time.Time, maxPerDay int) bool {
	today := now.Format(time.DateOnly)
	return w.NotifiedDate == today && w.NotifiedToday >= maxPerDay
}
