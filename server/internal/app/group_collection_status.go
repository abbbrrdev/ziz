package app

import (
	"context"
	"strings"

	"github.com/rauan/ziz/internal/group"
)

func (m *groupManager) handleCollectionStatus(ctx context.Context, msg group.Message) bool {
	text := strings.ToLower(strings.ReplaceAll(msg.Text, "ё", "е"))
	if !msg.AddressedToZiz || !strings.Contains(text, "кто") || (!strings.Contains(text, "не скинул") && !strings.Contains(text, "не перевел")) {
		return false
	}
	c, err := m.store.Collection(msg.GroupID, "")
	if err != nil {
		return false
	}
	var paid, missing []string
	for _, p := range c.Participants {
		if p.AuthorID != "" && p.AuthorID == c.RecipientID {
			continue
		}
		name := strings.TrimSpace(p.Name)
		if name == "" {
			name = "участник"
		}
		if p.Paid {
			paid = append(paid, name)
		} else {
			missing = append(missing, name)
		}
	}
	response := ""
	if !c.MembersComplete {
		if len(paid) == 0 {
			response = "Отметившихся пока нет"
		} else {
			response = "Отметились: " + strings.Join(paid, ", ")
		}
		response += "; остальных я не вижу, напишите «скинул»."
	} else if len(missing) == 0 {
		response = "Все известные участники отметились."
	} else {
		response = "Ещё не отметились: " + strings.Join(missing, ", ") + "."
	}
	ch := m.channel(msg.Channel)
	if ch != nil {
		_ = m.reply(ctx, ch, msg, response, msg.ReplyTo)
	}
	return true
}
