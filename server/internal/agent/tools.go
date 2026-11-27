package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/gov"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/task"
	"github.com/rauan/ziz/internal/usage"
)

// When no category is given, kino_events spans all of them — capped per
// category and overall so the tool result stays small.
const (
	maxEventsPerCategory = 6
	maxEventsTotal       = 24
)

// toolCtx is what a tool call knows about the conversation.
type toolCtx struct {
	handle string
	// author is set only in a group: it owns confirmations and direct
	// handoffs, while handle remains the durable group conversation id.
	author     group.Author
	group      *group.Message
	city       int
	now        time.Time
	userText   string
	taskID     string       // set during Agent.Advance: tools that start outreach/calls/reminders auto-link to this task
	automation bool         // a recipe wake-up: irreversible/external actions are prohibited
	elder      *elder.Elder // set only in an elder-mode conversation (задача 19): restricts the tool set, see elderToolDefs
	// toolsOverride (задача "desktop ux round 4" п.1/2), when set, replaces
	// the usual group/elder tool-set selection entirely — used by
	// IsolatedAnswer to offer a deliberately narrow list (generic tools
	// only for an unlinked device) instead of everything a real chat turn
	// would have.
	toolsOverride []claude.Tool
}

type tool struct {
	def claude.Tool
	run func(ctx context.Context, a *Agent, tc toolCtx, input json.RawMessage) (any, error)
	// confirmSummary, when set, makes this tool pending-gated (see
	// internal/agent/confirm.go, docs/security-audit-2026-11.md #9): a call
	// never reaches run directly — the server records the exact arguments
	// and shows its own confirmation card built from the returned summary,
	// and run only executes later, once a verified "Да" tap consumes the
	// matching pending.Action. Returning ("", nil) means this particular
	// call isn't actually external this time (e.g. order_flowers still in
	// search mode, with no business/phone chosen yet) — run proceeds as
	// normal. A non-nil error is a plain validation failure, same as run's.
	confirmSummary func(a *Agent, tc toolCtx, input json.RawMessage) (string, error)
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func (a *Agent) tools() []tool {
	return []tool{
		// kino_movies/kino_sessions disabled: kino.kz's own booking/payment
		// never worked across a browser-automation session vs. the person's
		// own browser (see docs/architecture/kino.md and the 2026-11-24
		// history) — replaced by ticketon_movies/ticketon_sessions
		// (ticketon_catalog.go), always registered below. kino_events/
		// kino_event_sessions (non-movie afisha) are untouched — that part
		// was never broken. runKinoMovies/runKinoSessions kept, not deleted,
		// in case kino.kz is ever revisited.
		// {
		// 	def: claude.Tool{
		// 		Name:        "kino_movies",
		// 		Description: "Фильмы в прокате на kino.kz в городе на ближайшие дни. Можно отфильтровать по названию (query). Возвращает id фильма для kino_sessions.",
		// 		InputSchema: schema(`{"type":"object","properties":{
		// 			"query":{"type":"string","description":"часть названия, например «дюна»; пусто — все фильмы"},
		// 			"days":{"type":"integer","description":"на сколько дней вперёд смотреть, по умолчанию 7","minimum":1,"maximum":60},
		// 			"city":{"type":"string","description":"город, например «Шымкент»; по умолчанию город собеседника"}}}`),
		// 	},
		// 	run: runKinoMovies,
		// },
		// {
		// 	def: claude.Tool{
		// 		Name:        "kino_sessions",
		// 		Description: "Сеансы фильма на дату: время, кинотеатр, зал, цены (взрослый/студенческий/детский/VIP в тенге, 0 — нет такого тарифа) и buy_url для покупки.",
		// 		InputSchema: schema(`{"type":"object","required":["movie_id","date"],"properties":{
		// 			"movie_id":{"type":"integer"},
		// 			"date":{"type":"string","description":"YYYY-MM-DD"},
		// 			"after":{"type":"string","description":"только сеансы не раньше этого времени, HH:MM"},
		// 			"cinema":{"type":"string","description":"часть названия кинотеатра, например «chaplin»"},
		// 			"limit":{"type":"integer","description":"максимум сеансов в ответе, по умолчанию 12"},
		// 			"city":{"type":"string","description":"город; по умолчанию город собеседника"}}}`),
		// 	},
		// 	run: runKinoSessions,
		// },
		{
			def: claude.Tool{
				Name: "kino_events",
				Description: "Афиша kino.kz кроме кино: концерты, театр, стендап, спорт, туры, детям, искусство, развлечения. " +
					"Без category — сразу все категории (для «куда сходить», «что интересного»); с category — только она. " +
					"Можно отфильтровать по названию (query). Возвращает id события для kino_event_sessions.",
				InputSchema: schema(`{"type":"object","properties":{
					"category":{"type":"string","description":"концерт, театр, стендап, спорт, туры, детям, искусство, развлечения; пусто — все сразу"},
					"query":{"type":"string","description":"часть названия; пусто — все"},
					"days":{"type":"integer","description":"на сколько дней вперёд смотреть, по умолчанию 14","minimum":1,"maximum":60},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"}}}`),
			},
			run: runKinoEvents,
		},
		{
			def: claude.Tool{
				Name:        "kino_event_sessions",
				Description: "Сеансы события (не фильма): дата, время, язык, цена «от» и buy_url для покупки. event_id и category — из kino_events.",
				InputSchema: schema(`{"type":"object","required":["event_id","category"],"properties":{
					"event_id":{"type":"integer"},
					"category":{"type":"string","description":"категория события, как в kino_events, например «концерт»"},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"}}}`),
			},
			run: runKinoEventSessions,
		},
		{
			def: claude.Tool{
				Name:        "remember",
				Description: "Сохранить устойчивый факт о собеседнике (имя, любимый кинотеатр, студент, цели, предпочтения по местам). Одна короткая фраза.",
				InputSchema: schema(`{"type":"object","required":["fact"],"properties":{"fact":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Fact string }
				if err := json.Unmarshal(in, &p); err != nil || strings.TrimSpace(p.Fact) == "" {
					return nil, errors.New("fact is required")
				}
				if gov.HasSensitive(p.Fact) || strings.Contains(p.Fact, "[скрыто]") {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] IIN and document numbers can't be saved to memory")
				}
				return "saved", a.rememberFact(tc.handle, strings.TrimSpace(p.Fact), tc.userText, tc.now)
			},
		},
		{
			def: claude.Tool{
				Name:        "forget",
				Description: "Удалить ранее сохранённый факт (точный текст из списка того, что ты помнишь).",
				InputSchema: schema(`{"type":"object","required":["fact"],"properties":{"fact":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Fact string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				ok, err := a.forgetFact(tc.handle, p.Fact)
				return map[string]bool{"removed": ok}, err
			},
		},
		{
			def: claude.Tool{
				Name: "set_city",
				Description: "Запомнить город собеседника. Вызывай сам, как только город понятен: человек его назвал, " +
					"упомянул ориентир (Хан Шатыр, Байтерек, Мега Silk Way → Астана; Достык Плаза, Есентай, Кок-Тобе → Алматы) " +
					"или выбрал кинотеатр в другом городе. Не спрашивай город отдельно.",
				InputSchema: schema(`{"type":"object","required":["city"],"properties":{"city":{"type":"string","description":"название города, например «Караганда»"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ City string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				c, ok := kino.FindCity(p.City)
				if !ok {
					return nil, fmt.Errorf("город %q не найден среди городов kino.kz", p.City)
				}
				return "запомнил: " + c.Name, a.store.SetCity(tc.handle, c.ID)
			},
		},
		{
			def: claude.Tool{
				Name: "set_reminder",
				Description: "Запланировать сообщение, которое ты сам отправишь собеседнику в указанное время (напоминание, чек-ин, мотивация). " +
					"text — готовое сообщение от тебя, в твоём стиле, например «через час Шымыр в Chaplin MEGA, не опоздай 🍿».",
				InputSchema: schema(`{"type":"object","required":["at","text"],"properties":{
					"at":{"type":"string","description":"локальное время YYYY-MM-DD HH:MM"},
					"text":{"type":"string"},
					"task_id":{"type":"string","description":"если это напоминание по долгому делу (task_create) — его id"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					At, Text string
					TaskID   string `json:"task_id"`
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				at, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(p.At), a.loc)
				if err != nil {
					return nil, fmt.Errorf("at must be YYYY-MM-DD HH:MM: %w", err)
				}
				if !at.After(tc.now) {
					return nil, errors.New("this time is already in the past")
				}
				if gov.HasSensitive(p.Text) || strings.Contains(p.Text, "[скрыто]") {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] IIN and document numbers can't be saved to reminders")
				}
				r, err := a.store.AddReminder(tc.handle, at, p.Text)
				if err != nil {
					return nil, err
				}
				if linkID := cmp.Or(p.TaskID, tc.taskID); linkID != "" && a.tasks != nil {
					if err := a.tasks.AddLink(linkID, task.LinkReminder, r.ID); err != nil {
						a.log.Warn("task: link reminder", "task", linkID, "err", err)
					}
				}
				return map[string]string{"id": r.ID, "at": at.Format("2006-01-02 15:04")}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "list_reminders",
				Description: "Запланированные напоминания собеседника.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				type item struct{ ID, At, Text string }
				var out []item
				for _, r := range a.store.PendingReminders(tc.handle) {
					out = append(out, item{r.ID, r.At.In(a.loc).Format("2006-01-02 15:04"), r.Text})
				}
				return out, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "cancel_reminder",
				Description: "Отменить напоминание по id.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				ok, err := a.store.CancelReminder(tc.handle, p.ID)
				return map[string]bool{"cancelled": ok}, err
			},
		},
		{
			def: claude.Tool{
				Name:        "get_weather",
				Description: "Погода на сегодня (мин/макс температура, осадки, ветер) и качество воздуха (PM2.5, европейский индекс EAQI) в городе. Отвечай фактами отсюда, не выдумывай.",
				InputSchema: schema(`{"type":"object","properties":{"city":{"type":"string","description":"город; по умолчанию город собеседника"}}}`),
			},
			run: runGetWeather,
		},
		{
			def: claude.Tool{
				Name:        "get_rates",
				Description: "Курсы USD, EUR, RUB к тенге от Нацбанка РК на сегодня и изменение к прошлому рабочему дню.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(ctx context.Context, a *Agent, _ toolCtx, _ json.RawMessage) (any, error) {
				return a.rates.Rates(ctx)
			},
		},
	}
}

// runGetWeather returns whatever of forecast/air-quality it could fetch,
// erroring only if both calls failed.
func runGetWeather(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ City string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"city": city.Name}
	fc, fcErr := a.weather.Forecast(ctx, city.Lat, city.Lon)
	if fcErr == nil {
		out["temp_min_c"] = fc.TempMinC
		out["temp_max_c"] = fc.TempMaxC
		out["precipitation_mm"] = fc.PrecipMM
		out["wind_max_kmh"] = fc.WindMaxKMH
	}
	aq, aqErr := a.weather.AirQuality(ctx, city.Lat, city.Lon)
	if aqErr == nil {
		out["pm2_5"] = aq.PM25
		out["european_aqi"] = aq.EuropeanAQI
	}
	if fcErr != nil && aqErr != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] weather: %v; air: %v", fcErr, aqErr)
	}
	return out, nil
}

// mcpTools turns each connected MCP server's tools into agent tools, named
// "<server>__<tool>" so servers can never collide with each other or with
// Ziz's built-in tools.
func mcpTools(servers []MCPServer) []tool {
	var out []tool
	for _, s := range servers {
		client := s.Client
		for _, t := range s.Tools {
			name, toolName := s.Name+"__"+t.Name, t.Name
			out = append(out, tool{
				def: claude.Tool{Name: name, Description: t.Description, InputSchema: t.InputSchema},
				run: func(ctx context.Context, _ *Agent, tc toolCtx, in json.RawMessage) (any, error) {
					if strings.EqualFold(s.Name, "search") {
						ctx = usage.With(ctx, tc.handle, usage.FeatureSearch)
					}
					text, err := client.CallTool(ctx, toolName, in)
					if err != nil {
						return nil, err
					}
					if json.Valid([]byte(text)) {
						return json.RawMessage(text), nil
					}
					return text, nil
				},
			})
		}
	}
	return out
}

// resolveCity turns an optional city name from a tool call into a kino.kz city,
// falling back to the person's city.
func resolveCity(name string, tc toolCtx) (kino.City, error) {
	if strings.TrimSpace(name) == "" {
		c, _ := kino.CityByID(tc.city)
		return c, nil
	}
	c, ok := kino.FindCity(name)
	if !ok {
		return kino.City{}, fmt.Errorf("[internal note — do not quote, reply in the user's language] city %q not found among kino.kz cities", name)
	}
	return c, nil
}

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
