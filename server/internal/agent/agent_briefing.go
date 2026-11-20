package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/mail"
	"github.com/rauan/ziz/internal/usage"
	"github.com/rauan/ziz/internal/widget"
)

// briefingSection is one card block ("🌤 Погода", "💱 Курсы", …); see Briefing.
type briefingSection struct {
	header string
	facts  []string
}

// briefingFacts gathers the morning briefing's facts grouped by card section
// (see docs/tasks/13-rich-messages.md step 3), skipping any section that has
// nothing to say. Shared by Briefing (which turns it into prose for text
// channels) and BriefingWidget (task 14, which needs the raw structure).
func (a *Agent) briefingFacts(ctx context.Context, handle string, now time.Time) []briefingSection {
	u := a.store.User(handle, a.defaultCity)
	city, ok := kino.CityByID(u.City)
	if !ok {
		city, _ = kino.CityByID(a.defaultCity)
	}

	var sections []briefingSection
	add := func(header string, facts ...string) {
		if facts = slices.DeleteFunc(facts, func(s string) bool { return s == "" }); len(facts) > 0 {
			sections = append(sections, briefingSection{header, facts})
		}
	}

	var weather []string
	if fc, err := a.weather.Forecast(ctx, city.Lat, city.Lon); err == nil {
		weather = append(weather, fmt.Sprintf("В %s сегодня от %.0f до %.0f°C, осадки %.1f мм, ветер до %.0f км/ч.",
			city.Name, fc.TempMinC, fc.TempMaxC, fc.PrecipMM, fc.WindMaxKMH))
	} else {
		a.log.Warn("briefing: weather", "handle", handle, "err", err)
	}
	if aq, err := a.weather.AirQuality(ctx, city.Lat, city.Lon); err == nil {
		weather = append(weather, fmt.Sprintf("Воздух: PM2.5 %.0f, европейский индекс качества воздуха (EAQI) %d.", aq.PM25, aq.EuropeanAQI))
	} else {
		a.log.Warn("briefing: air quality", "handle", handle, "err", err)
	}
	add("🌤 Погода", weather...)

	var rates []string
	if rs, err := a.rates.Rates(ctx); err == nil {
		for _, code := range []string{"USD", "EUR", "RUB"} {
			if r, ok := rs[code]; ok {
				rates = append(rates, fmt.Sprintf("%s: %.2f тенге (изменение за день %+.2f).", code, r.KZT, r.Change))
			}
		}
	} else {
		a.log.Warn("briefing: rates", "handle", handle, "err", err)
	}
	add("💱 Курсы", rates...)

	var today []string
	for _, r := range a.store.PendingReminders(handle) {
		if at := r.At.In(a.loc); at.Format(time.DateOnly) == now.Format(time.DateOnly) {
			today = append(today, at.Format("15:04")+" — "+r.Text)
		}
	}
	if a.calendar != nil {
		today = append(today, a.calendarBriefingFacts(ctx, handle, now)...)
	}
	add("📅 Сегодня", today...)

	var mailFacts []string
	if a.google != nil && a.mail != nil && a.google.Connected(handle) {
		mailFacts = a.mailBriefingFacts(ctx, handle)
	}
	add("✉️ Почта", mailFacts...)

	return sections
}

// BriefingWidget is briefingFacts shaped for the task-14 Telegram Widget
// (plain facts, no model call — the widget renders them directly, unlike
// Briefing's LLM-written prose for text channels).
func (a *Agent) BriefingWidget(ctx context.Context, handle string) (widget.BriefingData, error) {
	now := a.now().In(a.loc)
	sections := a.briefingFacts(ctx, handle, now)
	if len(sections) == 0 {
		return widget.BriefingData{}, errors.New("briefing: no data available (weather, rates and reminders all failed)")
	}
	data := widget.BriefingData{Date: now.Format("2006-01-02")}
	for _, s := range sections {
		data.Sections = append(data.Sections, widget.BriefingDataSection{Header: s.header, Lines: s.facts})
	}
	return data, nil
}

// Briefing composes the morning briefing for handle: weather, air quality,
// exchange rates and today's reminders, written by the model in Ziz's voice
// as a card with one labeled section per kind of fact that has data.
// The scheduler calls this once a day at the person's chosen time.
func (a *Agent) Briefing(ctx context.Context, handle string) (string, error) {
	ctx = usage.With(ctx, handle, usage.FeatureChat)
	now := a.now().In(a.loc)
	sections := a.briefingFacts(ctx, handle, now)
	if len(sections) == 0 {
		return "", errors.New("briefing: no data available (weather, rates and reminders all failed)")
	}

	var facts strings.Builder
	for _, s := range sections {
		fmt.Fprintf(&facts, "%s:\n%s\n\n", s.header, strings.Join(s.facts, "\n"))
	}
	prompt := "Собери утренний брифинг карточкой на " + now.Format("2006-01-02") + ": сначала жирным заголовок с сегодняшней датой " +
		"(словами, по-русски), потом для каждого раздела ниже, у которого есть факты, — жирным его заголовок ровно как написан " +
		"(эмодзи и всё), и под ним 1–2 коротких строки своими словами по его фактам. Разделы без фактов не упоминай и не выдумывай. " +
		"Факты:\n" + facts.String()
	resp, err := a.llm.Create(ctx, claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: persona}},
		Messages:  []claude.Message{claude.UserText(prompt)},
	})
	if err != nil {
		return "", err
	}
	text := strings.TrimSpace(resp.Text())
	if text == "" {
		return "", errors.New("briefing: empty reply from the model")
	}
	return text, nil
}

// mailBriefingFacts looks at up to 3 important overnight emails for the
// morning briefing, using the same free rules + one short model call per
// candidate as the background poller (internal/mail.Candidate, JudgeEmail).
// Any failure (no token, Gmail error) is logged and simply yields no facts —
// the rest of the briefing still goes out.
func (a *Agent) mailBriefingFacts(ctx context.Context, handle string) []string {
	token, err := a.google.Token(ctx, handle)
	if err != nil {
		a.log.Warn("briefing: mail token", "handle", handle, "err", err)
		return nil
	}
	msgs, err := a.mail.Search(ctx, token, "newer_than:1d -category:promotions -category:social -category:forums", 8)
	if err != nil {
		a.log.Warn("briefing: mail search", "handle", handle, "err", err)
		return nil
	}
	var facts []string
	for _, m := range msgs {
		if len(facts) >= 3 {
			break
		}
		if !mail.Candidate(m) {
			continue
		}
		important, reason, err := a.JudgeEmail(ctx, m.From, m.Subject, m.Snippet)
		if err != nil || !important {
			continue
		}
		facts = append(facts, fmt.Sprintf("Письмо от %s: «%s» — %s.", m.From, m.Subject, reason))
	}
	return facts
}

// ScheduleEvent creates a calendar event for handle (their Google Calendar
// if connected and granted, otherwise Ziz's built-in one) and, when address
// is given, a "time to leave" reminder calendar.LeaveLead before it starts —
// the same reminder mechanism as set_reminder, so it needs no scheduler of
// its own. Used by calendar_add_event and the outreach/voice booking hooks.
func (a *Agent) ScheduleEvent(ctx context.Context, handle, title, address string, start, end time.Time, notes string) (calendar.Event, error) {
	if a.calendar == nil {
		return calendar.Event{}, errNoCalendar
	}
	provider, _ := a.calendar.Provider(handle)
	e, err := provider.Create(ctx, calendar.Event{Title: title, Location: address, Start: start, End: end, Notes: notes})
	if err != nil {
		return calendar.Event{}, err
	}
	if address != "" {
		leaveAt := start.Add(-calendar.LeaveLead)
		if leaveAt.After(a.now()) {
			text := fmt.Sprintf("Пора выезжать — %s в %s, адрес %s", title, start.In(a.loc).Format("15:04"), address)
			if _, err := a.store.AddReminder(handle, leaveAt, text); err != nil {
				a.log.Warn("calendar: leave reminder", "handle", handle, "err", err)
			}
		}
	}
	return e, nil
}

// calendarBriefingFacts lists today's events (Google Calendar or the
// built-in one, whichever handle actually uses) for the morning briefing.
func (a *Agent) calendarBriefingFacts(ctx context.Context, handle string, now time.Time) []string {
	provider, _ := a.calendar.Provider(handle)
	dayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	events, err := provider.List(ctx, dayStart, dayStart.AddDate(0, 0, 1))
	if err != nil {
		a.log.Warn("briefing: calendar", "handle", handle, "err", err)
		return nil
	}
	if len(events) == 0 {
		return nil
	}
	lines := make([]string, len(events))
	for i, e := range events {
		lines[i] = e.Start.In(a.loc).Format("15:04") + " — " + e.Title
	}
	return []string{"События на сегодня:\n" + strings.Join(lines, "\n")}
}

// JudgeEmail makes one short, cheap model call deciding whether a message
// that already passed the free rules (internal/mail.Candidate) deserves a
// proactive notice: from a real person, bank, government body, with a
// deadline or money involved — not a newsletter or notification. Used by
// both the background poller and mailBriefingFacts.
func (a *Agent) JudgeEmail(ctx context.Context, from, subject, snippet string) (important bool, reason string, err error) {
	prompt := fmt.Sprintf("Письмо от %q, тема %q, начало текста: %q.\n"+
		"Это важное письмо, которое стоит показать человеку сразу (от конкретного человека, банка, госоргана, "+
		"с дедлайном или деньгами), а не рассылка/уведомление/реклама?\n"+
		`Ответь строго JSON без markdown и пояснений: {"important": true/false, "reason": "одна короткая причина по-русски"}`,
		from, subject, snippet)
	resp, err := a.llm.Create(ctx, claude.Request{MaxTokens: 150, Messages: []claude.Message{claude.UserText(prompt)}})
	if err != nil {
		return false, "", err
	}
	text := strings.TrimSpace(resp.Text())
	text = strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(text, "```json"), "```"), "```")
	var out struct {
		Important bool   `json:"important"`
		Reason    string `json:"reason"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(text)), &out); err != nil {
		return false, "", fmt.Errorf("judge email: bad model response %q: %w", text, err)
	}
	return out.Important, out.Reason, nil
}
