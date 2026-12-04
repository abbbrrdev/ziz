package app

import (
	"context"
	"errors"
	"github.com/rauan/ziz/internal/group"
	"strings"
)

func (m *groupManager) CollectionAction(ctx context.Context, msg group.Message, action, id, title, recipient, recipientName string, amount float64, names []string, target string, reminders bool) (any, error) {
	switch action {
	case "create":
		request := strings.ToLower(msg.Text)
		reminders = reminders && (strings.Contains(request, "напоминай") || strings.Contains(request, "напоминания") || strings.Contains(request, "remind me") || strings.Contains(request, "еске сал"))
		if selected, ok := collectionRecipient(msg); ok && recipient == "" && (recipientName == "" || strings.EqualFold(strings.TrimSpace(recipientName), strings.TrimSpace(selected.Name))) {
			recipient = selected.ID
			if recipientName == "" {
				recipientName = selected.Name
			}
		}
		c, err := m.store.CreateCollection(msg.GroupID, msg.Author.ID, recipient, recipientName, title, amount, names, reminders, m.a.now())
		if err != nil {
			return nil, err
		}
		members := m.store.KnownGroupMembers(msg.GroupID)
		complete := false
		if channel := m.channel(msg.Channel); channel != nil {
			if roster, ok := channel.(interface {
				Members(context.Context, group.Message) ([]group.Author, bool, error)
			}); ok {
				found, full, err := roster.Members(ctx, msg)
				if err == nil {
					if full {
						members = found
					} else {
						members = append(members, found...)
					}
					complete = full
				}
			}
		}
		return m.store.SetCollectionMembers(msg.GroupID, c.ID, msg.Author.ID, members, complete)
	case "list":
		return m.store.Collection(msg.GroupID, id)
	case "mark", "close", "bind_recipient":
		c, err := m.store.Collection(msg.GroupID, id)
		if err != nil {
			return nil, err
		}
		switch action {
		case "bind_recipient":
			recipient, ok := collectionRecipient(msg)
			if !ok {
				return nil, errors.New("укажите одного получателя ответом на его сообщение или упоминанием")
			}
			return m.store.BindCollectionRecipient(msg.GroupID, c.ID, msg.Author.ID, recipient)
		case "mark":
			if target == "" {
				return m.store.MarkCollection(msg.GroupID, c.ID, msg.Author, "")
			}
			member, ok := collectionRecipient(msg)
			if !ok {
				return nil, errors.New("укажите участника ответом на его сообщение или упоминанием")
			}
			return m.store.MarkCollectionMember(msg.GroupID, c.ID, msg.Author.ID, member)
		case "close":
			return m.store.CloseCollection(msg.GroupID, c.ID, msg.Author.ID)
		default:
			return nil, errors.New("неизвестное действие")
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
	if !group.IsCollectionSelfReport(msg.Text) {
		return false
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
	name := strings.TrimSpace(msg.Author.Name)
	if name == "" {
		name = "участник"
	}
	reply := "✅ Отметил: " + name
	if err != nil {
		reply = "Не удалось найти тебя в списке сбора. Попроси получателя отметить тебя."
	}
	if err := m.reply(ctx, ch, msg, reply, msg.ReplyTo); err != nil {
		m.a.log.Warn("group collection reply", "err", err)
	}
	return true
}

// collectionRecipient trusts channel-supplied identities only, never names or model IDs.
func collectionRecipient(msg group.Message) (group.Author, bool) {
	candidates := append([]group.Author(nil), msg.MentionedAuthors...)
	if msg.ReplyAuthor.ID != "" {
		candidates = append(candidates, msg.ReplyAuthor)
	}
	var selected group.Author
	for _, a := range candidates {
		if a.ID == "" {
			continue
		}
		if selected.ID != "" && selected.ID != a.ID {
			return group.Author{}, false
		}
		selected = a
	}
	return selected, selected.ID != ""
}

func (m *groupManager) observeCollectionMember(msg group.Message) {
	if err := m.store.ObserveGroupMember(msg.GroupID, msg.Author); err != nil {
		m.a.log.Warn("group: observe member", "err", err)
	}
	if c, err := m.store.Collection(msg.GroupID, ""); err == nil && !c.MembersComplete {
		if _, err := m.store.SetCollectionMembers(msg.GroupID, c.ID, c.CreatorID, []group.Author{msg.Author}, false); err != nil {
			m.a.log.Warn("group: update collection member", "err", err)
		}
	}
}
