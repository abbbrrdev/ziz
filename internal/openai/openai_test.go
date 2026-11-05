package openai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestToolRoundTrip(t *testing.T) {
	var reqs []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/responses" || r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("bad request %s %s", r.URL.Path, r.Header.Get("Authorization"))
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		reqs = append(reqs, body)
		if len(reqs) == 1 {
			w.Write([]byte(`{"output":[
				{"type":"reasoning","summary":[]},
				{"type":"function_call","call_id":"call_1","name":"kino_movies","arguments":"{\"query\":\"шымыр\"}"}],
				"usage":{"input_tokens":100,"output_tokens":20,"input_tokens_details":{"cached_tokens":80}}}`))
			return
		}
		w.Write([]byte(`{"output":[{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Нашёл Шымыр 🍿"}]}]}`))
	}))
	defer srv.Close()

	c := New("k", "gpt-6-luna", "low")
	c.BaseURL = srv.URL
	tools := []claude.Tool{{Name: "kino_movies", Description: "d", InputSchema: json.RawMessage(`{"type":"object"}`)}}
	system := []claude.Block{{Type: "text", Text: "ты Ziz"}}
	msgs := []claude.Message{claude.UserText("что идёт?")}

	r1, err := c.Create(context.Background(), claude.Request{MaxTokens: 1024, System: system, Messages: msgs, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if r1.StopReason != "tool_use" || len(r1.Content) != 1 || r1.Content[0].ID != "call_1" || r1.Usage.CacheRead != 80 {
		t.Fatalf("r1 = %+v", r1)
	}
	first := reqs[0]
	if first["instructions"] != "ты Ziz" || first["store"] != false || first["reasoning"].(map[string]any)["effort"] != "low" {
		t.Fatalf("request 1 = %v", first)
	}
	if tool := first["tools"].([]any)[0].(map[string]any); tool["type"] != "function" || tool["name"] != "kino_movies" {
		t.Fatalf("tool = %v", tool)
	}

	// Agent appends the tool call and its result, then asks again.
	msgs = append(msgs,
		claude.Message{Role: "assistant", Content: r1.Content},
		claude.Message{Role: "user", Content: []claude.Block{{Type: "tool_result", ToolUseID: "call_1", Content: `[{"id":12047}]`}}},
	)
	r2, err := c.Create(context.Background(), claude.Request{MaxTokens: 1024, System: system, Messages: msgs, Tools: tools})
	if err != nil {
		t.Fatal(err)
	}
	if r2.StopReason != "end_turn" || r2.Text() != "Нашёл Шымыр 🍿" {
		t.Fatalf("r2 = %+v", r2)
	}
	in := reqs[1]["input"].([]any)
	if len(in) != 3 {
		t.Fatalf("input items = %v", in)
	}
	call, out := in[1].(map[string]any), in[2].(map[string]any)
	if call["type"] != "function_call" || call["call_id"] != "call_1" || !strings.Contains(call["arguments"].(string), "шымыр") {
		t.Fatalf("function_call item = %v", call)
	}
	if out["type"] != "function_call_output" || out["call_id"] != "call_1" || out["output"] != `[{"id":12047}]` {
		t.Fatalf("function_call_output item = %v", out)
	}
}

func TestDropsUnsupportedReasoning(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if _, has := body["reasoning"]; has {
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"Unsupported parameter: 'reasoning.effort'"}}`))
			return
		}
		w.Write([]byte(`{"output":[{"type":"message","content":[{"type":"output_text","text":"ок"}]}]}`))
	}))
	defer srv.Close()
	c := New("k", "m", "low")
	c.BaseURL = srv.URL
	r, err := c.Create(context.Background(), claude.Request{MaxTokens: 10, Messages: []claude.Message{claude.UserText("hi")}})
	if err != nil || r.Text() != "ок" || calls != 2 {
		t.Fatalf("r=%v err=%v calls=%d", r, err, calls)
	}
	// Next call goes straight without the param.
	if _, err := c.Create(context.Background(), claude.Request{MaxTokens: 10, Messages: []claude.Message{claude.UserText("hi")}}); err != nil || calls != 3 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
