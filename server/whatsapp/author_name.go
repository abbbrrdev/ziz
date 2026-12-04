package main

import (
	"context"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// waAuthorName is the best human name for a group message author: the
// message's pushName, else the saved contact (full/first/push/business
// name) for the sender or its phone-number alias. Empty when nothing is
// known — the core then falls back to the number's last digits
// (group.DisplayName), never to a generic "участник".
func waAuthorName(cli *whatsmeow.Client, info types.MessageInfo) string {
	if name := waDisplayName(info.PushName); name != "" {
		return name
	}
	return waContactName(cli, info.Sender, info.SenderAlt)
}

func waContactName(cli *whatsmeow.Client, jids ...types.JID) string {
	if cli == nil || cli.Store == nil || cli.Store.Contacts == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, j := range jids {
		if j.IsEmpty() {
			continue
		}
		c, err := cli.Store.Contacts.GetContact(ctx, j.ToNonAD())
		if err != nil || !c.Found {
			continue
		}
		for _, name := range []string{c.FullName, c.FirstName, c.PushName, c.BusinessName} {
			if name = waDisplayName(name); name != "" {
				return name
			}
		}
	}
	return ""
}

// groupTitles caches group names by chat JID: one metadata lookup per group
// per process, so ordinary traffic doesn't hit the network.
var groupTitles sync.Map

// waGroupTitle is the group's subject, or "" when unknown.
func waGroupTitle(cli *whatsmeow.Client, chat types.JID) string {
	key := chat.String()
	if v, ok := groupTitles.Load(key); ok {
		return v.(string)
	}
	if cli == nil {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	info, err := cli.GetGroupInfo(ctx, chat)
	if err != nil || info == nil {
		return "" // retry on a later message
	}
	title := strings.TrimSpace(info.Name)
	groupTitles.Store(key, title)
	return title
}
