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
