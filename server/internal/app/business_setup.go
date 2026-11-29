package app

import (
	"context"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
	"strings"
)

func (m *businessManager) companyOwnerText(ctx context.Context, chat, owner int64, text string) bool {
	conn, ok := m.store.OwnerConnection(owner)
	name, start := businessmode.CompanyName(text)
	if !ok {
		if start {
			_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.connect_first"))
			return true
		}
		return false
	}
	if reply, handled, err := m.setup.Command(owner, conn.ID, text, m.companyOwnerLang(owner)); handled {
		if err != nil {
			reply = i18n.T(m.companyOwnerLang(owner), "business_mode.profile_update_failed")
		}
		_ = m.tg.Send(ctx, chat, reply)
		return true
	}
	if start {
		reply, err := m.setup.Begin(owner, conn.ID, name, m.companyOwnerLang(owner))
		if err != nil {
			reply = i18n.T(m.companyOwnerLang(owner), "business_mode.profile_start_failed")
		}
		_ = m.tg.Send(ctx, chat, reply)
		return true
	}
	reply, ready, handled, err := m.setup.Input(owner, conn.ID, text, m.companyOwnerLang(owner))
	if !handled {
		return false
	}
	if err != nil {
		_ = m.tg.Send(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.setup_save_failed"))
		return true
	}
	m.sendSetupReply(ctx, chat, owner, conn.ID, reply, ready)
	return true
}
func (m *businessManager) sendSetupReply(ctx context.Context, chat, owner int64, connection, reply string, ready bool) {
	if !ready {
		_ = m.tg.Send(ctx, chat, reply)
		return
	}
	token, ok := m.setup.Token(owner, connection)
	if !ok {
		return
	}
	_ = m.tg.SendCard(ctx, chat, i18n.T(m.companyOwnerLang(owner), "business_mode.confirm_profile_prompt", reply), [][]telegram.InlineButton{{{Text: i18n.T(m.companyOwnerLang(owner), "business_mode.confirm"), Data: "bs:" + token}}})
}
func (m *businessManager) companySetupCallback(ctx context.Context, msg telegram.Message) {
	if m.setup == nil || msg.ChatID != msg.UserID || msg.UserID == 0 {
		return
	}
	conn, ok := m.store.OwnerConnection(msg.UserID)
	if !ok {
		return
	}
	token := strings.TrimPrefix(msg.CallbackData, "bs:")
	if err := m.setup.Confirm(msg.UserID, conn.ID, token); err != nil {
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.card_expired"))
		return
	}
	_ = m.tg.AnswerCallback(ctx, msg.CallbackID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.profile_saved"))
	_ = m.tg.Send(ctx, msg.ChatID, i18n.T(m.companyOwnerLang(msg.UserID), "business_mode.profile_ready"))
}
