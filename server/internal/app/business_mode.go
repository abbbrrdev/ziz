package app

import (
	"context"
	"github.com/rauan/ziz/internal/business"
	"github.com/rauan/ziz/internal/telegram"
)

// companyIncoming stays separate from the personal assistant and draft flow.
func (m *businessManager) companyIncoming(ctx context.Context, conn business.Connection, msg telegram.Message) {
	p, ok := m.profiles.Get(conn.UserID, conn.ID)
	if !ok {
		_ = m.tg.Send(ctx, conn.UserChatID, "Настройте профиль компании в личном чате с Ziz.")
		return
	}
	if p.Disabled || !conn.CanReply {
		return
	}
	history := m.store.History(conn.ID, msg.ChatID, 10)
	reply, err := m.a.agent.CompanyReply(ctx, p, history)
	if err != nil {
		m.a.log.Warn("business mode: reply failed", "err", err)
		return
	}
	if m.a.cfg.Outreach == "test" {
		if m.a.cfg.TGBusinessTestTo == "" {
			_ = m.tg.Send(ctx, conn.UserChatID, "[тест] ушло бы: "+reply)
			return
		}
		target, e := businessTestChat(m.a.cfg.TGBusinessTestTo)
		if e != nil {
			return
		}
		_ = m.tg.SendBusinessMessage(ctx, target, conn.ID, reply)
		return
	}
	_ = m.tg.SendBusinessMessage(ctx, msg.ChatID, conn.ID, reply)
}
