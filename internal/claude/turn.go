package claude

import "context"

// Turn carries per-message routing state through every model call the agent
// makes while answering one incoming message (the tool-use loop can call the
// model several times). Once a turn is escalated to the cloud model it stays
// there, so a task is never handed back to the small model halfway through.
type Turn struct {
	Cloud  bool   // escalated: all further calls of this turn go to the cloud model
	Reason string // why it was escalated (for logs)
	Steps  int    // model calls made in this turn
	Local  int    // of which answered by the local model
}

type turnKey struct{}

// WithTurn starts a new turn. The agent calls it once per incoming message.
func WithTurn(ctx context.Context) context.Context {
	return context.WithValue(ctx, turnKey{}, &Turn{})
}

// TurnFrom returns the current turn, or nil outside the agent loop.
func TurnFrom(ctx context.Context) *Turn {
	t, _ := ctx.Value(turnKey{}).(*Turn)
	return t
}
