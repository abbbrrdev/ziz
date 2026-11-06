package local

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestChatCompletionsRoundTrip(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path %s", r.URL.Path)
		}
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"<think>хм, кино</think>",
			"tool_calls":[{"id":"c1","type":"function","function":{"name":"kino_movies","arguments":"{\"query\":\"дюна\"}"}}]},
			"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":50,"completion_tokens":9}}`))
	}))
	defer srv.Close()

	c := New(srv.URL+"/v1/", "qwen3:8b")
	req := claude.Request{
		MaxTokens: 512,
		System:    []claude.Block{{Type: "text", Text: "ты Ziz"}},
		Tools:     []claude.Tool{{Name: "kino_movies", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}},
		Messages: []claude.Message{
			claude.UserText("что в кино?"),
			{Role: "assistant", Content: []claude.Block{{Type: "tool_use", ID: "p1", Name: "get_weather", Input: json.RawMessage(`{}`)}}},
			{Role: "user", Content: []claude.Block{{Type: "tool_result", ToolUseID: "p1", Content: `{"t":-5}`}}},
		},
	}
	resp, err := c.Create(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	if resp.StopReason != "tool_use" || len(resp.Content) != 1 || resp.Content[0].Name != "kino_movies" {
		t.Fatalf("resp = %+v (think block must be dropped)", resp)
	}
	msgs := got["messages"].([]any)
	if len(msgs) != 4 {
		t.Fatalf("messages = %v", msgs)
	}
	if m := msgs[0].(map[string]any); m["role"] != "system" || m["content"] != "ты Ziz" {
		t.Fatalf("system = %v", m)
	}
	if m := msgs[2].(map[string]any); m["tool_calls"] == nil {
		t.Fatalf("assistant tool_calls missing: %v", m)
	}
	if m := msgs[3].(map[string]any); m["role"] != "tool" || m["tool_call_id"] != "p1" {
		t.Fatalf("tool result = %v", m)
	}
	if tool := got["tools"].([]any)[0].(map[string]any); tool["type"] != "function" {
		t.Fatalf("tools = %v", tool)
	}
}
