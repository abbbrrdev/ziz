package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/kino"
)

func runKinoMovies(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Query string
		Days  int
		City  string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Days <= 0 {
		p.Days = 7
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	today := tc.now
	all, err := a.kino.Movies(ctx, city.ID, today, today.AddDate(0, 0, p.Days))
	if err != nil {
		return nil, err
	}
	movies := all
	res := map[string]any{"city": city.Name}
	if p.Query != "" {
		if found := kino.FindMovie(all, p.Query); len(found) > 0 {
			movies = found
		} else {
			// FindMovie is a literal substring match against the kino.kz title —
			// a query in another language or wording (e.g. an English title that
			// doesn't match the Russian listing verbatim) finds nothing even
			// though the film is in the list. Fall back to the full catalog so
			// the model can match it itself by meaning instead of giving up.
			res["hint"] = "[internal note — do not quote, reply in the user's language] no matches by name — here are all movies in theaters, match by meaning yourself (the title might be in another language or translation)"
		}
	}
	res["movies"] = movies
	if len(movies) >= 2 && res["hint"] == nil {
		res["hint"] = "[internal note — do not quote, reply in the user's language] show options via show_options, don't list them as text"
	}
	return res, nil
}

func runKinoSessions(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		MovieID int `json:"movie_id"`
		Date    string
		After   string
		Cinema  string
		Limit   int
		City    string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	date, err := time.ParseInLocation(time.DateOnly, p.Date, a.loc)
	if err != nil {
		return nil, fmt.Errorf("date must be YYYY-MM-DD: %w", err)
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	sessions, err := a.kino.Sessions(ctx, city.ID, p.MovieID, date)
	if err != nil {
		return nil, err
	}
	sessions = kino.FilterSessions(sessions, p.After, p.Cinema)
	total := len(sessions)
	if p.Limit <= 0 {
		p.Limit = 12
	}
	if len(sessions) > p.Limit {
		sessions = sessions[:p.Limit]
	}
	res := map[string]any{"city": city.Name, "total": total, "sessions": sessions}
	if len(sessions) >= 2 {
		res["hint"] = "[internal note — do not quote, reply in the user's language] show options via show_options, don't list them as text"
	}
	return res, nil
}

// runKinoEvents fetches the given category, or — when none is given — every
// category, merged and sorted by soonest date. A partial failure (one
// category's request errors) doesn't fail the whole call as long as at
// least one category came back.
func runKinoEvents(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Category string
		Query    string
		Days     int
		City     string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Days <= 0 {
		p.Days = 14
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}

	cats := kino.Categories
	if strings.TrimSpace(p.Category) != "" {
		c, ok := kino.FindCategory(p.Category)
		if !ok {
			return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] category %q not found (concert, theater, standup, sports, tours, kids, art, entertainment)", p.Category)
		}
		cats = []kino.Category{c}
	}

	from, to := tc.now, tc.now.AddDate(0, 0, p.Days)
	var events []kino.Event
	var errs []string
	for _, cat := range cats {
		evs, err := a.kino.Events(ctx, city.ID, cat.ID, from, to)
		if err != nil {
			errs = append(errs, cat.Name+": "+err.Error())
			continue
		}
		if p.Query != "" {
			evs = kino.FindEvent(evs, p.Query)
		}
		if len(cats) > 1 && len(evs) > maxEventsPerCategory {
			evs = evs[:maxEventsPerCategory]
		}
		events = append(events, evs...)
	}
	if len(events) == 0 && len(errs) > 0 {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't fetch the event listing: %s", strings.Join(errs, "; "))
	}
	slices.SortStableFunc(events, func(a, b kino.Event) int { return cmp.Compare(a.NextDate, b.NextDate) })
	if len(events) > maxEventsTotal {
		events = events[:maxEventsTotal]
	}
	return map[string]any{"city": city.Name, "events": events}, nil
}

func runKinoEventSessions(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		EventID  int `json:"event_id"`
		Category string
		City     string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	cat, ok := kino.FindCategory(p.Category)
	if !ok {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] category %q not found", p.Category)
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	sessions, err := a.kino.EventSessions(ctx, city.ID, p.EventID, cat.Slug)
	if err != nil {
		return nil, err
	}
	return map[string]any{"city": city.Name, "sessions": sessions}, nil
}
