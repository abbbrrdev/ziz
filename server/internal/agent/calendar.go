package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
)

// Tools for the calendar (see internal/calendar): listing events, finding
// free time before proposing it to a business, adding/changing/removing
// events, and connecting either Google Calendar or the built-in Ziz one.

var errNoCalendar = errors.New("[internal note — do not quote, reply in the user's language] calendar is not configured on the server")

const defaultEventDuration = time.Hour

func calendarTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "connect_calendar",
				Description: "Подключить календарь человека: Google Calendar (события сразу видны в его обычном календаре) и/или " +
					"ссылка-подписка на встроенный календарь Ziz (.ics — добавляется в приложение «Календарь» на телефоне без входа в Google). " +
					"Вызывай, только когда человек прямо спрашивает про календарь — не заодно с подключением почты/аккаунта Google. " +
					"Если already_connected — календарь уже на Google, просто скажи об этом, новую ссылку не присылай. " +
					"Иначе возвращает обе ссылки, если доступны — предложи что удобнее; встроенная всегда работает, Google можно вместо неё или вместе. " +
					"Передавай ссылки ТОЧНО как в результате инструмента, не меняя ни одного символа.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.calendar == nil {
					return nil, errNoCalendar
				}
				if _, source := a.calendar.Provider(tc.handle); source == calendar.SourceGoogle {
					return map[string]any{"already_connected": true}, nil
				}
				res := map[string]any{}
				if url, err := a.calendar.ICSURL(tc.handle); err == nil {
					res["ics_url"] = url
				}
				if url, err := a.calendar.ConnectGoogle(tc.handle); err == nil {
					res["google_connect_url"] = url
				}
				if len(res) == 0 {
					return nil, errNoCalendar
				}
				return res, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "calendar_list",
				Description: "События календаря человека за период (Google Calendar или встроенный Ziz — какой подключён). По умолчанию — следующие 7 дней.",
				InputSchema: schema(`{"type":"object","properties":{
					"from":{"type":"string","description":"YYYY-MM-DD, по умолчанию сегодня"},
					"to":{"type":"string","description":"YYYY-MM-DD, по умолчанию +7 дней от from"}}}`),
			},
			run: runCalendarList,
		},
		{
			def: claude.Tool{
				Name: "calendar_free_slots",
				Description: "Свободные окна в календаре на дату (без учёта пробок). Вызывай ПЕРЕД тем, как предлагать время заведению " +
					"(contact_business/call_business) или человеку — чтобы не предложить занятое время. По умолчанию день 09:00–22:00.",
				InputSchema: schema(`{"type":"object","required":["date"],"properties":{
					"date":{"type":"string","description":"YYYY-MM-DD"},
					"from_hour":{"type":"integer","minimum":0,"maximum":23,"description":"по умолчанию 9"},
					"to_hour":{"type":"integer","minimum":1,"maximum":24,"description":"по умолчанию 22"}}}`),
			},
			run: runCalendarFreeSlots,
		},
		{
			def: claude.Tool{
				Name: "calendar_add_event",
				Description: "Добавить событие в календарь. Если время пересекается с другим событием и force не указан — НЕ создаст событие, " +
					"вернёт conflict: спроси человека и повтори с force=true, если он всё равно хочет. Если указан location — добавлю напоминание " +
					"«пора выезжать» за 30 минут до начала.",
				InputSchema: schema(`{"type":"object","required":["title","start"],"properties":{
					"title":{"type":"string"},
					"start":{"type":"string","description":"YYYY-MM-DD HH:MM"},
					"end":{"type":"string","description":"YYYY-MM-DD HH:MM; по умолчанию start + 1 час"},
					"location":{"type":"string","description":"адрес — для напоминания «пора выезжать»"},
					"notes":{"type":"string"},
					"force":{"type":"boolean","description":"создать, даже если время пересекается с другим событием"}}}`),
			},
			run: runCalendarAddEvent,
		},
		{
			def: claude.Tool{
				Name:        "calendar_update_event",
				Description: "Изменить событие (время, место, название, заметки). id — из calendar_list. Незаполненные поля остаются как были.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{
					"id":{"type":"string"},
					"title":{"type":"string"},
					"start":{"type":"string","description":"YYYY-MM-DD HH:MM"},
					"end":{"type":"string","description":"YYYY-MM-DD HH:MM"},
					"location":{"type":"string"},
					"notes":{"type":"string"}}}`),
			},
			run: runCalendarUpdateEvent,
		},
		{
			def: claude.Tool{
				Name:        "calendar_delete_event",
				Description: "Удалить событие из календаря по id. Сервер сам покажет карточку подтверждения с названием и временем — зови прямо так, без своего вопроса «да?».",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.calendar == nil {
					return nil, errNoCalendar
				}
				provider, _ := a.calendar.Provider(tc.handle)
				if err := provider.Delete(ctx, p.ID); err != nil {
					return nil, err
				}
				return map[string]bool{"deleted": true}, nil
			},
			confirmSummary: calendarDeleteEventSummary,
		},
	}
}

// calendarDeleteEventSummary looks the event's own title/time up (a
// read-only Get, nothing deleted yet) so the confirmation card
// (docs/security-audit-2026-11.md #9) names what's actually being removed,
// not just an opaque id.
func calendarDeleteEventSummary(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (string, error) {
	var p struct{ ID string }
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	if a.calendar == nil {
		return "", errNoCalendar
	}
	provider, _ := a.calendar.Provider(tc.handle)
	event, err := provider.Get(ctx, p.ID)
	if err != nil {
		return "", err
	}
	return truncateSummary(fmt.Sprintf("Удалить встречу «%s» %s", event.Title, event.Start.In(a.loc).Format("02.01 15:04"))), nil
}

func runCalendarList(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ From, To string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.calendar == nil {
		return nil, errNoCalendar
	}
	from := tc.now
	if p.From != "" {
		var err error
		if from, err = time.ParseInLocation(time.DateOnly, p.From, a.loc); err != nil {
			return nil, fmt.Errorf("from must be YYYY-MM-DD: %w", err)
		}
	}
	to := from.AddDate(0, 0, 7)
	if p.To != "" {
		var err error
		if to, err = time.ParseInLocation(time.DateOnly, p.To, a.loc); err != nil {
			return nil, fmt.Errorf("to must be YYYY-MM-DD: %w", err)
		}
		to = to.AddDate(0, 0, 1) // "to" date is inclusive
	}
	provider, source := a.calendar.Provider(tc.handle)
	events, err := provider.List(ctx, from, to)
	if err != nil {
		return nil, err
	}
	return map[string]any{"source": source, "events": events}, nil
}

func runCalendarFreeSlots(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Date     string
		FromHour int `json:"from_hour"`
		ToHour   int `json:"to_hour"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.calendar == nil {
		return nil, errNoCalendar
	}
	date, err := time.ParseInLocation(time.DateOnly, p.Date, a.loc)
	if err != nil {
		return nil, fmt.Errorf("date must be YYYY-MM-DD: %w", err)
	}
	fromHour, toHour := cmp.Or(p.FromHour, 9), cmp.Or(p.ToHour, 22)
	windowStart := date.Add(time.Duration(fromHour) * time.Hour)
	windowEnd := date.Add(time.Duration(toHour) * time.Hour)
	provider, source := a.calendar.Provider(tc.handle)
	busy, err := provider.FreeBusy(ctx, windowStart, windowEnd)
	if err != nil {
		return nil, err
	}
	slots := calendar.FreeSlots(windowStart, windowEnd, busy)
	out := make([]string, len(slots))
	for i, s := range slots {
		out[i] = s.Start.In(a.loc).Format("15:04") + "–" + s.End.In(a.loc).Format("15:04")
	}
	return map[string]any{"source": source, "free_slots": out}, nil
}

func runCalendarAddEvent(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Title, Start, End, Location, Notes string
		Force                              bool
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.calendar == nil {
		return nil, errNoCalendar
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", p.Start, a.loc)
	if err != nil {
		return nil, fmt.Errorf("start must be YYYY-MM-DD HH:MM: %w", err)
	}
	end := start.Add(defaultEventDuration)
	if p.End != "" {
		if end, err = time.ParseInLocation("2006-01-02 15:04", p.End, a.loc); err != nil {
			return nil, fmt.Errorf("end must be YYYY-MM-DD HH:MM: %w", err)
		}
	}

	provider, source := a.calendar.Provider(tc.handle)
	if !p.Force {
		busy, err := provider.FreeBusy(ctx, start, end)
		if err != nil {
			return nil, err
		}
		if len(busy) > 0 {
			conflicts := make([]string, len(busy))
			for i, b := range busy {
				conflicts[i] = b.Start.In(a.loc).Format("15:04") + "–" + b.End.In(a.loc).Format("15:04")
			}
			return map[string]any{"conflict": conflicts,
				"note": "[internal note — do not quote, reply in the user's language] this time overlaps with another event; ask the person and if they agree, retry with force:true"}, nil
		}
	}

	e, err := a.ScheduleEvent(ctx, tc.handle, p.Title, p.Location, start, end, p.Notes)
	if err != nil {
		return nil, err
	}
	return map[string]any{"created": e, "source": source}, nil
}

func runCalendarUpdateEvent(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ ID, Title, Start, End, Location, Notes string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.calendar == nil {
		return nil, errNoCalendar
	}
	provider, source := a.calendar.Provider(tc.handle)
	e, err := provider.Get(ctx, p.ID)
	if err != nil {
		return nil, err
	}
	if p.Title != "" {
		e.Title = p.Title
	}
	if p.Location != "" {
		e.Location = p.Location
	}
	if p.Notes != "" {
		e.Notes = p.Notes
	}
	if p.Start != "" {
		if e.Start, err = time.ParseInLocation("2006-01-02 15:04", p.Start, a.loc); err != nil {
			return nil, fmt.Errorf("start must be YYYY-MM-DD HH:MM: %w", err)
		}
	}
	if p.End != "" {
		if e.End, err = time.ParseInLocation("2006-01-02 15:04", p.End, a.loc); err != nil {
			return nil, fmt.Errorf("end must be YYYY-MM-DD HH:MM: %w", err)
		}
	}
	updated, err := provider.Update(ctx, e)
	if err != nil {
		return nil, err
	}
	return map[string]any{"updated": updated, "source": source}, nil
}
