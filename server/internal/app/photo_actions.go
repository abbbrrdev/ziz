package app

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/rich"
)

func privatePhotoOptions(id string, c photo.Classification) (rich.Options, bool) {
	note := summaryFor(c)
	switch c.Kind {
	case photo.Receipt:
		if c.Extracted.Total <= 0 {
			return rich.Options{}, false
		}
		return photoOptions("Что сделать с чеком?", note, id, "Разделить поровну", "receipt_equal", "Не надо", "dismiss"), true
	case photo.Medicine, photo.Prescription:
		if len(c.Extracted.Reminders) == 0 {
			return rich.Options{}, false
		}
		return photoOptions("Поставить напоминания?", note, id, "Поставить", "medicine_reminders", "Не надо", "dismiss"), true
	case photo.UtilityBill:
		if c.Extracted.DueAt == "" {
			return rich.Options{}, false
		}
		return photoOptions("Напомнить о квитанции?", note, id, "Напомнить", "utility_reminder", "Не надо", "dismiss"), true
	case photo.Poster:
		if c.Extracted.StartsAt == "" {
			return rich.Options{}, false
		}
		opts := photoOptions("Что сделать с афишей?", note, id, "В календарь", "poster_calendar", "Напомнить", "poster_reminder")
		if c.Extracted.Phone != "" {
			opts.Items = append(opts.Items, rich.Option{Title: "Запомнить телефон", Choice: "photo:" + id + ":poster_phone"})
		}
		return opts, true
	case photo.Document:
		return photoOptions("Что сделать с документом?", note, id, "Кратко пересказать", "document_summary", "Не надо", "dismiss"), true
	case photo.ChatScreenshot:
		return photoOptions("Что сделать со скриншотом?", note, id, "Черновик ответа", "chat_draft", "Не надо", "dismiss"), true
	case photo.Product:
		return rich.Options{}, false
	default:
		return rich.Options{}, false
	}
}

func groupPhotoOptions(id string, c photo.Classification) (rich.Options, bool) {
	switch c.Kind {
	case photo.Receipt:
		if c.Extracted.Total <= 0 {
			return rich.Options{}, false
		}
		if len(c.Extracted.Items) == 0 {
			return photoOptions("Что сделать с чеком?", summaryFor(c), id, "Разделить поровну", "receipt_equal", "Не надо", "dismiss"), true
		}
		return photoOptions("Как разделить чек?", summaryFor(c), id, "Поровну", "receipt_equal", "По позициям", "receipt_items"), true
	case photo.Poster:
		if c.Extracted.StartsAt == "" {
			return rich.Options{}, false
		}
		return photoOptions("Напомнить группе об афише?", summaryFor(c), id, "Напомнить", "poster_reminder", "Не надо", "dismiss"), true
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
	var items []rich.Option
	if m.a.cfg.PhotoShop && m.shopper != nil {
		items = append(items, rich.Option{Title: "Найти где купить", Choice: "photo:" + id + ":offer_shop"})
	}
	if m.a.helperMeal != nil && mealTrackerActive(m.a, owner) {
		items = append(items, rich.Option{Title: "Посчитать калории", Choice: "photo:" + id + ":offer_calories"})
	}
	if m.a.cfg.PhotoEdit {
		items = append(items, rich.Option{Title: "Отредактировать", Choice: "photo:" + id + ":offer_edit"})
	}
	if len(items) == 0 {
		return rich.Options{}, false
	}
	items = append(items, rich.Option{Title: "Не надо", Choice: "photo:" + id + ":dismiss"})
	return rich.Options{Title: "Что сделать с фото?", Note: summaryFor(c), Ephemeral: true, Items: items}, true
}

// photoEditActionOptions is the second round after "Отредактировать" —
// задача 38's five concrete actions.
func photoEditActionOptions(id string) rich.Options {
	return rich.Options{Title: "Что сделать с фото?", Ephemeral: true, Items: []rich.Option{
		{Title: "Убрать фон", Choice: "photo:" + id + ":edit_remove_bg"},
		{Title: "Товар на белом фоне", Choice: "photo:" + id + ":edit_white_bg"},
		{Title: "Улучшить качество", Choice: "photo:" + id + ":edit_enhance"},
		{Title: "Деловой фон (резюме)", Choice: "photo:" + id + ":edit_business_bg"},
		{Title: "Добавить надпись", Choice: "photo:" + id + ":edit_add_caption"},
		{Title: "Не надо", Choice: "photo:" + id + ":dismiss"},
	}}
}

func summaryFor(c photo.Classification) string {
	e := c.Extracted
	if c.Kind == photo.Product {
		return productDescription(e.Product)
	}
	s := strings.TrimSpace(e.Summary)
	if e.Total > 0 {
		s = strings.TrimSpace(s + fmt.Sprintf("\nСумма: %.0f %s", e.Total, fallbackCurrency(e.Currency)))
	}
	if e.DueAt != "" {
		s = strings.TrimSpace(s + "\nСрок: " + e.DueAt)
	}
	if e.StartsAt != "" {
		s = strings.TrimSpace(s + "\nКогда: " + e.StartsAt)
	}
	if e.OfficialURL != "" {
		s = strings.TrimSpace(s + "\n[Официальная оплата](" + e.OfficialURL + ")")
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
		_ = m.r.Send(ctx, owner, "На фото не вижу будущего точного времени для напоминания. Напиши, когда напомнить.")
		return
	}
	_ = m.r.Send(ctx, owner, fmt.Sprintf("Готово: поставил напоминаний — %d.", created))
}

func (m *photoManager) addReminder(ctx context.Context, owner, atRaw, text string) {
	at, err := parsePhotoTime(atRaw, m.a.cfg.Location, false)
	if err != nil || !at.After(m.now()) {
		_ = m.r.Send(ctx, owner, "Не вижу будущего срока для напоминания. Напиши дату и время — поставлю.")
		return
	}
	if _, err := m.a.store.AddReminder(owner, at, text); err != nil {
		_ = m.r.Send(ctx, owner, "Не получилось поставить напоминание. Попробуй ещё раз.")
		return
	}
	_ = m.r.Send(ctx, owner, "Готово, напомню вовремя.")
}

func (m *photoManager) addReminderGroup(ctx context.Context, msg group.Message, atRaw, text string) {
	at, err := parsePhotoTime(atRaw, m.a.cfg.Location, false)
	if err != nil || !at.After(m.now()) {
		m.replyGroup(ctx, msg, "На афише не вижу будущей точной даты. Напишите её текстом — напомню группе.")
		return
	}
	if _, err := m.a.store.AddReminder(msg.GroupID, at, text); err != nil {
		m.replyGroup(ctx, msg, "Не получилось поставить напоминание группе.")
		return
	}
	m.replyGroup(ctx, msg, "Готово, напомню группе вовремя.")
}

func (m *photoManager) addCalendar(ctx context.Context, owner string, c photo.Classification) {
	start, err := parsePhotoTime(c.Extracted.StartsAt, m.a.cfg.Location, true)
	if err != nil || !start.After(m.now()) {
		_ = m.r.Send(ctx, owner, "На афише не вижу будущего точного времени. Напиши его — добавлю в календарь.")
		return
	}
	provider, _ := m.a.calendar.Provider(owner)
	busy, err := provider.FreeBusy(ctx, start, start.Add(time.Hour))
	if err != nil || len(busy) > 0 {
		_ = m.r.Send(ctx, owner, "В это время уже есть событие в календаре. Ничего не добавлял.")
		return
	}
	_, err = provider.Create(ctx, calendar.Event{Title: firstNonEmpty(c.Extracted.Title, "Событие"), Start: start, End: start.Add(time.Hour), Location: c.Extracted.Address, Notes: c.Extracted.Summary})
	if err != nil {
		_ = m.r.Send(ctx, owner, "Не получилось добавить событие в календарь.")
		return
	}
	_ = m.r.Send(ctx, owner, "Добавил в календарь.")
}

func (m *photoManager) savePosterPhone(ctx context.Context, owner string, c photo.Classification) {
	phone := strings.TrimSpace(c.Extracted.Phone)
	if phone == "" {
		_ = m.r.Send(ctx, owner, "На афише не вижу телефона, который можно сохранить.")
		return
	}
	label := firstNonEmpty(strings.TrimSpace(c.Extracted.Title), "афиша")
	if err := m.a.store.Remember(owner, "Телефон с афиши «"+label+"»: "+phone); err != nil {
		_ = m.r.Send(ctx, owner, "Не получилось сохранить телефон.")
		return
	}
	_ = m.r.Send(ctx, owner, "Запомнил телефон с афиши.")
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

func reminderText(c photo.Classification) string {
	if t := strings.TrimSpace(c.Extracted.Title); t != "" {
		return "Напоминание: " + t
	}
	return "Напоминание по фото"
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
