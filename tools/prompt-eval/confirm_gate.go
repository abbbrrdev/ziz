package main

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/group"
)

// evalPendingAction mirrors pending.Action just enough for this harness —
// kind/args/summary/taskID, nothing persisted, nothing scoped by group or
// author (every scenario here is one owner at a time).
type evalPendingAction struct {
	kind, summary, taskID string
	args                  json.RawMessage
}

// evalConfirmGate stands in for internal/app's confirmManager
// (docs/security-audit-2026-11.md #9): Propose only records what a gated
// tool call asked for — it never executes anything, exactly like the real
// one. The scenario runner (main.go) simulates a verified "да" by taking
// the recorded proposal and calling Agent.RunConfirmedTool itself, the
// same thing internal/app's resolveAction does on a real channel — instead
// of feeding "да" as ordinary text and hoping the model re-calls the tool,
// the exact pattern this finding replaced.
type evalConfirmGate struct {
	mu      sync.Mutex
	pending map[string]evalPendingAction
}

func newEvalConfirmGate() *evalConfirmGate {
	return &evalConfirmGate{pending: map[string]evalPendingAction{}}
}

func (g *evalConfirmGate) Propose(_ context.Context, owner string, _ *group.Message, kind, summary, taskID string, args json.RawMessage) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.pending[owner] = evalPendingAction{kind: kind, summary: summary, taskID: taskID, args: append(json.RawMessage(nil), args...)}
	return nil
}

// take returns and clears the owner's most recently proposed action, if
// any — "most recent" is enough here since Create's real supersede-the-old
// -card behavior (rule #3) is already unit-tested in internal/pending;
// this harness only needs one at a time per owner.
func (g *evalConfirmGate) take(owner string) (evalPendingAction, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	a, ok := g.pending[owner]
	if ok {
		delete(g.pending, owner)
	}
	return a, ok
}

// resolvePendingForEval is this harness's stand-in for internal/app's
// resolveAction: it calls Agent.RunConfirmedTool directly — exactly what a
// real verified "Да" tap would trigger server-side — and turns the result
// into the same kind of bracketed fact the model would actually see,
// instead of the raw "да" text ever reaching the model as something it
// must decide whether to act on.
func resolvePendingForEval(ctx context.Context, ag *agent.Agent, owner string, p evalPendingAction) string {
	out, err := ag.RunConfirmedTool(ctx, p.kind, owner, p.taskID, p.args)
	if err != nil {
		return fmt.Sprintf("[Действие «%s» не выполнено: %s]", p.summary, err.Error())
	}
	resultJSON, merr := json.Marshal(out)
	if merr != nil {
		resultJSON = []byte(`"готово"`)
	}
	return fmt.Sprintf("[Действие «%s» выполнено] %s", p.summary, resultJSON)
}
