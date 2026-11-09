package browser

import (
	"context"

	"github.com/rauan/ziz/internal/desktop"
)

// Runner adapts the cloud browser session to the existing desktop computer-use
// loop. The model cycle stays in desktop.OpenAIRunner.
type Runner struct {
	Runner  desktop.Runner
	Session *Session
}

func (r Runner) Run(ctx context.Context, instruction string) (string, error) {
	return r.Runner.Run(ctx, instruction, r.Session, desktop.Info{Name: "облачный браузер", OS: "mac"})
}

var _ desktop.Hands = (*Session)(nil)
