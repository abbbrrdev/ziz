// Package claude is a small, dependency-free client for the Anthropic
// Messages API with tool use.
package claude

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

type Client struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

func New(apiKey, model string) *Client {
	return &Client{
		APIKey: apiKey, Model: model, BaseURL: "https://api.anthropic.com",
		HTTP: &http.Client{Timeout: 90 * time.Second},
	}
}

// Block is one content block of a message.
type Block struct {
	Type string `json:"type"` // text | image | tool_use | tool_result

	Text string `json:"text,omitempty"`

	// tool_use
	ID    string          `json:"id,omitempty"`
	Name  string          `json:"name,omitempty"`
	Input json.RawMessage `json:"input,omitempty"`

	// tool_result
	ToolUseID string `json:"tool_use_id,omitempty"`
	Content   string `json:"content,omitempty"`
	IsError   bool   `json:"is_error,omitempty"`

	CacheControl *CacheControl `json:"cache_control,omitempty"`
	Source       *ImageSource  `json:"source,omitempty"`
}

// ImageSource is an in-memory image attached to one current model request.
// It deliberately has no filename or URL: callers must not persist images.
type ImageSource struct {
	Type      string `json:"type"`       // always "base64"
	MediaType string `json:"media_type"` // image/jpeg
	Data      string `json:"data"`       // base64, without a data: prefix
}

type CacheControl struct {
	Type string `json:"type"` // "ephemeral"
}

type Message struct {
	Role    string  `json:"role"` // user | assistant
	Content []Block `json:"content"`
}

func UserText(s string) Message {
	return Message{Role: "user", Content: []Block{{Type: "text", Text: s}}}
}

// UserImage attaches a normalized image to a user message. The bytes remain
// in memory and are never suitable for history or durable tool payloads.
func UserImage(text, mime string, image []byte) Message {
	return Message{Role: "user", Content: []Block{
		{Type: "text", Text: text},
		{Type: "image", Source: &ImageSource{Type: "base64", MediaType: mime, Data: base64.StdEncoding.EncodeToString(image)}},
	}}
}
func AssistantText(s string) Message {
	return Message{Role: "assistant", Content: []Block{{Type: "text", Text: s}}}
}

type Tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type Request struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    []Block   `json:"system,omitempty"`
	Messages  []Message `json:"messages"`
	Tools     []Tool    `json:"tools,omitempty"`
}

type Response struct {
	Content    []Block `json:"content"`
	StopReason string  `json:"stop_reason"`
	Usage      struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		CacheRead    int `json:"cache_read_input_tokens"`
	} `json:"usage"`
}

// Text joins all text blocks of the response.
func (r *Response) Text() string {
	var b bytes.Buffer
	for _, c := range r.Content {
		if c.Type == "text" {
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(c.Text)
		}
	}
	return b.String()
}

type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string { return fmt.Sprintf("anthropic: HTTP %d: %s", e.Status, e.Body) }

// Create sends one Messages API request, retrying on overload and rate limits.
func (c *Client) Create(ctx context.Context, req Request) (*Response, error) {
	if req.Model == "" {
		req.Model = c.Model
	}
	req.Sanitize()
	body, err := json.Marshal(req)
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
		resp, err := c.do(ctx, body)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if ae, ok := err.(*APIError); ok && ae.Status != 429 && ae.Status != 529 && ae.Status < 500 {
			return nil, err // client error: retrying won't help
		}
	}
	return nil, lastErr
}

func (c *Client) do(ctx context.Context, body []byte) (*Response, error) {
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	hreq.Header.Set("x-api-key", c.APIKey)
	hreq.Header.Set("anthropic-version", "2023-06-01")
	hreq.Header.Set("content-type", "application/json")

	hresp, err := c.HTTP.Do(hreq)
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	defer hresp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(hresp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if hresp.StatusCode != http.StatusOK {
		return nil, &APIError{Status: hresp.StatusCode, Body: string(raw)}
	}
	var resp Response
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("anthropic: decode: %w", err)
	}
	return &resp, nil
}
