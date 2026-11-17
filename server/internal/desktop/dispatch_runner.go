package desktop

import "context"

// DispatchRunner picks between the legacy OpenAIRunner and the new
// AgentDesktopRunner per task (задача 44, флаг ZIZ_DESKTOP_ENGINE):
// "legacy" always uses the old engine (for the period while clients are
// updating); otherwise AgentDesktop is used whenever the device reported
// an agent-desktop version on its last poll, and Legacy covers every
// client that hasn't updated yet — so an operator can roll the new client
// out gradually without the server ever refusing an old one.
type DispatchRunner struct {
	Legacy       Runner
	AgentDesktop Runner
	// Engine is ZIZ_DESKTOP_ENGINE: "legacy" forces the old engine for
	// every device; anything else (default "agent-desktop") prefers the
	// new one per device, as described above.
	Engine string
}

func (d *DispatchRunner) Run(ctx context.Context, instruction string, dev Hands, info Info) (string, error) {
	if d.Engine != "legacy" && info.AgentDesktop && d.AgentDesktop != nil {
		return d.AgentDesktop.Run(ctx, instruction, dev, info)
	}
	return d.Legacy.Run(ctx, instruction, dev, info)
}
