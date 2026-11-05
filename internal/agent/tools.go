package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
)

// toolCtx is what a tool call knows about the conversation.
type toolCtx struct {
	handle string
	city   int
	now    time.Time
}

type tool struct {
	def claude.Tool
	run func(ctx context.Context, a *Agent, tc toolCtx, input json.RawMessage) (any, error)
}

func schema(s string) json.RawMessage { return json.RawMessage(s) }

func (a *Agent) tools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name:        "kino_movies",
				Description: "Фильмы в прокате на kino.kz в городе на ближайшие дни. Можно отфильтровать по названию (query). Возвращает id фильма для kino_sessions.",
				InputSchema: schema(`{"type":"object","properties":{
					"query":{"type":"string","description":"часть названия, например «дюна»; пусто — все фильмы"},
					"days":{"type":"integer","description":"на сколько дней вперёд смотреть, по умолчанию 7","minimum":1,"maximum":60},
					"city":{"type":"integer","enum":[1,2],"description":"1 — Астана, 2 — Алматы; по умолчанию город собеседника"}}}`),
			},
			run: runKinoMovies,
		},
		{
			def: claude.Tool{
				Name:        "kino_sessions",
				Description: "Сеансы фильма на дату: время, кинотеатр, зал, цены (взрослый/студенческий/детский/VIP в тенге, 0 — нет такого тарифа) и buy_url для покупки.",
				InputSchema: schema(`{"type":"object","required":["movie_id","date"],"properties":{
					"movie_id":{"type":"integer"},
					"date":{"type":"string","description":"YYYY-MM-DD"},
					"after":{"type":"string","description":"только сеансы не раньше этого времени, HH:MM"},
					"cinema":{"type":"string","description":"часть названия кинотеатра, например «chaplin»"},
					"limit":{"type":"integer","description":"максимум сеансов в ответе, по умолчанию 12"},
					"city":{"type":"integer","enum":[1,2]}}}`),
			},
			run: runKinoSessions,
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
				return "saved", a.store.Remember(tc.handle, strings.TrimSpace(p.Fact))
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
				ok, err := a.store.Forget(tc.handle, p.Fact)
				return map[string]bool{"removed": ok}, err
			},
		},
		{
			def: claude.Tool{
				Name:        "set_city",
				Description: "Сменить город собеседника для кино: 1 — Астана, 2 — Алматы.",
				InputSchema: schema(`{"type":"object","required":["city"],"properties":{"city":{"type":"integer","enum":[1,2]}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ City int }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				return "ok: " + cityName(p.City), a.store.SetCity(tc.handle, p.City)
			},
		},
		{
			def: claude.Tool{
				Name: "set_reminder",
				Description: "Запланировать сообщение, которое ты сам отправишь собеседнику в указанное время (напоминание, чек-ин, мотивация). " +
					"text — готовое сообщение от тебя, в твоём стиле, например «через час Шымыр в Chaplin MEGA, не опоздай 🍿».",
				InputSchema: schema(`{"type":"object","required":["at","text"],"properties":{
					"at":{"type":"string","description":"локальное время YYYY-MM-DD HH:MM"},
					"text":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ At, Text string }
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
				r, err := a.store.AddReminder(tc.handle, at, p.Text)
				return map[string]string{"id": r.ID, "at": at.Format("2006-01-02 15:04")}, err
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
	}
}

func cityOr(c, def int) int {
	if c == kino.CityAstana || c == kino.CityAlmaty {
		return c
	}
	return def
}

func runKinoMovies(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Query string
		Days  int
		City  int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Days <= 0 {
		p.Days = 7
	}
	today := tc.now
	movies, err := a.kino.Movies(ctx, cityOr(p.City, tc.city), today, today.AddDate(0, 0, p.Days))
	if err != nil {
		return nil, err
	}
	if p.Query != "" {
		movies = kino.FindMovie(movies, p.Query)
	}
	return movies, nil
}

func runKinoSessions(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		MovieID int `json:"movie_id"`
		Date    string
		After   string
		Cinema  string
		Limit   int
		City    int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	date, err := time.ParseInLocation(time.DateOnly, p.Date, a.loc)
	if err != nil {
		return nil, fmt.Errorf("date must be YYYY-MM-DD: %w", err)
	}
	sessions, err := a.kino.Sessions(ctx, cityOr(p.City, tc.city), p.MovieID, date)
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
	return map[string]any{"total": total, "sessions": sessions}, nil
}
