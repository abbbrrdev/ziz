package claude

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCreateRetriesOverload(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("missing headers")
		}
		var req Request
		_ = json.NewDecoder(r.Body).Decode(&req)
		if req.Model != "m" || req.MaxTokens != 10 {
			t.Errorf("bad request %+v", req)
		}
		if calls == 1 {
			w.WriteHeader(529)
			return
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"привет"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	c := New("k", "m")
	c.BaseURL = srv.URL
	resp, err := c.Create(context.Background(), Request{MaxTokens: 10, Messages: []Message{UserText("hi")}})
	if err != nil || resp.Text() != "привет" || calls != 2 {
		t.Fatalf("resp=%v err=%v calls=%d", resp, err, calls)
	}
}

// TestCreateSanitizesBrokenRawMessage reproduces задача 2's crash: a tool
// definition with an incomplete InputSchema (a hand-typed JSON literal
// missing a closing brace — exactly my_data's bug) and a history tool_use
// block with empty arguments used to make json.Marshal fail for the whole
// request with "unexpected end of JSON input", so the agent could never
// respond — not just to that one tool call, to anything, ever. Create must
// sanitize both before encoding and still answer normally.
func TestCreateSanitizesBrokenRawMessage(t *testing.T) {
	var gotBody struct {
		Tools    []Tool    `json:"tools"`
		Messages []Message `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(`{"content":[{"type":"text","text":"ок"}],"stop_reason":"end_turn"}`))
	}))
	defer srv.Close()
	c := New("k", "m")
	c.BaseURL = srv.URL

	brokenSchema := json.RawMessage(`{"type":"object","properties":{"x":{"type":"string"}}`) // missing final }
	req := Request{
		MaxTokens: 10,
		Tools:     []Tool{{Name: "my_data", InputSchema: brokenSchema}},
		Messages: []Message{
			UserText("мои данные"),
			{Role: "assistant", Content: []Block{{Type: "tool_use", ID: "1", Name: "my_data", Input: json.RawMessage("")}}},
			{Role: "user", Content: []Block{{Type: "tool_result", ToolUseID: "1", Content: "ok"}}},
		},
	}
	resp, err := c.Create(context.Background(), req)
	if err != nil {
		t.Fatalf("Create should succeed after sanitizing, got err=%v", err)
	}
	if resp.Text() != "ок" {
		t.Fatalf("resp=%v", resp)
	}
	if !json.Valid(gotBody.Tools[0].InputSchema) || string(gotBody.Tools[0].InputSchema) != "{}" {
		t.Errorf("tool schema not sanitized: %s", gotBody.Tools[0].InputSchema)
	}
	if !json.Valid(gotBody.Messages[1].Content[0].Input) || string(gotBody.Messages[1].Content[0].Input) != "{}" {
		t.Errorf("tool_use input not sanitized: %s", gotBody.Messages[1].Content[0].Input)
	}
	// The original Request's slices must be untouched — Sanitize must never
	// mutate a caller's (possibly shared/cached) tool list in place.
	if string(req.Tools[0].InputSchema) != string(brokenSchema) {
		t.Error("Sanitize must not mutate the caller's original Tools slice")
	}
}

func TestCreateNoRetryOn400(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.WriteHeader(400)
	}))
	defer srv.Close()
	c := New("k", "m")
	c.BaseURL = srv.URL
	if _, err := c.Create(context.Background(), Request{MaxTokens: 1}); err == nil || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
