package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/telegram"
)

// ---------- outgoing messages: one Sender for every channel ----------

// router delivers a message to the right channel by the recipient's handle:
// "tg:<id>" → Telegram, plugin prefixes (e.g. "wa:") → plugin, anything else → iMessage.
type router struct {
	tg      *telegram.Client
	im      *imessage.Bridge
	plugins []Channel
	groups  *groupManager
}

func (r router) plugin(to string) Channel {
	for _, p := range r.plugins {
		if strings.HasPrefix(to, p.Prefix()) {
			return p
		}
	}
	return nil
}

func (r router) Send(ctx context.Context, to, text string) error {
	if r.groups != nil && isGroupHandle(to) {
		return r.groups.Send(ctx, to, text)
	}
	if p := r.plugin(to); p != nil {
		return p.Send(ctx, to, text)
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		return r.tg.Send(ctx, chatID, text)
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver to %q", to)
	}
	return r.im.Send(ctx, to, text)
}

func isGroupHandle(handle string) bool {
	return strings.HasPrefix(handle, "tgg:") || strings.HasPrefix(handle, "wag:") || strings.HasPrefix(handle, "img:")
}

func (r router) Typing(ctx context.Context, to string) {
	if p := r.plugin(to); p != nil {
		p.Typing(ctx, to)
		return
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok && r.tg != nil {
		if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
			r.tg.Typing(ctx, chatID)
		}
	}
}

// OfferLocation shows a one-tap "share location" button where the channel
// supports it (Telegram). Elsewhere it does nothing.
func (r router) OfferLocation(ctx context.Context, to string) {
	id, ok := strings.CutPrefix(to, "tg:")
	if !ok || r.tg == nil {
		return
	}
	if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
		_ = r.tg.AskLocation(ctx, chatID,
			"Кстати, чтобы я подбирал всё рядом с тобой — можешь одним нажатием отправить геолокацию 👇 Запомню только город.",
			"📍 Отправить мой город")
	}
}

// host implements Host for plugins.
type host struct {
	a *app
	d *dispatcher
	r router
}

func (h *host) Config() *config.Config { return h.a.cfg }
func (h *host) Log() *slog.Logger      { return h.a.log }

func (h *host) Incoming(handle, text string, identities ...string) {
	h.a.incoming(h.d, h.r, handle, text, identities...)
}

func (h *host) IncomingLocation(handle string, lat, lon float64, identities ...string) {
	h.a.incomingLocation(h.d, h.r, handle, lat, lon, identities...)
}

func (h *host) IncomingVoice(handle string, audio []byte, mime string, identities ...string) {
	h.a.incomingVoice(h.d, h.r, handle, audio, mime, identities...)
}

func (h *host) IncomingPhoto(handle string, image []byte, mime, caption string, identities ...string) {
	h.a.incomingPhoto(h.d, h.r, handle, image, mime, caption, identities...)
}

func (h *host) IncomingGroup(message group.Message) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.Incoming(message)
	}
}

func (h *host) IncomingGroupPhoto(message group.Message, image []byte, mime string) {
	message.Image, message.ImageMIME = image, mime
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.Incoming(message)
	}
}

func (h *host) IncomingGroupPollVote(channel, nativeID, author string, optionHashes [][]byte) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.NativeVoteHashes(channel, nativeID, author, optionHashes)
	}
}

func (h *host) IncomingPollVote(handle, nativeID string, optionHashes [][]byte, identities ...string) {
	h.a.incomingPollVote(h.d, h.r, handle, nativeID, optionHashes, identities...)
}
