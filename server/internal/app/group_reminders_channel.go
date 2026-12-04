package app

import (
	"context"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/telegram"
)

func (c telegramGroupChannel) MentionMembers(ctx context.Context, msg group.Message, text string, users []group.Author) error {
	chat, err := telegramChatID(msg)
	if err != nil {
		return err
	}
	mentions := make([]telegram.Mention, 0, len(users))
	for _, u := range users {
		id, err := strconv.ParseInt(strings.TrimPrefix(u.ID, "tg:"), 10, 64)
		if err == nil && id > 0 {
			mentions = append(mentions, telegram.Mention{ID: id, Name: u.Name})
		}
	}
	return c.client.SendMentions(ctx, chat, text, mentions)
}
