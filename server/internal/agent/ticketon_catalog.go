package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/ticketon"
)

// normalizeTitle folds a title down to lowercase letters/digits separated by
// single spaces, so matching survives punctuation the model may or may not
// reproduce verbatim ("Рассвет Жатвы" vs "Рассвет: Жатвы") — seen in practice
// causing ticketon_movies to report a real, currently-playing movie as not
// found just because the model's query dropped a colon.
func normalizeTitle(s string) string {
	var b strings.Builder
	prevSpace := true
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			prevSpace = false
		} else if !prevSpace {
			b.WriteRune(' ')
			prevSpace = true
		}
	}
	return strings.TrimSpace(b.String())
}

// ticketonCatalogTools (ticketon_movies/ticketon_sessions) need no login and
// no browser — unlike ticketonBookingTools (ticketon_seats and on), they're
// always registered, the same way kino_movies/kino_sessions used to be
// before kino.kz was replaced (see docs/architecture/ticketon.md).
func ticketonCatalogTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "ticketon_movies",
				Description: "Фильмы в прокате на ticketon.kz в городе. Можно отфильтровать по названию (query). " +
					"Возвращает event_id и slug — нужны для ticketon_sessions/ticketon_seats. " +
					"Если человек спрашивает, какие фильмы идут или какие ещё есть, покажи разные названия из каталога, " +
					"а не сеансы одного фильма; при просьбе о других фильмах исключи уже предложенные названия. " +
					"Когда человек выберет фильм, вызови ticketon_sessions для него.",
				InputSchema: schema(`{"type":"object","properties":{
					"query":{"type":"string","description":"часть названия, например «дюна»; пусто — все фильмы"},
					"city":{"type":"string","description":"город — пока только Алматы или Астана; по умолчанию город собеседника"}
				}}`),
			},
			run: runTicketonMovies,
		},
		{
			def: claude.Tool{
				Name: "ticketon_sessions",
				Description: "Сеансы конкретного выбранного фильма на дату: время, кинотеатр, зал, цена «от». event_id — из ticketon_movies. " +
					"Не выбирай фильм самостоятельно, если человек спросил, какие фильмы идут: сначала покажи разные названия из ticketon_movies и дождись выбора.",
				InputSchema: schema(`{"type":"object","required":["event_id","date"],"properties":{
					"event_id":{"type":"integer"},
					"date":{"type":"string","description":"YYYY-MM-DD"},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"}
				}}`),
			},
			run: runTicketonSessions,
		},
	}
}

type ticketonCity struct {
	Code string // ticketon.kz's own lowercase city slug, e.g. "almaty"
	ID   int    // ticketon.CityAlmaty/CityAstana
	Name string // Russian, for display
}

// resolveTicketonCity narrows a free-form city name down to one of the two
// cities ticketon.kz's city_id scheme is confirmed for so far (see
// docs/architecture/ticketon.md) — reuses kino.kz's own city directory
// purely as a fuzzy name lookup (declension, English name, …), never to call
// kino.kz itself.
func resolveTicketonCity(name string, tc toolCtx) (ticketonCity, error) {
	var kc kino.City
	if strings.TrimSpace(name) == "" {
		kc, _ = kino.CityByID(tc.city)
	} else {
		found, ok := kino.FindCity(name)
		if !ok {
			return ticketonCity{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] city %q not found", name)
		}
		kc = found
	}
	switch strings.ToLower(kc.NameEN) {
	case "almaty":
		return ticketonCity{Code: "almaty", ID: ticketon.CityAlmaty, Name: kc.Name}, nil
	case "astana":
		return ticketonCity{Code: "astana", ID: ticketon.CityAstana, Name: kc.Name}, nil
	default:
		return ticketonCity{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] ticketon.kz is currently connected only for Almaty and Astana, not for %q", kc.Name)
	}
}

func runTicketonMovies(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Query string `json:"query"`
		City  string `json:"city"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	city, err := resolveTicketonCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	movies, _, err := a.ticketon.Movies(ctx, city.Code, 1, 100)
	if err != nil {
		return nil, err
	}
	if p.Query != "" {
		q := normalizeTitle(p.Query)
		filtered := make([]ticketon.Movie, 0, len(movies))
		for _, m := range movies {
			if strings.Contains(normalizeTitle(m.Name), q) {
				filtered = append(filtered, m)
			}
		}
		movies = filtered
	}
	a.ticketonSessions.update(tc.handle, movies, 0, nil)
	res := map[string]any{"city": city.Name, "movies": movies}
	if len(movies) >= 2 {
		res["hint"] = "[internal note — do not quote, reply in the user's language] show options via show_options, don't list them as text"
	}
	return res, nil
}

func runTicketonSessions(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		EventID int    `json:"event_id"`
		Date    string `json:"date"`
		City    string `json:"city"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	city, err := resolveTicketonCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	date, err := time.Parse(time.DateOnly, p.Date)
	if err != nil {
		return nil, fmt.Errorf("дата должна быть в формате YYYY-MM-DD: %w", err)
	}
	sessions, err := a.ticketon.Sessions(ctx, p.EventID, date, city.ID)
	if err != nil {
		return nil, err
	}
	a.ticketonSessions.update(tc.handle, nil, p.EventID, sessions)
	res := map[string]any{"city": city.Name, "sessions": sessions}
	if len(sessions) >= 2 {
		res["hint"] = "[internal note — do not quote, reply in the user's language] show options via show_options, don't list them as text"
	}
	return res, nil
}
