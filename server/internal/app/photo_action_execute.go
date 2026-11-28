package app

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoaction"
)

func (m *photoManager) photoActionReply(ctx context.Context, owner string, msg *group.Message, text string) {
	if msg != nil {
		m.replyGroup(ctx, *msg, text)
	} else {
		_ = m.r.Send(ctx, owner, text)
	}
}
func (m *photoManager) handlePhotoAction(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	if c.Kind != photoaction.Other && c.Confidence < .7 {
		m.photoActionReply(ctx, owner, msg, i18n.T(lang, "photo_action.uncertain"))
		return
	}
	switch c.Kind {
	case photoaction.Foreign:
		m.photoForeignResponse(ctx, owner, msg, lang, c)
	case photoaction.Bill:
		m.photoBillResponse(ctx, owner, msg, lang, c)
	case photoaction.Event:
		m.photoEventResponse(ctx, owner, msg, lang, c)
	case photoaction.Schedule:
		m.photoScheduleResponse(ctx, owner, msg, lang, c)
	case photoaction.Fine:
		m.photoFineResponse(ctx, owner, msg, lang, c)
	case photoaction.Invoice:
		m.photoInvoiceResponse(ctx, owner, msg, lang, c)
	default:
		m.photoOtherResponse(ctx, owner, msg, lang, c)
	}
}

func (m *photoManager) photoForeignResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	text := ""
	if c.Fields.Translation != "" {
		text = m.actionClassifier.Response(ctx, c, lang)
	}
	if text == "" {
		text = i18n.T(lang, "photo_action.unreadable")
	}
	m.photoActionReply(ctx, owner, msg, text)
}

func (m *photoManager) photoOtherResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	text := m.actionClassifier.Response(ctx, c, lang)
	if text == "" {
		text = i18n.T(lang, "photo.unsure_what_it_is")
	}
	m.photoActionReply(ctx, owner, msg, text)
}

func (m *photoManager) photoBillResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	f := c.Fields
	reply := func(text string) { m.photoActionReply(ctx, owner, msg, text) }
	if f.Total <= 0 {
		reply(i18n.T(lang, "photo_action.unreadable"))
		return
	}
	if msg == nil {
		reply(i18n.T(lang, "photo_action.bill_private", f.Total, fallbackCurrency(f.Currency)))
		return
	}
	items := make([]photo.Item, len(f.Items))
	lines := make([]string, 0, len(f.Items))
	for i, item := range f.Items {
		items[i] = photo.Item{Name: item.Name, Price: item.Price}
		lines = append(lines, fmt.Sprintf("%s — %.2f %s", item.Name, item.Price, fallbackCurrency(f.Currency)))
	}
	result := photo.Classification{Kind: photo.Receipt, Confidence: c.Confidence, Extracted: photo.Extracted{Summary: strings.Join(lines, "\n"), Total: f.Total, Currency: f.Currency, Items: items}}
	id := m.remember(owner, owner, msg.Author.ID, result)
	opts, ok := groupPhotoOptions(id, lang, result)
	if !ok || m.rich.ShowOptions(ctx, owner, msg, opts) != nil {
		m.forget(id)
		reply(i18n.T(lang, "photo.show_actions_failed"))
	}
}

func (m *photoManager) photoEventResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	f := c.Fields
	c.Fields.Events = []photoaction.EventFields{{Title: f.Title, StartsAt: f.StartsAt, Address: f.Address}}
	m.photoCalendarResponse(ctx, owner, msg, lang, c)
}

func (m *photoManager) photoScheduleResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	m.photoCalendarResponse(ctx, owner, msg, lang, c)
}

func (m *photoManager) photoCalendarResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	reply := func(text string) { m.photoActionReply(ctx, owner, msg, text) }
	if len(c.Fields.Events) == 0 {
		reply(i18n.T(lang, "photo_action.ask_date"))
		return
	}
	lines := make([]string, 0, len(c.Fields.Events))
	for _, e := range c.Fields.Events {
		at, err := parsePhotoTime(e.StartsAt, m.a.cfg.Location, true)
		if err != nil || !at.After(m.now()) || strings.TrimSpace(e.Title) == "" {
			if c.Kind == photoaction.Event && strings.TrimSpace(e.Title) != "" && m.a.pending != nil {
				raw, marshalErr := json.Marshal(c)
				actor := owner
				if msg != nil {
					actor = msg.Author.ID
				}
				if marshalErr == nil {
					_, _, marshalErr = m.a.pending.Create(owner, "photo_clarify", actor, raw, "photo date clarification")
				}
				if marshalErr != nil {
					reply(i18n.T(lang, "photo.show_actions_failed"))
					return
				}
			}
			reply(i18n.T(lang, "photo_action.ask_date"))
			return
		}
		if !at.Add(-2 * time.Hour).After(m.now()) {
			reply(i18n.T(lang, "photo_action.too_soon"))
			return
		}
		lines = append(lines, e.Title+" — "+e.StartsAt+" "+e.Address)
	}
	c.Fields = photoaction.Fields{Events: c.Fields.Events}
	m.proposePhotoAction(ctx, owner, msg, lang, c, i18n.T(lang, "photo_action.event_confirm", strings.Join(lines, "; ")))
}

func (m *photoManager) photoFineResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	m.photoInvoiceOrFineResponse(ctx, owner, msg, lang, c)
}

func (m *photoManager) photoInvoiceResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	m.photoInvoiceOrFineResponse(ctx, owner, msg, lang, c)
}

func (m *photoManager) photoInvoiceOrFineResponse(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification) {
	f := c.Fields
	reply := func(text string) { m.photoActionReply(ctx, owner, msg, text) }
	due, err := time.ParseInLocation(time.DateOnly, f.DueAt, m.a.cfg.Location)
	if err != nil || !due.Add(-72*time.Hour+9*time.Hour).After(m.now()) {
		reply(i18n.T(lang, "photo_action.ask_due"))
		return
	}
	summary := i18n.T(lang, "photo_action.fine_confirm", f.Payee, f.Total, fallbackCurrency(f.Currency), f.DueAt)
	if f.Reference != "" {
		reply(f.Reference)
	}
	c.Fields = photoaction.Fields{Payee: f.Payee, Total: f.Total, Currency: f.Currency, DueAt: f.DueAt}
	m.proposePhotoAction(ctx, owner, msg, lang, c, summary)
}
func (m *photoManager) proposePhotoAction(ctx context.Context, owner string, msg *group.Message, lang string, c photoaction.Classification, summary string) {
	if m.a.confirm == nil {
		m.photoActionReply(ctx, owner, msg, i18n.T(lang, "photo.show_actions_failed"))
		return
	}
	c.Fields.Lang = lang
	raw, err := json.Marshal(c)
	if err == nil {
		actor := owner
		if msg != nil {
			actor = msg.Author.ID
		}
		err = m.a.confirm.Propose(ctx, owner, msg, "photo_action", summary, actor, raw)
	}
	if err != nil {
		m.photoActionReply(ctx, owner, msg, i18n.T(lang, "photo.show_actions_failed"))
	}
}
func (a *app) runConfirmedPhotoAction(ctx context.Context, owner string, raw json.RawMessage) string {
	var c photoaction.Classification
	if json.Unmarshal(raw, &c) != nil {
		return "[photo action failed]"
	}
	lang := c.Fields.Lang
	if lang == "" {
		lang = a.userLang(owner)
	}
	switch c.Kind {
	case photoaction.Event, photoaction.Schedule:
		provider, _ := a.calendar.Provider(owner)
		count := 0
		for _, e := range c.Fields.Events {
			at, err := parsePhotoTime(e.StartsAt, a.cfg.Location, true)
			if err != nil || !at.Add(-2*time.Hour).After(a.now()) {
				return fmt.Sprintf("[photo action: %d events created; invalid time]", count)
			}
			busy, err := provider.FreeBusy(ctx, at, at.Add(time.Hour))
			if err != nil || len(busy) > 0 {
				return fmt.Sprintf("[photo action: %d events created; calendar conflict]", count)
			}
			_, err = provider.Create(ctx, calendar.Event{Title: e.Title, Start: at, End: at.Add(time.Hour), Location: e.Address})
			if err != nil {
				return fmt.Sprintf("[photo action: %d events created; calendar error]", count)
			}
			count++
			reminder := at.Add(-2 * time.Hour)
			if reminder.After(a.now()) {
				if _, err = a.store.AddReminder(owner, reminder, i18n.T(lang, "photo_action.event_reminder", e.Title)); err != nil {
					return fmt.Sprintf("[photo action: %d events created; reminder failed]", count)
				}
			}
		}
		return fmt.Sprintf("[photo action: %d events created]", count)
	case photoaction.Fine, photoaction.Invoice:
		due, err := time.ParseInLocation(time.DateOnly, c.Fields.DueAt, a.cfg.Location)
		if err != nil {
			return "[photo action: invalid due date]"
		}
		at := due.Add(-72*time.Hour + 9*time.Hour)
		if !at.After(a.now()) {
			return "[photo action: reminder time passed]"
		}
		_, err = a.store.AddReminder(owner, at, i18n.T(lang, "photo_action.fine_reminder", c.Fields.Payee, c.Fields.Total, fallbackCurrency(c.Fields.Currency), c.Fields.DueAt))
		if err != nil {
			return "[photo action: reminder failed]"
		}
		return "[photo action: reminder created]"
	}
	return "[photo action failed]"
}
