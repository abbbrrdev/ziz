package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type fakeMyDataDelete struct {
	requestDeleteCalls, deleteCalls int
}

func (f *fakeMyDataDelete) Summary(context.Context, string) (string, error) {
	return "сводка", nil
}
func (f *fakeMyDataDelete) Export(context.Context, string) error { return nil }
func (f *fakeMyDataDelete) RequestDelete(context.Context, string) (string, error) {
	f.requestDeleteCalls++
	return "план удаления", nil
}
func (f *fakeMyDataDelete) Delete(context.Context, string) (string, error) {
	f.deleteCalls++
	return "удалено", nil
}
func (f *fakeMyDataDelete) DeleteDocuments(context.Context, string) (int, error) { return 0, nil }
func (f *fakeMyDataDelete) DeleteSites(context.Context, string) (int, error)     { return 0, nil }

// TestMyDataDeleteAllMarksCardShown guards against a stray "👍" landing right
// after the deletion-confirmation card: runMyData proposes the pending
// action itself (ProposePendingAction), not through the model calling
// ask_choice, so it must mark the card shown itself.
func TestMyDataDeleteAllMarksCardShown(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeMyDataDelete{}
	a.SetMyData(fake)
	a.SetConfirmGate(&fakeConfirmGate{})

	ctx := claude.WithTurn(context.Background())
	result := a.runTool(ctx, toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "my_data", Input: json.RawMessage(`{"action":"delete_all"}`)})
	if result.IsError {
		t.Fatalf("my_data delete_all = %+v", result)
	}
	if fake.requestDeleteCalls != 1 {
		t.Fatalf("RequestDelete calls = %d, want 1", fake.requestDeleteCalls)
	}
	if !claude.TurnFrom(ctx).CardShown() {
		t.Fatal("CardShown() = false, want true after delete_all's own confirmation card")
	}
}

// TestMyDataDeleteAllModelCannotSelfApprove is the critical regression for
// docs/security-audit-2026-11.md #9: my_data has its own bespoke two-phase
// protocol (not the generic tool.confirmSummary gate every other
// pending-gated tool uses), so it must gate on toolCtx.confirmed — set only
// by Agent.RunConfirmedTool after a verified Да — and never on anything the
// model's own tool call could claim. A direct, model-initiated call (the
// kind prompt injection could produce) must only ever propose, never delete.
func TestMyDataDeleteAllModelCannotSelfApprove(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeMyDataDelete{}
	a.SetMyData(fake)
	a.SetConfirmGate(&fakeConfirmGate{})

	// A model call has no way to set tc.confirmed; my_data's schema doesn't
	// even have a "confirmed" field anymore, but even if something injected
	// one, invoke/runTool never derives tc.confirmed from tool arguments.
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"},
		claude.Block{Type: "tool_use", ID: "x", Name: "my_data", Input: json.RawMessage(`{"action":"delete_all","confirmed":true}`)})
	if result.IsError {
		t.Fatalf("my_data delete_all = %+v", result)
	}
	if fake.deleteCalls != 0 {
		t.Fatal("a model-initiated call must never delete, regardless of what it puts in its own arguments")
	}

	out, err := a.RunConfirmedTool(context.Background(), "my_data", "tg:1", "", json.RawMessage(MyDataDeleteAllArgs))
	if err != nil {
		t.Fatal(err)
	}
	if fake.deleteCalls != 1 {
		t.Fatalf("deleteCalls = %d, want exactly 1 after the verified confirmation", fake.deleteCalls)
	}
	if m, ok := out.(map[string]string); !ok || m["result"] != "удалено" {
		t.Fatalf("out = %#v", out)
	}
}
