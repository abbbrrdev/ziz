package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

// confirmSummaryMaxRunes keeps a confirmSummary builder's result short
// enough to always fit rich.Choices.Validate's 160-rune title limit — the
// whole confirmation card is just that title (see internal/app/rich.go's
// compact "button"/"button_confirm" rendering), so every builder truncates
// through this helper rather than risking Propose failing outright on a
// long business name or message.
const confirmSummaryMaxRunes = 150

func truncateSummary(s string) string {
	r := []rune(s)
	if len(r) <= confirmSummaryMaxRunes {
		return s
	}
	return string(r[:confirmSummaryMaxRunes-1]) + "…"
}

// ConfirmGate is implemented by internal/app (docs/security-audit-2026-11.md
// #9): a pending-gated tool (see the tool.confirmSummary field) never
// executes on the model's say-so alone. Propose records exactly what the
// model asked for and shows its own confirmation card, built from summary —
// never from anything the model might write afterward — and returns once
// that card is shown. The actual tool only runs later, when internal/app's
// resolution of a verified "Да" (a real button tap, a literal да/нет reply
// to that specific card, or a mobile tap — never a forwarded message, an
// email or a website) consumes the matching pending action exactly once and
// calls Agent.RunConfirmedTool.
type ConfirmGate interface {
	Propose(ctx context.Context, owner string, group *group.Message, kind, summary, taskID string, args json.RawMessage) error
}

func (a *Agent) SetConfirmGate(g ConfirmGate) { a.confirmGate = g }

var errNoConfirmGate = errors.New("[internal note — do not quote, reply in the user's language] confirmation isn't set up on the server right now; tell the person this action can't be done at the moment")

// confirmedShown is the tool_result every pending-gated call gets back on
// success — deliberately generic and the same regardless of kind, since the
// card itself (built by internal/app from the tool's own summary) is what
// the person actually sees.
const confirmedShown = `{"status":"[internal note — do not quote, reply in the user's language] a confirmation card with the exact details was shown to the person; wait for their answer, don't call this again unless something about it changes"}`

// invoke runs a tool call, routing a pending-gated one (confirmSummary set)
// through the confirmation gate instead of straight to run. Centralized
// here — not duplicated inside every gated tool's own run — so the
// invariant ("no external action without a verified Да on its exact
// arguments") holds for all of them the same way; see runTool's call site.
func (a *Agent) invoke(ctx context.Context, tc toolCtx, name string, t tool, input json.RawMessage) (any, error) {
	if t.confirmSummary == nil {
		return t.run(ctx, a, tc, input)
	}
	summary, err := t.confirmSummary(ctx, a, tc, input)
	if err != nil {
		return nil, err
	}
	if summary == "" {
		// Not actually external this time (e.g. order_flowers still in
		// search mode, no business/phone chosen yet) — run normally.
		return t.run(ctx, a, tc, input)
	}
	if a.confirmGate == nil {
		return nil, errNoConfirmGate
	}
	if err := a.confirmGate.Propose(ctx, tc.handle, tc.group, name, summary, tc.taskID, input); err != nil {
		return nil, err
	}
	// The confirmation card is the reply: without this, the model's
	// intentionally empty text makes Handle append a stray "👍" after it.
	claude.TurnFrom(ctx).MarkCardShown("[internal note — do not quote, reply in the user's language] [showed confirmation: " + summary + "]")
	var out any
	_ = json.Unmarshal([]byte(confirmedShown), &out)
	return out, nil
}

// RunConfirmedTool re-invokes a pending-gated tool's own run directly,
// bypassing the gate entirely — the only legitimate caller is internal/app's
// confirmation resolution, strictly after pending.Store.Resolve consumed the
// matching pending action exactly once. args and taskID are exactly what the
// original call proposed (pending.Action.Args/TaskID), not anything derived
// from a later message, so the action that actually runs is the one that was
// shown on the card, never a substitute.
func (a *Agent) RunConfirmedTool(ctx context.Context, kind, owner, taskID string, args json.RawMessage) (any, error) {
	t, ok := a.toolIndex[kind]
	if !ok {
		return nil, fmt.Errorf("unknown tool %s", kind)
	}
	tc := toolCtx{handle: owner, now: time.Now().In(a.loc), taskID: taskID, confirmed: true}
	return t.run(ctx, a, tc, args)
}

// ProposePendingAction lets a tool with its own bespoke two-phase protocol
// (my_data's delete_all action, web_task's confirmed resume) show a
// confirmation card itself, from inside its own run — for a plain
// tool.confirmSummary-gated tool (see invoke), the dispatcher already does
// this uniformly and a tool never needs to call it directly. args is
// whatever RunConfirmedTool should replay on approval — not necessarily
// this call's own input (my_data, for one, replays a fixed
// {"action":"delete_all"} with tc.confirmed doing the gating, never a
// "confirmed" field the model could set itself).
func (a *Agent) ProposePendingAction(ctx context.Context, tc toolCtx, kind, summary string, args json.RawMessage) error {
	if a.confirmGate == nil {
		return errNoConfirmGate
	}
	return a.confirmGate.Propose(ctx, tc.handle, tc.group, kind, summary, tc.taskID, args)
}
