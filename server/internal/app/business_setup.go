package app

import (
	"context"
	"github.com/rauan/ziz/internal/businessmode"
	"github.com/rauan/ziz/internal/telegram"
	"strings"
)

func (m *businessManager) companyOwnerText(ctx context.Context, chat, owner int64, text string) bool {
	conn, ok := m.store.OwnerConnection(owner)
	name, start := businessmode.CompanyName(text)
	if !ok {
		if start {
			_ = m.tg.Send(ctx, chat, "Сначала подключите бота в настройках Telegram Business.")
			return true
		}
		return false
	}
	if reply, handled, err := m.setup.Command(owner, conn.ID, text); handled {
		if err != nil {
			reply = "Не удалось изменить профиль."
		}
		_ = m.tg.Send(ctx, chat, reply)
		return true
	}
	if start {
		reply, err := m.setup.Begin(owner, conn.ID, name)
		if err != nil {
			reply = "Профиль уже существует или настройку не удалось начать."
		}
		_ = m.tg.Send(ctx, chat, reply)
		return true
	}
	reply, ready, handled, err := m.setup.Input(owner, conn.ID, text)
	if !handled {
		return false
	}
	if err != nil {
		_ = m.tg.Send(ctx, chat, "Не удалось сохранить ответ. Попробуйте ещё раз.")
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
	_ = m.tg.SendCard(ctx, chat, reply+"\nПодтвердите профиль.", [][]telegram.InlineButton{{{Text: "Подтвердить", Data: "bs:" + token}}})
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
		_ = m.tg.AnswerCallback(ctx, msg.CallbackID, "Карточка устарела.")
		return
	}
	_ = m.tg.AnswerCallback(ctx, msg.CallbackID, "Профиль сохранён.")
	_ = m.tg.Send(ctx, msg.ChatID, "Профиль сохранён. Ziz готов отвечать клиентам.")
}
