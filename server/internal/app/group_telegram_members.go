package app

import (
	"context"
	"fmt"

	"github.com/rauan/ziz/internal/group"
)

// Members reports administrators only; Telegram does not expose a full roster.
func (c telegramGroupChannel) Members(ctx context.Context, msg group.Message) ([]group.Author, bool, error) {
	id, err := telegramChatID(msg)
	if err != nil {
		return nil, false, err
	}
	users, err := c.client.GroupAdministrators(ctx, id)
	if err != nil {
		return nil, false, err
	}
	members := make([]group.Author, 0, len(users))
	for _, user := range users {
		members = append(members, group.Author{ID: fmt.Sprintf("tg:%d", user.ID), Name: firstNonEmpty(user.FirstName, user.Username)})
	}
	return members, false, nil
}
