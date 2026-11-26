package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type fakeMyDataDelete struct{ requestDeleteCalls int }

func (f *fakeMyDataDelete) Summary(context.Context, string) (string, error) {
	return "сводка", nil
}
func (f *fakeMyDataDelete) Export(context.Context, string) error { return nil }
func (f *fakeMyDataDelete) RequestDelete(context.Context, string) (string, error) {
	f.requestDeleteCalls++
	return "план удаления", nil
}
func (f *fakeMyDataDelete) ConfirmDelete(string) bool { return true }
func (f *fakeMyDataDelete) Delete(context.Context, string, string) (string, error) {
	return "удалено", nil
}
func (f *fakeMyDataDelete) DeleteDocuments(context.Context, string) (int, error) { return 0, nil }
func (f *fakeMyDataDelete) DeleteSites(context.Context, string) (int, error)     { return 0, nil }

// TestMyDataDeleteAllMarksCardShown guards against a stray "👍" landing right
// after the deletion-confirmation card: RequestDelete shows that card itself
// via a side channel (internal/app's myDataManager), not through the model
// calling ask_choice, so runMyData must mark it shown itself.
func TestMyDataDeleteAllMarksCardShown(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakeMyDataDelete{}
	a.SetMyData(fake)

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
