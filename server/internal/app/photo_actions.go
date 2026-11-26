package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/rich"
)

func privatePhotoOptions(id, lang string, c photo.Classification) (rich.Options, bool) {
	note := summaryFor(c, lang)
	switch c.Kind {
	case photo.Receipt:
		if c.Extracted.Total <= 0 {
			return rich.Options{}, false
		}
		return photoOptions(i18n.T(lang, "photo.receipt_action_title"), note, id, i18n.T(lang, "photo.receipt_split_equal"), "receipt_equal", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	case photo.Medicine, photo.Prescription:
		if len(c.Extracted.Reminders) == 0 {
			return rich.Options{}, false
		}
		return photoOptions(i18n.T(lang, "photo.medicine_action_title"), note, id, i18n.T(lang, "photo.medicine_set"), "medicine_reminders", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	case photo.UtilityBill:
		if c.Extracted.DueAt == "" {
			return rich.Options{}, false
		}
		return photoOptions(i18n.T(lang, "photo.utility_action_title"), note, id, i18n.T(lang, "photo.utility_remind"), "utility_reminder", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	case photo.Poster:
		if c.Extracted.StartsAt == "" {
			return rich.Options{}, false
		}
		opts := photoOptions(i18n.T(lang, "photo.poster_action_title"), note, id, i18n.T(lang, "photo.poster_to_calendar"), "poster_calendar", i18n.T(lang, "photo.poster_remind"), "poster_reminder")
		if c.Extracted.Phone != "" {
			opts.Items = append(opts.Items, rich.Option{Title: i18n.T(lang, "photo.poster_remember_phone"), Choice: "photo:" + id + ":poster_phone"})
		}
		return opts, true
	case photo.Document:
		return photoOptions(i18n.T(lang, "photo.document_action_title"), note, id, i18n.T(lang, "photo.document_summarize"), "document_summary", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	case photo.ChatScreenshot:
		return photoOptions(i18n.T(lang, "photo.screenshot_action_title"), note, id, i18n.T(lang, "photo.screenshot_draft"), "chat_draft", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	case photo.Product:
		return rich.Options{}, false
	default:
		return rich.Options{}, false
	}
}

func groupPhotoOptions(id, lang string, c photo.Classification) (rich.Options, bool) {
	switch c.Kind {
	case photo.Receipt:
		if c.Extracted.Total <= 0 {
			return rich.Options{}, false
		}
		if len(c.Extracted.Items) == 0 {
			return photoOptions(i18n.T(lang, "photo.receipt_action_title"), summaryFor(c, lang), id, i18n.T(lang, "photo.receipt_split_equal"), "receipt_equal", i18n.T(lang, "photo.dismiss"), "dismiss"), true
		}
		return photoOptions(i18n.T(lang, "photo.receipt_split_how_title"), summaryFor(c, lang), id, i18n.T(lang, "photo.receipt_split_even"), "receipt_equal", i18n.T(lang, "photo.receipt_split_items"), "receipt_items"), true
	case photo.Poster:
		if c.Extracted.StartsAt == "" {
			return rich.Options{}, false
		}
		return photoOptions(i18n.T(lang, "photo.group_poster_remind_title"), summaryFor(c, lang), id, i18n.T(lang, "photo.poster_remind"), "poster_reminder", i18n.T(lang, "photo.dismiss"), "dismiss"), true
	default:
		return rich.Options{}, false
	}
}

func photoOptions(title, note, id, left, leftVerb, right, rightVerb string) rich.Options {
	return rich.Options{Title: title, Note: note, Ephemeral: true, Items: []rich.Option{{Title: left, Choice: "photo:" + id + ":" + leftVerb}, {Title: right, Choice: "photo:" + id + ":" + rightVerb}}}
}

// productAmbiguityOptions is задача 38 п.3: a captionless Product photo
// could mean "where do I buy this" (photo_shop), "how many calories"
// (a snack's own packaging, if a meal-tracker helper is active) or "edit
// this photo" — whichever of those three actually apply, offered as
// buttons instead of guessed at. false means none apply, so the caller
// falls back to the plain product summary.
func (m *photoManager) productAmbiguityOptions(owner, id string, c photo.Classification) (rich.Options, bool) {
	lang := m.a.userLang(owner)
	var items []rich.Option
	if m.a.cfg.PhotoShop && m.shopper != nil {
		items = append(items, rich.Option{Title: i18n.T(lang, "photo.find_where_to_buy"), Choice: "photo:" + id + ":offer_shop"})
	}
	if m.a.helperMeal != nil && mealTrackerActive(m.a, owner) {
		items = append(items, rich.Option{Title: i18n.T(lang, "photo.count_calories"), Choice: "photo:" + id + ":offer_calories"})
	}
	if m.a.cfg.PhotoEdit {
		items = append(items, rich.Option{Title: i18n.T(lang, "photo.edit_photo"), Choice: "photo:" + id + ":offer_edit"})
	}
	if len(items) == 0 {
		return rich.Options{}, false
	}
	items = append(items, rich.Option{Title: i18n.T(lang, "photo.dismiss"), Choice: "photo:" + id + ":dismiss"})
	return rich.Options{Title: i18n.T(lang, "photo.what_to_do_title"), Note: summaryFor(c, lang), Ephemeral: true, Items: items}, true
}

// photoEditActionOptions is the second round after "Отредактировать" —
// задача 38's five concrete actions.
func photoEditActionOptions(id, lang string) rich.Options {
	return rich.Options{Title: i18n.T(lang, "photo.what_to_do_title"), Ephemeral: true, Items: []rich.Option{
		{Title: i18n.T(lang, "photo.edit_remove_bg"), Choice: "photo:" + id + ":edit_remove_bg"},
		{Title: i18n.T(lang, "photo.edit_white_bg"), Choice: "photo:" + id + ":edit_white_bg"},
		{Title: i18n.T(lang, "photo.edit_enhance"), Choice: "photo:" + id + ":edit_enhance"},
		{Title: i18n.T(lang, "photo.edit_business_bg"), Choice: "photo:" + id + ":edit_business_bg"},
		{Title: i18n.T(lang, "photo.edit_add_caption"), Choice: "photo:" + id + ":edit_add_caption"},
		{Title: i18n.T(lang, "photo.dismiss"), Choice: "photo:" + id + ":dismiss"},
	}}
}

func summaryFor(c photo.Classification, lang string) string {
	e := c.Extracted
	if c.Kind == photo.Product {
		return productDescription(e.Product, lang)
	}
	s := strings.TrimSpace(e.Summary)
	if e.Total > 0 {
		s = strings.TrimSpace(s + i18n.T(lang, "photo.summary_amount", e.Total, fallbackCurrency(e.Currency)))
	}
	if e.DueAt != "" {
		s = strings.TrimSpace(s + i18n.T(lang, "photo.summary_due", e.DueAt))
	}
	if e.StartsAt != "" {
		s = strings.TrimSpace(s + i18n.T(lang, "photo.summary_when", e.StartsAt))
	}
	if e.OfficialURL != "" {
		s = strings.TrimSpace(s + i18n.T(lang, "photo.summary_official_pay", e.OfficialURL))
	}
	return s
}

func fallbackCurrency(s string) string {
	if strings.TrimSpace(s) == "" {
		return "₸"
	}
	return s
}

func (m *photoManager) addReminders(ctx context.Context, owner string, reminders []photo.Reminder, exact bool) {
	lang := m.a.userLang(owner)
	created := 0
	for _, r := range reminders {
		at, err := parsePhotoTime(r.At, m.a.cfg.Location, exact)
		if err != nil || !at.After(m.now()) || strings.TrimSpace(r.Text) == "" {
			continue
		}
		if _, err := m.a.store.AddReminder(owner, at, r.Text); err == nil {
			created++
		}
	}
	if created == 0 {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_future_time_for_reminders"))
		return
	}
	_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.reminders_set", created))
}

func (m *photoManager) addReminder(ctx context.Context, owner, atRaw, text string) {
	lang := m.a.userLang(owner)
	at, err := parsePhotoTime(atRaw, m.a.cfg.Location, false)
	if err != nil || !at.After(m.now()) {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_future_time_for_reminder"))
		return
	}
	if _, err := m.a.store.AddReminder(owner, at, text); err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.reminder_failed"))
		return
	}
	_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.reminder_set"))
}

func (m *photoManager) addReminderGroup(ctx context.Context, msg group.Message, atRaw, text string) {
	lang := m.a.userLang(msg.GroupID)
	at, err := parsePhotoTime(atRaw, m.a.cfg.Location, false)
	if err != nil || !at.After(m.now()) {
		m.replyGroup(ctx, msg, i18n.T(lang, "photo.group_no_future_date"))
		return
	}
	if _, err := m.a.store.AddReminder(msg.GroupID, at, text); err != nil {
		m.replyGroup(ctx, msg, i18n.T(lang, "photo.group_reminder_failed"))
		return
	}
	m.replyGroup(ctx, msg, i18n.T(lang, "photo.group_reminder_set"))
}

func (m *photoManager) addCalendar(ctx context.Context, owner string, c photo.Classification) {
	lang := m.a.userLang(owner)
	start, err := parsePhotoTime(c.Extracted.StartsAt, m.a.cfg.Location, true)
	if err != nil || !start.After(m.now()) {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_future_time_for_calendar"))
		return
	}
	provider, _ := m.a.calendar.Provider(owner)
	busy, err := provider.FreeBusy(ctx, start, start.Add(time.Hour))
	if err != nil || len(busy) > 0 {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.calendar_conflict"))
		return
	}
	_, err = provider.Create(ctx, calendar.Event{Title: firstNonEmpty(c.Extracted.Title, i18n.T(lang, "photo.default_event_title")), Start: start, End: start.Add(time.Hour), Location: c.Extracted.Address, Notes: c.Extracted.Summary})
	if err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.calendar_add_failed"))
		return
	}
	_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.calendar_added"))
}

func (m *photoManager) savePosterPhone(ctx context.Context, owner string, c photo.Classification) {
	lang := m.a.userLang(owner)
	phone := strings.TrimSpace(c.Extracted.Phone)
	if phone == "" {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.no_phone_on_poster"))
		return
	}
	// This whole fact (including the "афиша" fallback label) is read by
	// the model as context (internal/agent persona), never sent to the
	// person verbatim — stays Russian like every other stored fact,
	// regardless of the person's own language.
	label := firstNonEmpty(strings.TrimSpace(c.Extracted.Title), "афиша")
	if err := m.a.store.Remember(owner, "Телефон с афиши «"+label+"»: "+phone); err != nil {
		_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.phone_save_failed"))
		return
	}
	_ = m.r.Send(ctx, owner, i18n.T(lang, "photo.phone_saved"))
}

func (m *photoManager) replyGroup(ctx context.Context, msg group.Message, text string) {
	if m.groups == nil {
		return
	}
	if ch := m.groups.channel(msg.Channel); ch != nil {
		_ = m.groups.reply(ctx, ch, msg, text, msg.ReplyTo)
	}
}

func parsePhotoTime(raw string, loc *time.Location, exact bool) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if t, err := time.ParseInLocation("2006-01-02 15:04", raw, loc); err == nil {
		return t, nil
	}
	if !exact {
		if d, err := time.ParseInLocation(time.DateOnly, raw, loc); err == nil {
			return d.Add(9 * time.Hour), nil // a communicated morning default for a bill/poster only
		}
	}
	return time.Time{}, fmt.Errorf("expected date and time")
}

// reminderText is baked into store.AddReminder now, in lang, not
// translated later: scheduler.go delivers Reminder.Text straight, never
// through the model.
func reminderText(c photo.Classification, lang string) string {
	if t := strings.TrimSpace(c.Extracted.Title); t != "" {
		return i18n.T(lang, "photo.reminder_with_title", t)
	}
	return i18n.T(lang, "photo.reminder_generic")
}

func parsePeople(text string) (int, bool) {
	text = strings.TrimSpace(text)
	if strings.ContainsAny(text, " ,") {
		return 0, false
	}
	var n int
	if _, err := fmt.Sscan(text, &n); err != nil || n < 2 || n > 100 {
		return 0, false
	}
	return n, true
}

func roundPhotoMoney(v float64) float64 { return float64(int(v*100+.5)) / 100 }
