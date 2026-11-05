package app

import (
	"context"
	"log/slog"

	"github.com/rauan/ziz/internal/config"
)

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

// Host is what Ziz offers to a channel plugin.
type Host interface {
	Config() *config.Config
	Log() *slog.Logger
	// Incoming hands a message to Ziz. handle is the reply address (with the
	// channel prefix); extra identities (e.g. "+7701…") are used for the allow-list.
	Incoming(handle, text string, identities ...string)
}
