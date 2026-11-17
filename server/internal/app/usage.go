package app

import (
	"context"

	"github.com/rauan/ziz/internal/usage"
)

// recordUsage intentionally never receives text, audio, URLs, or a raw
// handle: attribution is read from the context and hashed in usage.Recorder.
func (a *app) recordUsage(ctx context.Context, event usage.Event) {
	if a.usage == nil {
		return
	}
	if _, err := a.usage.RecordContext(ctx, event); err != nil {
		a.log.Warn("usage: record", "provider", event.Provider, "model", event.Model, "err", err)
	}
}
