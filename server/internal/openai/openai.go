// Package openai lets Ziz run on OpenAI models through the Responses API.
// It speaks the same request/response types as the claude package, so the
// agent doesn't care which provider is behind it.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/redact"
)

type Client struct {
	APIKey    string
	Model     string
	Reasoning string // "none" | "low" | "medium" | "" (don't send)
	BaseURL   string
	HTTP      *http.Client

	noReasoning bool // set after the model rejected the reasoning param
}

func New(apiKey, model, reasoning string) *Client {
	return &Client{
		APIKey: apiKey, Model: model, Reasoning: reasoning,
		BaseURL: "https://api.openai.com/v1",
		HTTP:    &http.Client{Timeout: 90 * time.Second},
	}
}

// ---- wire types ----

type item struct {
	Type    string `json:"type,omitempty"`
	Role    string `json:"role,omitempty"`
	Content any    `json:"content,omitempty"`
	// function_call / function_call_output
	CallID    string `json:"call_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Arguments string `json:"arguments,omitempty"`
	Output    string `json:"output,omitempty"`
}

type inputContent struct {
	Type     string `json:"type"` // input_text | input_image
	Text     string `json:"text,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
}

type function struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

type request struct {
	Model           string            `json:"model"`
	Instructions    string            `json:"instructions,omitempty"`
	Input           []item            `json:"input"`
	Tools           []function        `json:"tools,omitempty"`
	MaxOutputTokens int               `json:"max_output_tokens,omitempty"`
	Store           bool              `json:"store"`
	Reasoning       map[string]string `json:"reasoning,omitempty"`
}

type response struct {
	Output []struct {
		Type      string `json:"type"` // message | function_call | reasoning
		CallID    string `json:"call_id"`
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
		Content   []struct {
			Type string `json:"type"` // output_text
			Text string `json:"text"`
		} `json:"content"`
	} `json:"output"`
	Usage struct {
		InputTokens        int `json:"input_tokens"`
		OutputTokens       int `json:"output_tokens"`
		InputTokensDetails struct {
			CachedTokens int `json:"cached_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
}

// Create implements agent.LLM.
func (c *Client) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	req.Sanitize()
	body := request{
		Model:        c.Model,
		Instructions: joinText(req.System),
		Input:        toItems(req.Messages),
		// Reasoning models spend output tokens on thinking too, so give them room.
		MaxOutputTokens: max(req.MaxTokens*4, 4096),
		Store:           false,
	}
	for _, t := range req.Tools {
		body.Tools = append(body.Tools, function{Type: "function", Name: t.Name, Description: t.Description, Parameters: t.InputSchema})
	}
	if c.Reasoning != "" && !c.noReasoning {
		body.Reasoning = map[string]string{"effort": c.Reasoning}
	}

	resp, err := c.send(ctx, body)
	var ae *claude.APIError
	if err != nil && body.Reasoning != nil && asAPIError(err, &ae) && ae.Status == 400 && strings.Contains(ae.Body, "reasoning") {
		c.noReasoning = true // this model has no reasoning knob — retry without it
		body.Reasoning = nil
		resp, err = c.send(ctx, body)
	}
	if err != nil {
		return nil, err
	}
	return fromResponse(resp), nil
}

func asAPIError(err error, target **claude.APIError) bool {
	ae, ok := err.(*claude.APIError)
	if ok {
		*target = ae
	}
	return ok
}

func (c *Client) send(ctx context.Context, body request) (*response, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var lastErr error
	for attempt := range 4 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1<<attempt) * time.Second):
			}
		}
		resp, err := c.do(ctx, raw)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ae, ok := err.(*claude.APIError); ok && ae.Status != 429 && ae.Status < 500 {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, raw []byte) (*response, error) {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/responses", bytes.NewReader(raw))
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	hreq.Header.Set("Authorization", "Bearer "+c.APIKey)
	hreq.Header.Set("Content-Type", "application/json")
	hresp, err := c.HTTP.Do(hreq)
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	defer hresp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(hresp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if hresp.StatusCode != http.StatusOK {
		return nil, &claude.APIError{Status: hresp.StatusCode, Body: "openai: " + string(b)}
	}
	var r response
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, fmt.Errorf("openai: decode: %w", err)
	}
	return &r, nil
}

// toItems converts Claude-style messages into Responses API input items.
func toItems(msgs []claude.Message) []item {
	var out []item
	for _, m := range msgs {
		var text []string
		var content []inputContent
		hasImage := false
		flush := func() {
			if len(text) > 0 {
				out = append(out, item{Role: m.Role, Content: strings.Join(text, "\n")})
				text = nil
			}
		}
		for _, b := range m.Content {
			switch b.Type {
			case "text":
				text = append(text, b.Text)
				content = append(content, inputContent{Type: "input_text", Text: b.Text})
			case "image":
				if b.Source == nil || b.Source.Data == "" || b.Source.MediaType == "" {
					continue
				}
				hasImage = true
				content = append(content, inputContent{Type: "input_image", ImageURL: "data:" + b.Source.MediaType + ";base64," + b.Source.Data})
			case "tool_use":
				flush()
				args := string(b.Input)
				if args == "" {
					args = "{}"
				}
				out = append(out, item{Type: "function_call", CallID: b.ID, Name: b.Name, Arguments: args})
			case "tool_result":
				flush()
				out = append(out, item{Type: "function_call_output", CallID: b.ToolUseID, Output: b.Content})
			}
		}
		if hasImage {
			out = append(out, item{Role: m.Role, Content: content})
		} else {
			flush()
		}
	}
	return out
}

func fromResponse(r *response) *claude.Response {
	out := &claude.Response{StopReason: "end_turn"}
	for _, o := range r.Output {
		switch o.Type {
		case "message":
			for _, c := range o.Content {
				if c.Type == "output_text" && c.Text != "" {
					out.Content = append(out.Content, claude.Block{Type: "text", Text: c.Text})
				}
			}
		case "function_call":
			args := o.Arguments
			if strings.TrimSpace(args) == "" {
				args = "{}"
			}
			out.Content = append(out.Content, claude.Block{Type: "tool_use", ID: o.CallID, Name: o.Name, Input: json.RawMessage(args)})
			out.StopReason = "tool_use"
		}
	}
	out.Usage.InputTokens = r.Usage.InputTokens
	out.Usage.OutputTokens = r.Usage.OutputTokens
	out.Usage.CacheRead = r.Usage.InputTokensDetails.CachedTokens
	return out
}

func joinText(blocks []claude.Block) string {
	var parts []string
	for _, b := range blocks {
		if b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	return strings.Join(parts, "\n\n")
}
