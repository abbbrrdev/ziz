package app

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
)

// Only Telegram uses a native poll for meetup; other channels receive numbered text.
func (m *meetupManager) createPoll(ctx context.Context, msg group.Message, question string, options []string) (group.Poll, error) {
	if msg.Channel == "telegram" {
		return m.groups.CreatePoll(ctx, msg, question, options, false)
	}
	ch := m.groups.channel(msg.Channel)
	if ch == nil {
		return group.Poll{}, errors.New("group channel unavailable")
	}
	poll, err := m.groups.store.Create(msg.GroupID, msg.Channel, "", question, options, false, m.a.now())
	if err != nil {
		return group.Poll{}, err
	}
	lines := []string{question}
	for i, option := range options {
		lines = append(lines, fmt.Sprintf("%d) %s", i+1, option))
	}
	lines = append(lines, i18n.T(m.lang(msg.GroupID, msg.Author.ID), "meetup.vote_number"))
	if err = m.groups.reply(ctx, ch, msg, strings.Join(lines, "\n"), msg.ReplyTo); err != nil {
		return group.Poll{}, err
	}
	return poll, nil
}
