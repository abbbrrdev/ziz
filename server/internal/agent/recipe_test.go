package agent

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

func TestAutomationBlocksExternalTools(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	res := a.runTool(context.Background(), toolCtx{handle: "tg:1", city: 1, now: time.Now(), automation: true}, claude.Block{Type: "tool_use", ID: "x", Name: "contact_business", Input: json.RawMessage(`{}`)})
	if !res.IsError {
		t.Fatal("recipe must not contact a business")
	}
}
