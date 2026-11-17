// Package local talks to a self-hosted model through the OpenAI-compatible
// Chat Completions API — the one Ollama, llama.cpp server, vLLM and LM Studio
// all serve (e.g. http://127.0.0.1:11434/v1 for Ollama). It speaks the same
// request/response types as the claude package, so the agent and the router
// treat it like any other model.
package local

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/redact"
)

type Client struct {
	BaseURL string // ".../v1"
	Model   string
	APIKey  string // optional (vLLM/LM Studio may want one; Ollama ignores it)
	// NoThink turns off Qwen3's "thinking" phase (the /no_think switch) — on a
	// CPU server it is the difference between seconds and a minute per answer.
	NoThink bool
	// Temperature defaults to 0.4 (New's default) — lower it on a dedicated
	// Client instance for calls that must not improvise facts (задача 30b).
	Temperature float64
	HTTP        *http.Client
}

func New(baseURL, model string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(baseURL, "/"), Model: model, Temperature: 0.4,
		HTTP: &http.Client{Timeout: 5 * time.Minute}, // the router sets its own, tighter deadline
	}
}

// ---- wire types (OpenAI Chat Completions) ----

type toolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type message struct {
	Role       string     `json:"role"`
	Content    string     `json:"content"`
	ToolCalls  []toolCall `json:"tool_calls,omitempty"`
	ToolCallID string     `json:"tool_call_id,omitempty"`
}

type function struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type tool struct {
	Type     string   `json:"type"`
	Function function `json:"function"`
}

type request struct {
	Model       string    `json:"model"`
	Messages    []message `json:"messages"`
	Tools       []tool    `json:"tools,omitempty"`
	MaxTokens   int       `json:"max_tokens,omitempty"`
	Temperature float64   `json:"temperature"`
	Stream      bool      `json:"stream"`
}

type response struct {
	Choices []struct {
		Message      message `json:"message"`
		FinishReason string  `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Create implements agent.LLM.
func (c *Client) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	req.Sanitize()
	body := request{
		Model:       c.Model,
		Messages:    toMessages(req, c.NoThink && supportsNoThink(c.Model)),
		MaxTokens:   max(req.MaxTokens*2, 2048), // reasoning models also spend tokens thinking
		Temperature: c.Temperature,
	}
	for _, t := range req.Tools {
		body.Tools = append(body.Tools, tool{Type: "function", Function: function{Name: t.Name, Description: t.Description, Parameters: t.InputSchema}})
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	hreq.Header.Set("Content-Type", "application/json")
	if c.APIKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+c.APIKey)
	}
	hresp, err := c.HTTP.Do(hreq)
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	defer hresp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(hresp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if hresp.StatusCode != http.StatusOK {
		return nil, &claude.APIError{Status: hresp.StatusCode, Body: "local: " + string(b)}
	}
	var r response
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("local: decode: %w", err)
	}
	if len(r.Choices) == 0 {
		return nil, fmt.Errorf("local: empty response")
	}
	return fromMessage(r.Choices[0].Message, r.Usage.PromptTokens, r.Usage.CompletionTokens), nil
}

// supportsNoThink applies the /no_think prompt switch only to Qwen3 thinking
// checkpoints. Instruct checkpoints are trained without that mode; adding the
// switch there is unnecessary and may be interpreted as prompt text.
func supportsNoThink(model string) bool {
	name := strings.ToLower(strings.TrimSpace(model))
	return strings.HasPrefix(name, "qwen3") && !strings.Contains(name, "instruct")
}

// toMessages flattens Claude-style blocks into chat messages: tool_use blocks
// become assistant tool_calls, tool_result blocks become role=tool messages.
func toMessages(req claude.Request, noThink bool) []message {
	var out []message
	var sys []string
	for _, b := range req.System {
		if b.Text != "" {
			sys = append(sys, b.Text)
		}
	}
	if noThink {
		sys = append(sys, "/no_think")
	}
	if len(sys) > 0 {
		out = append(out, message{Role: "system", Content: strings.Join(sys, "\n\n")})
	}
	for _, m := range req.Messages {
		var text []string
		var calls []toolCall
		var results []message
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				text = append(text, b.Text)
			case "tool_use":
				args := string(b.Input)
				if args == "" {
					args = "{}"
				}
				tc := toolCall{ID: b.ID, Type: "function"}
				tc.Function.Name, tc.Function.Arguments = b.Name, args
				calls = append(calls, tc)
			case "tool_result":
				results = append(results, message{Role: "tool", ToolCallID: b.ToolUseID, Content: b.Content})
			}
		}
		if len(text) > 0 || len(calls) > 0 {
			out = append(out, message{Role: m.Role, Content: strings.Join(text, "\n"), ToolCalls: calls})
		}
		out = append(out, results...)
	}
	return out
}

// Qwen-style models may inline their reasoning; it must never reach the user.
var thinkRe = regexp.MustCompile(`(?s)<think>.*?</think>`)

func fromMessage(m message, in, out int) *claude.Response {
	r := &claude.Response{StopReason: "end_turn"}
	if text := strings.TrimSpace(thinkRe.ReplaceAllString(m.Content, "")); text != "" {
		r.Content = append(r.Content, claude.Block{Type: "text", Text: text})
	}
	for i, tc := range m.ToolCalls {
		id := tc.ID
		if id == "" {
			id = fmt.Sprintf("local_%d", i)
		}
		args := strings.TrimSpace(tc.Function.Arguments)
		if args == "" {
			args = "{}"
		}
		r.Content = append(r.Content, claude.Block{Type: "tool_use", ID: id, Name: tc.Function.Name, Input: json.RawMessage(args)})
		r.StopReason = "tool_use"
	}
	r.Usage.InputTokens, r.Usage.OutputTokens = in, out
	return r
}
