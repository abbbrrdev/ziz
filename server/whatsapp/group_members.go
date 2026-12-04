package main

import (
	"context"
	"errors"

	"github.com/rauan/ziz/internal/group"
)

// Members returns a snapshot of WhatsApp's group metadata. Phone numbers, when
// provided, are used to match the identity used by incoming messages.
func (g waGroupChannel) Members(ctx context.Context, msg group.Message) ([]group.Author, bool, error) {
	cli := g.channel.currentClient()
	if cli == nil || cli.Store.ID == nil {
		return nil, false, errors.New("whatsapp is not connected")
	}
	chat, err := waGroupJID(msg)
	if err != nil {
		return nil, false, err
	}
	data, err := cli.GetGroupInfo(ctx, chat)
	if err != nil {
		return nil, false, err
	}
	members := make([]group.Author, 0, len(data.Participants))
	for _, p := range data.Participants {
		j := p.JID
		if !p.PhoneNumber.IsEmpty() {
			j = p.PhoneNumber
		}
		if j.IsEmpty() || j.IsBot() || sameJID(j, *cli.Store.ID) {
			continue
		}
		name := waDisplayName(p.DisplayName)
		if name == "" {
			name = waContactName(cli, p.JID, p.PhoneNumber)
		}
		members = append(members, group.Author{ID: prefix + j.ToNonAD().String(), Name: name})
	}
	return members, true, nil
}
