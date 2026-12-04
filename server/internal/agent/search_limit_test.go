package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/places"
)

type countingPlacesFinder struct{ calls int }

func (*countingPlacesFinder) Source() string { return "test" }
func (f *countingPlacesFinder) Search(context.Context, string, float64, float64, int, int, time.Time) ([]places.Place, error) {
	f.calls++
	return nil, nil
}
func TestConversationLimitsParallelPlaceSearches(t *testing.T) {
	calls := make([]claude.Block, 6)
	for i := range calls {
		calls[i] = claude.Block{Type: "tool_use", ID: fmt.Sprint(i), Name: "find_places", Input: json.RawMessage(`{"query":"торт"}`)}
	}
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "tool_use", Content: calls}, {StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Готово"}}}}}
	a, _ := newTestAgent(t, llm)
	finder := &countingPlacesFinder{}
	a.SetPlaces(finder)
	_, err := a.runConversation(context.Background(), toolCtx{city: kino.CityAlmaty}, nil, []claude.Message{claude.UserText("торт")})
	if err != nil {
		t.Fatal(err)
	}
	if finder.calls != 4 {
		t.Fatalf("calls = %d, want 4", finder.calls)
	}
	req := llm.reqs[1]
	for _, tool := range req.Tools {
		if tool.Name == "find_places" {
			t.Fatal("find_places still offered")
		}
	}
	results := req.Messages[len(req.Messages)-1].Content
	if len(results) != 6 || !results[4].IsError || !strings.Contains(results[4].Content, "search__web_search") || !results[5].IsError {
		t.Fatalf("results = %#v", results)
	}
}
