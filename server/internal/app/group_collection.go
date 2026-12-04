package app

import (
	"context"
	"errors"
	"github.com/rauan/ziz/internal/group"
	"strings"
)

func (m *groupManager) CollectionAction(_ context.Context, msg group.Message, action, id, title, recipient, recipientName string, amount float64, names []string, target string, reminders bool) (any, error) {
	switch action {
	case "create":
		return m.store.CreateCollection(msg.GroupID, msg.Author.ID, recipient, recipientName, title, amount, names, reminders, m.a.now())
	case "list":
		return m.store.Collection(msg.GroupID, id)
	case "mark", "close", "remind":
		c, err := m.store.Collection(msg.GroupID, id)
		if err != nil {
			return nil, err
		}
		switch action {
		case "mark":
			return m.store.MarkCollection(msg.GroupID, c.ID, msg.Author, target)
		case "close":
			return m.store.CloseCollection(msg.GroupID, c.ID, msg.Author.ID)
		default:
			return m.store.ReserveCollectionReminders(msg.GroupID, c.ID, msg.Author.ID, m.a.now())
		}
	}
	return nil, errors.New("неизвестное действие")
}

// handleCollectionSelfReport accepts only an explicit short declaration.
func (m *groupManager) handleCollectionSelfReport(ctx context.Context, msg group.Message) bool {
	m.mu.Lock()
	mentionOnly := m.smart == nil || m.smartState(msg.GroupID).Mode == "mention"
	m.mu.Unlock()
	if mentionOnly && !msg.AddressedToZiz && !msg.ReplyToZiz {
		return false
	}
	text := strings.TrimSpace(strings.ToLower(msg.Text))
	switch text {
	case "скинул", "скинула", "я скинул", "я скинула", "перевёл", "перевела", "я перевёл", "я перевела":
	default:
		return false
	}
	if !msg.AddressedToZiz && !msg.ReplyToZiz {
		m.mu.Lock()
		lines := append([]smartLine(nil), m.contexts[msg.GroupID]...)
		m.mu.Unlock()
		if !m.smartClassify(ctx, msg, lines, true) {
			return false
		}
	}
	c, err := m.store.Collection(msg.GroupID, "")
	if err != nil {
		return false
	}
	_, err = m.store.MarkCollection(msg.GroupID, c.ID, msg.Author, "")
	ch := m.channel(msg.Channel)
	if ch == nil {
		return true
	}
	reply := "Отметил твоё сообщение о взносе."
	if err != nil {
		reply = "Не удалось найти тебя в списке сбора. Попроси получателя отметить тебя."
	}
	if err := m.reply(ctx, ch, msg, reply, msg.ReplyTo); err != nil {
		m.a.log.Warn("group collection reply", "err", err)
	}
	return true
}
