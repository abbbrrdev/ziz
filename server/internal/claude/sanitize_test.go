package claude

import (
	"encoding/json"
	"testing"
)

func TestSanitizeNoopWhenAllValid(t *testing.T) {
	tools := []Tool{{Name: "a", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	msgs := []Message{UserText("hi")}
	req := Request{Tools: tools, Messages: msgs}
	req.Sanitize()
	if len(req.Tools) != 1 || &req.Tools[0] != &tools[0] {
		t.Error("Sanitize should return the exact same backing slice when nothing is broken")
	}
	if len(req.Messages) != 1 || &req.Messages[0] != &msgs[0] {
		t.Error("Sanitize should return the exact same backing slice when nothing is broken")
	}
}

func TestSanitizeFixesOnlyTheBrokenTool(t *testing.T) {
	good := json.RawMessage(`{"type":"object","properties":{}}`)
	bad := json.RawMessage(`{"type":"object"`) // truncated
	req := Request{Tools: []Tool{{Name: "a", InputSchema: good}, {Name: "b", InputSchema: bad}}}
	req.Sanitize()
	if string(req.Tools[0].InputSchema) != string(good) {
		t.Errorf("good tool schema changed: %s", req.Tools[0].InputSchema)
	}
	if string(req.Tools[1].InputSchema) != "{}" {
		t.Errorf("bad tool schema not fixed: %s", req.Tools[1].InputSchema)
	}
}

func TestSanitizeTreatsEmptyAndNilSchemaAsBroken(t *testing.T) {
	req := Request{Tools: []Tool{{Name: "nil"}, {Name: "empty", InputSchema: json.RawMessage{}}}}
	req.Sanitize()
	for _, tl := range req.Tools {
		if string(tl.InputSchema) != "{}" {
			t.Errorf("%s: schema = %q, want {}", tl.Name, tl.InputSchema)
		}
	}
}

func TestSanitizeLeavesTextAndNonToolUseBlocksAlone(t *testing.T) {
	msgs := []Message{
		{Role: "user", Content: []Block{{Type: "text", Text: "hi"}}},
		{Role: "user", Content: []Block{{Type: "tool_result", ToolUseID: "1", Content: "ok"}}},
	}
	req := Request{Messages: msgs}
	req.Sanitize()
	if &req.Messages[0] != &msgs[0] || &req.Messages[1] != &msgs[1] {
		t.Error("Sanitize should not copy messages that have no broken tool_use block")
	}
}

func TestSanitizeFixesToolUseAcrossMultipleMessages(t *testing.T) {
	msgs := []Message{
		{Role: "assistant", Content: []Block{{Type: "tool_use", ID: "1", Input: json.RawMessage(`{"ok":true}`)}}},
		{Role: "user", Content: []Block{{Type: "tool_result", ToolUseID: "1", Content: "ok"}}},
		{Role: "assistant", Content: []Block{{Type: "tool_use", ID: "2", Input: json.RawMessage("")}}},
	}
	req := Request{Messages: msgs}
	req.Sanitize()
	if string(req.Messages[0].Content[0].Input) != `{"ok":true}` {
		t.Errorf("first tool_use should be untouched: %s", req.Messages[0].Content[0].Input)
	}
	if string(req.Messages[2].Content[0].Input) != "{}" {
		t.Errorf("second tool_use should be fixed: %s", req.Messages[2].Content[0].Input)
	}
}
