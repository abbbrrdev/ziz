package main

import (
	"context"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/group"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/protobuf/proto"
)

func (g waGroupChannel) MentionMembers(ctx context.Context, msg group.Message, text string, users []group.Author) error {
	cli := g.channel.currentClient()
	if cli == nil {
		return errors.New("whatsapp is not connected")
	}
	chat, err := waGroupJID(msg)
	if err != nil {
		return err
	}
	var ids []string
	for _, u := range users {
		j, err := types.ParseJID(strings.TrimPrefix(u.ID, "wa:"))
		if err != nil || j.IsEmpty() || j.IsBot() {
			continue
		}
		ids = append(ids, j.String())
		text += " @" + j.User
	}
	if len(ids) == 0 {
		return errors.New("no valid recipients")
	}
	content := &waE2E.Message{ExtendedTextMessage: &waE2E.ExtendedTextMessage{Text: proto.String(text), ContextInfo: &waE2E.ContextInfo{MentionedJID: ids}}}
	_, err = cli.SendMessage(ctx, chat, content)
	return err
}
