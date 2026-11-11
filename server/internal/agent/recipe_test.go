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

func TestAutomationUsesReadOnlyAllowlist(t *testing.T) {
	for _, name := range []string{"kino_now_playing", "list_connectors", "get_weather", "get_rates", "email_search", "email_read", "calendar_list", "calendar_free_slots", "set_reminder", "track_followup", "task_update", "use_connector"} {
		if externalAutomationTool(name) {
			t.Errorf("%s should be allowed", name)
		}
	}
	for _, name := range []string{"computer_task", "escalate_to_human", "create_recipe", "import_recipe", "contact_business", "calendar_add_event", "web_task", "connect_mcp"} {
		if !externalAutomationTool(name) {
			t.Errorf("%s should require a person", name)
		}
	}
}
