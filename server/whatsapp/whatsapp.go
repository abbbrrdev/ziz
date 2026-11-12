// Package main builds ziz with an extra WhatsApp channel (via whatsmeow —
// WhatsApp's multi-device protocol, the number works as a "linked device").
//
// It lives in its own Go module so the core ziz stays dependency-free.
// Build:  cd whatsapp && go build -o ../bin/ziz-wa .
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	waLog "go.mau.fi/whatsmeow/util/log"
	"google.golang.org/protobuf/proto"
	_ "modernc.org/sqlite" // pure-Go SQLite: no cgo, cross-compiles anywhere

	"github.com/rauan/ziz/internal/app"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/render"
)

func main() { app.Main(&channel{}) }

const prefix = "wa:"

type channel struct {
	mu     sync.Mutex
	client *whatsmeow.Client
}

func (c *channel) Name() string   { return config.ChannelWhatsApp }
func (c *channel) Prefix() string { return prefix }

// connect opens (or creates) the WhatsApp session stored in data/whatsapp.db.
func (c *channel) connect(ctx context.Context, cfg *config.Config, verbose bool) (*whatsmeow.Client, error) {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + filepath.Join(cfg.DataDir, "whatsapp.db") + "?_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)"
	level := "WARN"
	if verbose {
		level = "INFO"
	}
	container, err := sqlstore.New(ctx, "sqlite", dsn, waLog.Stdout("wa-db", "WARN", false))
	if err != nil {
		return nil, fmt.Errorf("open whatsapp store: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, err
	}
	return whatsmeow.NewClient(device, waLog.Stdout("wa", level, false)), nil
}

func (c *channel) Start(ctx context.Context, h app.Host) error {
	cfg, log := h.Config(), h.Log()
	cli, err := c.connect(ctx, cfg, false)
	if err != nil {
		return err
	}

	cli.AddEventHandler(func(evt any) {
		switch e := evt.(type) {
		case *events.Message:
			c.onMessage(h, e)
		case *events.JoinedGroup:
			c.onJoinedGroup(h, e)
		case *events.Connected:
			_ = cli.SendPresence(context.Background(), types.PresenceAvailable) // needed for "typing…"
			log.Info("whatsapp connected", "as", cli.Store.ID.User)
		case *events.LoggedOut:
			log.Error("whatsapp: logged out — delete data/whatsapp.db and link the number again", "reason", e.Reason)
		case *events.TemporaryBan:
			log.Error("whatsapp: temporary ban", "info", e.String())
		}
	})

	if cli.Store.ID == nil {
		if err := c.pair(ctx, cli, h); err != nil {
			return err
		}
	} else if err := cli.Connect(); err != nil {
		return err
	}

	c.mu.Lock()
	c.client = cli
	c.mu.Unlock()
	context.AfterFunc(ctx, cli.Disconnect)
	return nil
}

// pair links the number on first start: it prints an 8-character code to
// enter in WhatsApp → Linked devices → Link with phone number.
func (c *channel) pair(ctx context.Context, cli *whatsmeow.Client, h app.Host) error {
	phone := strings.TrimPrefix(config.NormalizeHandle(os.Getenv("ZIZ_WA_PHONE")), "+")
	if phone == "" {
		return errors.New("first start: set ZIZ_WA_PHONE=+7… in .env (the number WhatsApp runs on) to get a link code")
	}
	qr, err := cli.GetQRChannel(ctx)
	if err != nil {
		return err
	}
	if err := cli.Connect(); err != nil {
		return err
	}

	asked := false
	for item := range qr {
		switch {
		case item.Event == whatsmeow.QRChannelEventCode:
			if asked {
				continue // QR codes keep rotating; we use the phone code instead
			}
			asked = true
			code, err := cli.PairPhone(ctx, phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
			if err != nil {
				return fmt.Errorf("pairing code: %w", err)
			}
			fmt.Printf("\n📱 WhatsApp на телефоне с номером +%s:\n"+
				"   Настройки → Связанные устройства → Привязка устройства → «Привязать по номеру телефона»\n"+
				"   Код: %s   (действует ~2 минуты)\n\n", phone, code)
		case item == whatsmeow.QRChannelSuccess:
			h.Log().Info("whatsapp linked ✅")
			return nil
		case item.Event == "error":
			return fmt.Errorf("pairing failed: %v", item.Error)
		default:
			return fmt.Errorf("pairing ended (%s) — run ziz again for a new code", item.Event)
		}
	}
	return errors.New("pairing channel closed")
}

func (c *channel) onMessage(h app.Host, e *events.Message) {
	info := e.Info
	if info.IsFromMe || info.Chat.Server == types.BroadcastServer {
		return
	}
	if time.Since(info.Timestamp) > 10*time.Minute { // backlog synced after reconnect
		return
	}
	if info.IsGroup {
		c.onGroupMessage(h, e)
		return
	}
	handle := prefix + info.Chat.ToNonAD().String()

	// The phone number is used for the allow-list; with WhatsApp's new LID
	// addressing it may arrive in SenderAlt instead of Sender.
	var ids []string
	for _, j := range []types.JID{info.Sender, info.SenderAlt} {
		if j.Server == types.DefaultUserServer && j.User != "" {
			ids = append(ids, "+"+j.User)
		}
	}

	c.markRead(info)

	// A vote on a native poll Ziz created for a show_options card in this
	// personal chat (group polls are decrypted in onGroupMessage instead).
	if vote := e.Message.GetPollUpdateMessage(); vote != nil {
		decrypted, err := c.currentClient().DecryptPollVote(context.Background(), e)
		if err != nil {
			h.Log().Warn("whatsapp: decrypt poll vote", "err", err)
			return
		}
		key := vote.GetPollCreationMessageKey()
		if key == nil || key.GetID() == "" {
			return
		}
		h.IncomingPollVote(handle, key.GetID(), decrypted.GetSelectedOptions(), ids...)
		return
	}

	// A shared location: Ziz keeps only the nearest city.
	if loc := e.Message.GetLocationMessage(); loc != nil {
		h.IncomingLocation(handle, loc.GetDegreesLatitude(), loc.GetDegreesLongitude(), ids...)
		return
	}
	if loc := e.Message.GetLiveLocationMessage(); loc != nil {
		h.IncomingLocation(handle, loc.GetDegreesLatitude(), loc.GetDegreesLongitude(), ids...)
		return
	}

	if audio := e.Message.GetAudioMessage(); audio != nil {
		c.onAudio(h, handle, audio, ids)
		return
	}
	if image := e.Message.GetImageMessage(); image != nil {
		c.onImage(h, handle, image, image.GetMimetype(), image.GetCaption(), ids)
		return
	}
	if doc := e.Message.GetDocumentMessage(); doc != nil && strings.HasPrefix(doc.GetMimetype(), "image/") {
		c.onImage(h, handle, doc, doc.GetMimetype(), doc.GetCaption(), ids)
		return
	}

	text := e.Message.GetConversation()
	if text == "" {
		text = e.Message.GetExtendedTextMessage().GetText()
	}
	if strings.TrimSpace(text) == "" {
		return // photos, stickers — later
	}
	h.Incoming(handle, text, ids...)
}

func (c *channel) onJoinedGroup(h app.Host, e *events.JoinedGroup) {
	if e.JID.IsEmpty() {
		return
	}
	h.Log().Info("whatsapp group joined", "group", "wag:"+e.JID.String())
	h.IncomingGroup(group.Message{Channel: config.ChannelWhatsApp, GroupID: "wag:" + e.JID.String()})
}

// onGroupMessage is deliberately strict: WhatsApp accounts see all group
// traffic, so we only ever forward an explicit address, a reply to Ziz, or a
// potential text-poll vote (the shared core discards the latter unless one is
// actually active). No ordinary message is persisted or shown to the model.
func (c *channel) onGroupMessage(h app.Host, e *events.Message) {
	info := e.Info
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
			Channel: config.ChannelWhatsApp, GroupID: "wag:" + info.Chat.String(),
			Author: group.Author{ID: waAuthorHandle(info), Name: info.PushName}, Text: text,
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
	h.IncomingGroup(group.Message{
		Channel: config.ChannelWhatsApp, GroupID: "wag:" + info.Chat.String(),
		Author: group.Author{ID: waAuthorHandle(info), Name: info.PushName}, Text: text,
		AddressedToZiz: mentioned || startsWithZiz(text), ReplyToZiz: replyToZiz,
		QuotedText: quoted, ReplyTo: replyTo,
	})
}

func (c *channel) currentClient() *whatsmeow.Client {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.client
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

// onAudio handles a voice note or audio file: too long gets a friendly
// "shorter please" reply without downloading; otherwise it's downloaded
// in-memory and handed to Ziz for transcription.
func (c *channel) onAudio(h app.Host, handle string, audio *waE2E.AudioMessage, ids []string) {
	if d := time.Duration(audio.GetSeconds()) * time.Second; d > app.MaxVoiceDuration {
		h.Incoming(handle, "[Я отправил голосовое длиннее 3 минут. Вежливо попроси прислать покороче или написать текстом.]", ids...)
		return
	}
	c.mu.Lock()
	cli := c.client
	c.mu.Unlock()
	if cli == nil {
		return
	}
	data, err := cli.Download(context.Background(), audio)
	if err != nil {
		h.Log().Error("whatsapp: download voice", "err", err)
		h.Incoming(handle, "[Я отправил голосовое, но скачать не получилось — технический сбой. "+
			"Вежливо попроси прислать ещё раз или написать текстом.]", ids...)
		return
	}
	h.IncomingVoice(handle, data, audio.GetMimetype(), ids...)
}

// onImage mirrors onAudio: a supported image lives only in memory while it is
// handed to the host. The allow-list check happens before WhatsApp media is
// downloaded at all.
func (c *channel) onImage(h app.Host, handle string, media whatsmeow.DownloadableMessage, mime, caption string, ids []string) {
	all := append([]string{handle}, ids...)
	if !h.Config().Allowed(all...) {
		return
	}
	c.mu.Lock()
	cli := c.client
	c.mu.Unlock()
	if cli == nil {
		return
	}
	data, err := cli.Download(context.Background(), media)
	if err != nil {
		h.Log().Error("whatsapp: download image", "err", err)
		h.Incoming(handle, "[Я отправил фото, но скачать его не получилось. Вежливо попроси прислать ещё раз.]", ids...)
		return
	}
	h.IncomingPhoto(handle, data, mime, caption, ids...)
}

func (c *channel) markRead(info types.MessageInfo) {
	c.mu.Lock()
	cli := c.client
	c.mu.Unlock()
	if cli != nil {
		_ = cli.MarkRead(context.Background(), []types.MessageID{info.ID}, time.Now(), info.Chat, info.Sender)
	}
}

func (c *channel) jid(to string) (*whatsmeow.Client, types.JID, error) {
	c.mu.Lock()
	cli := c.client
	c.mu.Unlock()
	if cli == nil {
		return nil, types.JID{}, errors.New("whatsapp is not connected")
	}
	raw := strings.TrimPrefix(to, prefix)
	if !strings.Contains(raw, "@") { // allow "wa:+7701…"
		raw = strings.TrimPrefix(config.NormalizeHandle(raw), "+") + "@" + types.DefaultUserServer
	}
	j, err := types.ParseJID(raw)
	return cli, j, err
}

func (c *channel) Send(ctx context.Context, to, text string) error {
	cli, j, err := c.jid(to)
	if err != nil {
		return err
	}
	_ = cli.SendChatPresence(ctx, j, types.ChatPresencePaused, types.ChatPresenceMediaText)
	_, err = cli.SendMessage(ctx, j, &waE2E.Message{Conversation: proto.String(render.WhatsApp(text))})
	return err
}

// SendPoll creates a native poll in a personal chat for a show_options card
// (ordinary WhatsApp buttons and list messages are not reliable for a linked,
// non-Business-API account). It is discovered by a type assertion from
// internal/app, mirroring GroupChannel.
func (c *channel) SendPoll(ctx context.Context, to, question string, options []string) (string, error) {
	cli, j, err := c.jid(to)
	if err != nil {
		return "", err
	}
	plainOptions := make([]string, len(options))
	for i, option := range options {
		plainOptions[i] = render.Plain(option)
	}
	response, err := cli.SendMessage(ctx, j, cli.BuildPollCreation(render.Plain(question), plainOptions, 1))
	if err != nil {
		return "", err
	}
	return string(response.ID), nil
}

// GroupChannel exposes WhatsApp's group operations to the channel-neutral
// app layer. It is discovered by a type assertion, so personal messaging
// remains compatible with older plugin builds.
func (c *channel) GroupChannel() group.Channel { return waGroupChannel{channel: c} }

type waGroupChannel struct{ channel *channel }

func waGroupJID(message group.Message) (types.JID, error) {
	return types.ParseJID(strings.TrimPrefix(message.GroupID, "wag:"))
}

func (g waGroupChannel) Reply(ctx context.Context, message group.Message, text, replyTo string) error {
	cli := g.channel.currentClient()
	if cli == nil {
		return errors.New("whatsapp is not connected")
	}
	chat, err := waGroupJID(message)
	if err != nil {
		return err
	}
	parts := strings.SplitN(replyTo, "|", 2)
	text = render.WhatsApp(text)
	content := &waE2E.Message{Conversation: proto.String(text)}
	if len(parts) > 0 && parts[0] != "" {
		contextInfo := &waE2E.ContextInfo{StanzaID: proto.String(parts[0]), RemoteJID: proto.String(chat.String())}
		if len(parts) == 2 && parts[1] != "" {
			contextInfo.Participant = proto.String(parts[1])
		}
		content.ExtendedTextMessage = &waE2E.ExtendedTextMessage{Text: proto.String(text), ContextInfo: contextInfo}
		content.Conversation = nil
	}
	_, err = cli.SendMessage(ctx, chat, content)
	return err
}

func (g waGroupChannel) DirectMessage(ctx context.Context, author group.Author, text string) error {
	return g.channel.Send(ctx, author.ID, text)
}

func (g waGroupChannel) CreatePoll(ctx context.Context, message group.Message, question string, options []string, multiple bool) (string, error) {
	cli := g.channel.currentClient()
	if cli == nil {
		return "", errors.New("whatsapp is not connected")
	}
	chat, err := waGroupJID(message)
	if err != nil {
		return "", err
	}
	count := 1
	if multiple {
		count = 0
	} // zero means any number of selections in whatsmeow
	plainOptions := make([]string, len(options))
	for i, option := range options {
		plainOptions[i] = render.Plain(option)
	}
	response, err := cli.SendMessage(ctx, chat, cli.BuildPollCreation(render.Plain(question), plainOptions, count))
	return string(response.ID), err
}

// WhatsApp exposes no public close-poll operation for normal accounts. Ziz
// closes its local tally; the existing native poll can simply remain visible.
func (waGroupChannel) ClosePoll(context.Context, group.Message, string) error { return nil }

func (g waGroupChannel) Leave(ctx context.Context, message group.Message) error {
	cli := g.channel.currentClient()
	if cli == nil {
		return errors.New("whatsapp is not connected")
	}
	chat, err := waGroupJID(message)
	if err != nil {
		return err
	}
	return cli.LeaveGroup(ctx, chat)
}

func (waGroupChannel) Capabilities() group.Capabilities {
	return group.Capabilities{NativePolls: true, Mentions: true, Replies: true}
}

func (c *channel) Typing(ctx context.Context, to string) {
	if cli, j, err := c.jid(to); err == nil {
		_ = cli.SendChatPresence(ctx, j, types.ChatPresenceComposing, types.ChatPresenceMediaText)
	}
}

func (c *channel) Check(ctx context.Context, cfg *config.Config) (string, error) {
	cli, err := c.connect(ctx, cfg, false)
	if err != nil {
		return "", err
	}
	if cli.Store.ID == nil {
		return "номер ещё не привязан — запусти ziz, он покажет код привязки", nil
	}
	return "привязан номер +" + cli.Store.ID.User, nil
}
