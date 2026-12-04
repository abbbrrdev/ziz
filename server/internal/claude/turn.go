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

	// documentProgress prevents one model turn from publishing the same
	// doc_generate progress line twice when the tool call is repeated.
	documentProgress map[string]struct{}

	// cardSummary is set once show_options/ask_choice successfully sends an
	// interactive card this turn — the card itself is the reply, so the
	// agent must not also append a "👍" filler when the model's own text
	// comes back empty (both tools explicitly tell it not to add anything).
	// Its content (see rich.Options.HistorySummary) replaces that empty text
	// in store.History instead, so a future turn — the person's button
	// choice, arriving as an ordinary message — still has whatever the card
	// offered (titles, buy/booking URLs) to resolve against.
	cardSummary string
	// cardFinal: the card is the whole answer (order_branches' branch list) —
	// any text the model adds after it («выберите, список выше») is dropped.
	cardFinal bool
}

// MarkCardShown records that an interactive card (show_options/ask_choice)
// was sent to the person this turn. summary must be non-empty — it is what
// CardShown reports as having happened.
func (t *Turn) MarkCardShown(summary string) {
	if t != nil && summary != "" {
		t.cardSummary = summary
	}
}

// MarkCardFinal is MarkCardShown for a card that fully answers the turn:
// the model's own text after it is not sent.
func (t *Turn) MarkCardFinal(summary string) {
	if t != nil && summary != "" {
		t.cardSummary, t.cardFinal = summary, true
	}
}

// CardFinal reports whether MarkCardFinal was called this turn.
func (t *Turn) CardFinal() bool { return t != nil && t.cardFinal }

// CardShown reports whether MarkCardShown was called this turn.
func (t *Turn) CardShown() bool {
	return t != nil && t.cardSummary != ""
}

// CardSummary returns what MarkCardShown recorded, or "" if no card was shown.
func (t *Turn) CardSummary() string {
	if t == nil {
		return ""
	}
	return t.cardSummary
}

// MarkDocumentProgress records a generated-document request for this turn.
// It returns true only the first time a given request is seen. Turns are used
// by one tool-use loop serially, so no lock is needed here.
func (t *Turn) MarkDocumentProgress(key string) bool {
	if t == nil {
		return true
	}
	if t.documentProgress == nil {
		t.documentProgress = make(map[string]struct{})
	}
	if _, seen := t.documentProgress[key]; seen {
		return false
	}
	t.documentProgress[key] = struct{}{}
	return true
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
