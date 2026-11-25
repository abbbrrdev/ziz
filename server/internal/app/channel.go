package app

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
)

// MaxVoiceDuration is the longest voice note or audio file Ziz will
// transcribe; longer ones get a "send it shorter" reply instead of being
// downloaded. Shared by the Telegram and WhatsApp channels.
const MaxVoiceDuration = 3 * time.Minute

// Channel is a messenger plugged into Ziz from outside the core module
// (WhatsApp lives in its own Go module so the core stays dependency-free).
type Channel interface {
	// Name as used in ZIZ_CHANNEL, e.g. "whatsapp".
	Name() string
	// Prefix of handles this channel owns, e.g. "wa:".
	Prefix() string
	// Start connects and begins delivering incoming messages to host.Incoming.
	// It returns once the channel is up; listening continues until ctx ends.
	Start(ctx context.Context, host Host) error
	Send(ctx context.Context, to, text string) error
	Typing(ctx context.Context, to string)
	// Check is used by `ziz doctor`; returns a short status line.
	Check(ctx context.Context, cfg *config.Config) (string, error)
}

// PhotoChannel is an optional extension for messenger plugins that can send
// an image with a caption. Keeping it separate leaves text-only plugins
// compatible with the core Channel contract.
type PhotoChannel interface {
	Channel
	SendPhoto(context.Context, string, []byte, string) error
}

// DocumentChannel is an optional extension for messenger plugins that can
// send an arbitrary file (задача 30's .xlsx/.docx/.pptx) with its real,
// human-chosen filename — unlike SendPhoto this is never a fixed name like
// "browser.png".
type DocumentChannel interface {
	Channel
	SendDocument(ctx context.Context, to, filename string, data []byte) error
}

// AudioChannel optionally sends an Ogg/Opus voice note.
type AudioChannel interface {
	Channel
	SendAudio(ctx context.Context, to string, data []byte) error
}

// Host is what Ziz offers to a channel plugin.
type Host interface {
	Config() *config.Config
	Log() *slog.Logger
	// Incoming hands a message to Ziz. handle is the reply address (with the
	// channel prefix); extra identities (e.g. "+7701…") are used for the allow-list.
	Incoming(handle, text string, identities ...string)
	// IncomingLocation hands over a shared geo point. Ziz keeps only the city.
	IncomingLocation(handle string, lat, lon float64, identities ...string)
	// IncomingVoice hands over a voice note or audio file's raw bytes
	// (already within MaxVoiceDuration — the channel checks that first, to
	// avoid downloading anything longer). Ziz transcribes it and feeds the
	// agent the text, tagged as voice.
	IncomingVoice(handle string, audio []byte, mime string, identities ...string)
	// IncomingPhoto hands over an image kept only in memory. caption is the
	// messenger caption, never a durable filename or media URL.
	IncomingPhoto(handle string, image []byte, mime, caption string, identities ...string)
	// IncomingForwarded hands over a text message the channel's own protocol
	// marked as forwarded (e.g. WhatsApp ContextInfo.IsForwarded). Ziz treats
	// the text as someone else's words to understand, not a direct request —
	// see internal/app/forward.go.
	IncomingForwarded(handle, text string, identities ...string)
	// IncomingGroup delivers a pre-filtered or potentially addressed group
	// message. The app applies global group mode, limits and privacy rules.
	IncomingGroup(group.Message)
	// IncomingGroupPhoto is the image equivalent of IncomingGroup. The
	// adapter already checked whether the group message addressed Ziz.
	IncomingGroupPhoto(group.Message, []byte, string)
	// IncomingGroupPollVote passes decrypted native-poll option hashes. The app
	// maps hashes to the poll's stored options without retaining group chatter.
	IncomingGroupPollVote(channel, nativeID, author string, optionHashes [][]byte)
	// IncomingPollVote passes decrypted native-poll option hashes from a
	// personal (non-group) chat — the vote on a show_options card.
	IncomingPollVote(handle, nativeID string, optionHashes [][]byte, identities ...string)
}

// enabledPlugins returns the plugins switched on in ZIZ_CHANNEL and fails on
// channels this binary was built without.
func enabledPlugins(cfg *config.Config, plugins []Channel) ([]Channel, error) {
	var out []Channel
	for _, name := range cfg.Channels {
		if name == config.ChannelTelegram || name == config.ChannelIMessage {
			continue
		}
		found := false
		for _, p := range plugins {
			if p.Name() == name {
				out = append(out, p)
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("this ziz build has no %s channel — build it from the %s/ folder (see README)", name, name)
		}
	}
	return out, nil
}
