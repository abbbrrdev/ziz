package app

import (
	"context"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
)

func bookingIntent(text string) string {
	t := strings.ToLower(text)
	switch {
	case strings.Contains(t, "отмен") || strings.Contains(t, "cancel") || strings.Contains(t, "бас тарт"):
		return "cancel"
	case strings.Contains(t, "перенес") || strings.Contains(t, "перенос") || strings.Contains(t, "reschedule") || strings.Contains(t, "ауыстыр"):
		return "reschedule"
	case strings.Contains(t, "записать") || strings.Contains(t, "записаться") || strings.Contains(t, "запись") || strings.Contains(t, "book") || strings.Contains(t, "жазыл"):
		return "book"
	}
	return ""
}
func (m *businessManager) companyBooking(ctx context.Context, conn business.Connection, p businessmode.Profile, msg telegram.Message) bool {
	intent := bookingIntent(msg.Text)
	if m.altegio != nil && m.altegio.start(ctx, conn, p, msg, intent) {
		return true
	}
	if intent == "" {
		return false
	}
	var card businessmode.BookingCard
	var err error
	if intent == "book" {
		card, err = m.booking.Start(ctx, p, msg.ChatID, msg.UserID, companyClientLang(msg))
	} else {
		card, err = m.booking.Manage(ctx, p, msg.ChatID, msg.UserID, intent, companyClientLang(msg))
	}
	if err != nil {
		card = businessmode.BookingCard{Text: i18n.T(companyClientLang(msg), "business_mode.booking_unavailable")}
	}
	m.sendCompanyBookingCard(ctx, conn, msg.ChatID, card)
	return true
}
func (m *businessManager) companyBookingCallback(ctx context.Context, msg telegram.Message) {
	conn, ok := m.store.Connection(msg.BusinessConnectionID)
	if !ok || !conn.Enabled || !conn.CanReply {
		return
	}
	p, ok := m.profiles.Get(conn.UserID, conn.ID)
	if !ok || p.Disabled {
		return
	}
	if m.handoff != nil && m.handoff.preflight(ctx, conn, msg) {
		return
	}
	var card businessmode.BookingCard
	var err error
	tap := func() error {
		card, err = m.booking.Tap(ctx, p, conn.ID, msg.ChatID, msg.UserID, msg.CallbackData)
		return err
	}
	if m.handoff != nil {
		err = m.handoff.send(conn, msg.ChatID, tap)
	} else {
		err = tap()
	}
	if err != nil {
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(msg.LanguageCode, "business_mode.booking_expired"))
		return
	}
	if m.reports != nil {
		kind := card.Kind
		if kind != "" {
			_ = m.reports.Record(conn.UserID, conn.ID, msg.ChatID, kind, "", time.Now())
		}
	}
	_ = m.tg.AnswerCallback(ctx, msg.CallbackID, "")
	m.sendCompanyBookingCard(ctx, conn, msg.ChatID, card)
}
func (m *businessManager) sendCompanyBookingCard(ctx context.Context, conn business.Connection, chat int64, card businessmode.BookingCard) {
	if p, ok := m.profiles.Get(conn.UserID, conn.ID); !ok || !businessmode.PriceReplyAllowed(p, card.Text) {
		if m.handoff != nil {
			m.handoff.priceHandoff(ctx, conn, telegram.Message{ChatID: chat, UserID: chat, Text: card.Text})
		}
		return
	}
	send := func() error {
		if m.a.cfg.Outreach == "test" {
			if m.a.cfg.TGBusinessTestTo == "" {
				return m.tg.Send(ctx, conn.UserChatID, i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.test_message", card.Text))
			}
			target, err := businessTestChat(m.a.cfg.TGBusinessTestTo)
			if err != nil {
				return err
			}
			chat = target
		}
		if len(card.Buttons) == 0 {
			return m.tg.SendBusinessMessage(ctx, chat, conn.ID, card.Text)
		}
		rows := make([][]telegram.InlineButton, 0, len(card.Buttons))
		for _, button := range card.Buttons {
			rows = append(rows, []telegram.InlineButton{{Text: button.Text, Data: button.Data}})
		}
		return m.tg.SendBusinessCard(ctx, chat, conn.ID, card.Text, rows)
	}
	if m.handoff != nil {
		_ = m.handoff.send(conn, chat, send)
	} else {
		_ = send()
	}
}
