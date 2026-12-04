package main

import (
	"context"
	"strings"
	"unicode"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"

	"github.com/rauan/ziz/internal/app"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
)

// onGroupMessage is deliberately strict: WhatsApp accounts see all group
// traffic, so we only ever forward an explicit address, a reply to Ziz, or a
// potential text-poll vote (the shared core discards the latter unless one is
// actually active). No ordinary message is persisted or shown to the model.
func (c *channel) onGroupMessage(h app.Host, e *events.Message) {
	info := e.Info
	if info.Sender.IsBot() || info.SenderAlt.IsBot() {
		return
	}
	cli := c.currentClient()
	if cli == nil || cli.Store.ID == nil {
		return
	}
	if vote := e.Message.GetPollUpdateMessage(); vote != nil {
		decrypted, err := cli.DecryptPollVote(context.Background(), e)
		if err != nil {
			h.Log().Warn("whatsapp: decrypt poll vote", "err", err)
			return
		}
		key := vote.GetPollCreationMessageKey()
		if key == nil || key.GetID() == "" {
			return
		}
		h.IncomingGroupPollVote(config.ChannelWhatsApp, key.GetID(), waAuthorHandle(info), decrypted.GetSelectedOptions())
		return
	}
	var media whatsmeow.DownloadableMessage
	var mediaMIME string
	if image := e.Message.GetImageMessage(); image != nil {
		media, mediaMIME = image, image.GetMimetype()
	} else if doc := e.Message.GetDocumentMessage(); doc != nil && strings.HasPrefix(doc.GetMimetype(), "image/") {
		media, mediaMIME = doc, doc.GetMimetype()
	}
	text, contextInfo := whatsappText(e.Message)
	if media != nil {
		if image := e.Message.GetImageMessage(); image != nil {
			text, contextInfo = image.GetCaption(), image.GetContextInfo()
		} else if doc := e.Message.GetDocumentMessage(); doc != nil {
			text, contextInfo = doc.GetCaption(), doc.GetContextInfo()
		}
	}
	if strings.TrimSpace(text) == "" {
		// An image with no caption can still be an explicit reply to Ziz.
		if media == nil || !quotedSelf(contextInfo, *cli.Store.ID) {
			return
		}
	}
	mentioned := mentionedSelf(contextInfo, *cli.Store.ID)
	replyToZiz := quotedSelf(contextInfo, *cli.Store.ID)
	if media != nil {
		if !mentioned && !replyToZiz {
			return // do not download ordinary group media
		}
		data, err := cli.Download(context.Background(), media)
		if err != nil {
			h.Log().Warn("whatsapp: download group image", "err", err)
			return
		}
		replyTo := string(info.ID)
		if !info.Sender.IsEmpty() {
			replyTo += "|" + info.Sender.String()
		}
		h.IncomingGroupPhoto(group.Message{
			Channel: config.ChannelWhatsApp, GroupID: "wag:" + info.Chat.String(), GroupTitle: waGroupTitle(cli, info.Chat),
			Author: group.Author{ID: waAuthorHandle(info), Name: waAuthorName(cli, info)}, Text: text, At: info.Timestamp,
			AddressedToZiz: mentioned, ReplyToZiz: replyToZiz, ReplyTo: replyTo,
		}, data, mediaMIME)
		return
	}
	quoted := ""
	if contextInfo != nil && contextInfo.GetQuotedMessage() != nil {
		quoted = contextInfo.GetQuotedMessage().GetConversation()
		if quoted == "" {
			quoted = contextInfo.GetQuotedMessage().GetExtendedTextMessage().GetText()
		}
	}
	replyTo := string(info.ID)
	if !info.Sender.IsEmpty() {
		replyTo += "|" + info.Sender.String()
	}
	replyAuthor, mentions := whatsappGroupReferences(contextInfo, *cli.Store.ID)
	h.IncomingGroup(group.Message{
		Channel: config.ChannelWhatsApp, GroupID: "wag:" + info.Chat.String(), GroupTitle: waGroupTitle(cli, info.Chat),
		Author: group.Author{ID: waAuthorHandle(info), Name: waAuthorName(cli, info)}, Text: text, At: info.Timestamp,
		AddressedToZiz: mentioned || startsWithZiz(text), ReplyToZiz: replyToZiz,
		QuotedText: quoted, ReplyTo: replyTo, ReplyAuthor: replyAuthor, MentionedAuthors: mentions,
	})
}

func waDisplayName(name string) string {
	name = strings.TrimSpace(name)
	for _, r := range name {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return name
		}
	}
	return ""
}

func whatsappText(message *waE2E.Message) (string, *waE2E.ContextInfo) {
	if text := message.GetConversation(); text != "" {
		return text, nil
	}
	if extended := message.GetExtendedTextMessage(); extended != nil {
		return extended.GetText(), extended.GetContextInfo()
	}
	return "", nil
}

func waAuthorHandle(info types.MessageInfo) string {
	j := info.Sender
	if info.SenderAlt.Server == types.DefaultUserServer && info.SenderAlt.User != "" {
		j = info.SenderAlt
	}
	return prefix + j.ToNonAD().String()
}

func mentionedSelf(contextInfo *waE2E.ContextInfo, own types.JID) bool {
	if contextInfo == nil {
		return false
	}
	for _, raw := range contextInfo.GetMentionedJID() {
		if j, err := types.ParseJID(raw); err == nil && sameJID(j, own) {
			return true
		}
	}
	return false
}

func quotedSelf(contextInfo *waE2E.ContextInfo, own types.JID) bool {
	if contextInfo == nil {
		return false
	}
	j, err := types.ParseJID(contextInfo.GetParticipant())
	return err == nil && sameJID(j, own)
}

func sameJID(a, b types.JID) bool {
	return a == b || a.ToNonAD() == b.ToNonAD() || (a.User != "" && a.User == b.User)
}

func startsWithZiz(text string) bool {
	text = strings.ToLower(strings.TrimSpace(text))
	return strings.HasPrefix(text, "ziz,") || strings.HasPrefix(text, "ziz:") || strings.HasPrefix(text, "зиз,") || strings.HasPrefix(text, "зиз:")
}

// whatsappGroupReferences only trusts identifiers supplied by WhatsApp itself.
func whatsappGroupReferences(info *waE2E.ContextInfo, own types.JID) (group.Author, []group.Author) {
	if info == nil {
		return group.Author{}, nil
	}
	var reply group.Author
	if j, err := types.ParseJID(info.GetParticipant()); err == nil && !j.IsEmpty() && !sameJID(j, own) && !j.IsBot() {
		reply = group.Author{ID: prefix + j.ToNonAD().String()}
	}
	var mentions []group.Author
	for _, raw := range info.GetMentionedJID() {
		if j, err := types.ParseJID(raw); err == nil && !j.IsEmpty() && !sameJID(j, own) && !j.IsBot() {
			mentions = append(mentions, group.Author{ID: prefix + j.ToNonAD().String()})
		}
	}
	return reply, mentions
}
