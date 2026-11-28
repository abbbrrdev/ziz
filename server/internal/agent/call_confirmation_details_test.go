package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestCallSummaryIncludesExactDetailsAndRejectsTruncation(t *testing.T) {
	raw := json.RawMessage(`{"business":"Кафе","phone":"+77001234567","purpose":"стол на 4 в 19:30","on_behalf_of":"Алия","allowed":"зал"}`)
	summary, err := callBusinessSummary(context.Background(), nil, toolCtx{}, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, wanted := range []string{"Кафе", "+77001234567", "стол на 4 в 19:30", "Алия", "зал"} {
		if !strings.Contains(summary, wanted) {
			t.Fatalf("missing %q in %q", wanted, summary)
		}
	}
	long, _ := json.Marshal(map[string]string{"business": "Кафе", "phone": "+77001234567", "purpose": strings.Repeat("а", 200)})
	if _, err = callBusinessSummary(context.Background(), nil, toolCtx{}, long); err == nil {
		t.Fatal("long confirmation must be rejected, not truncated")
	}
	if _, err = callBusinessSummary(context.Background(), nil, toolCtx{}, json.RawMessage(`{"business":"Кафе","purpose":"стол"}`)); err == nil {
		t.Fatal("missing number must be rejected")
	}
}

func TestCallBusinessDoesNotDialBeforeConfirmation(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	calls := 0
	a.SetCaller(func(_ context.Context, _ string, _ CallRequest) (string, error) { calls++; return "", nil })
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)
	input := json.RawMessage(`{"business":"Кафе","phone":"+77001234567","purpose":"стол на 4 в 19:30","on_behalf_of":"Алия"}`)
	_, err := a.invoke(context.Background(), toolCtx{handle: "tg:1"}, "call_business", a.toolIndex["call_business"], input)
	if err != nil {
		t.Fatal(err)
	}
	if calls != 0 || len(gate.calls) != 1 {
		t.Fatalf("calls=%d confirmations=%d", calls, len(gate.calls))
	}
	for _, s := range []string{"Кафе", "+77001234567", "19:30", "Алия"} {
		if !strings.Contains(gate.calls[0].summary, s) {
			t.Fatalf("confirmation omits %q", s)
		}
	}
}
