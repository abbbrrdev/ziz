package app

import (
	"context"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
	"strings"
	"time"
)

// companyIncoming stays separate from the personal assistant and draft flow.
func (m *businessManager) companyIncoming(ctx context.Context, conn business.Connection, msg telegram.Message) {
	p, ok := m.profiles.Get(conn.UserID, conn.ID)
	if !ok {
		_ = m.tg.Send(ctx, conn.UserChatID, i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.missing_profile"))
		return
	}
	if p.Disabled || !conn.CanReply {
		return
	}
	if m.reports != nil {
		_ = m.reports.Record(conn.UserID, conn.ID, msg.ChatID, "dialogue", "", time.Now())
	}
	if m.handoff != nil && m.handoff.preflight(ctx, conn, msg) {
		return
	}
	if m.handoff != nil && m.a.agent != nil {
		escalate, err := m.a.agent.CompanyEscalation(ctx, msg.Text)
		if err == nil && escalate {
			m.handoff.outcome(ctx, conn, msg, false, true)
			return
		}
	}
	if m.booking != nil && m.companyBooking(ctx, conn, p, msg) {
		return
	}
	history := m.store.History(conn.ID, msg.ChatID, 10)
	reply, fixed := businessmode.FixedReply(p, msg.Text)
	var err error
	if !fixed {
		reply, err = m.a.agent.CompanyReply(ctx, p, history)
	}
	if err != nil {
		m.a.log.Warn("business mode: reply failed", "err", err)
		return
	}
	if !businessmode.PriceReplyAllowed(p, reply) {
		if m.handoff != nil {
			m.handoff.priceHandoff(ctx, conn, msg)
		}
		return
	}
	lower := strings.ToLower(reply)
	misunderstood := strings.Contains(lower, "не понял") || strings.Contains(lower, "не поняла") || strings.Contains(lower, "түсінбедім") || strings.Contains(lower, "did not understand")
	transfer := strings.Contains(lower, "передаю администратору") || strings.Contains(lower, "передам администратору") || strings.Contains(lower, "әкімшіге жолдаймын") || strings.Contains(lower, "transfer you to")
	if m.handoff != nil && m.handoff.outcome(ctx, conn, msg, !misunderstood, transfer) {
		return
	}
	if m.reports != nil && (strings.Contains(lower, "не знаю") || strings.Contains(lower, "нет информации") || strings.Contains(lower, "не указано")) {
		_ = m.reports.Record(conn.UserID, conn.ID, msg.ChatID, "unanswered", msg.Text, time.Now())
	}
	send := func() error {
		if m.a.cfg.Outreach == "test" {
			if m.a.cfg.TGBusinessTestTo == "" {
				return m.tg.Send(ctx, conn.UserChatID, i18n.T(m.companyOwnerLang(conn.UserID), "business_mode.test_message", reply))
			}
			target, e := businessTestChat(m.a.cfg.TGBusinessTestTo)
			if e != nil {
				return e
			}
			return m.tg.SendBusinessMessage(ctx, target, conn.ID, reply)
		}
		return m.tg.SendBusinessMessage(ctx, msg.ChatID, conn.ID, reply)
	}
	if m.handoff != nil {
		_ = m.handoff.send(conn, msg.ChatID, send)
	} else {
		_ = send()
	}
}
