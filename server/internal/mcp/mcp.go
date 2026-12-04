// Package mcp is a minimal Model Context Protocol client over Streamable
// HTTP (JSON-RPC 2.0): initialize → notifications/initialized → tools/list →
// tools/call. A server may answer either as plain JSON or as a single
// text/event-stream (SSE) event — this client accepts both.
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/rauan/ziz/internal/netguard"
	"github.com/rauan/ziz/internal/redact"
	"github.com/rauan/ziz/internal/usage"
)

const protocolVersion = "2025-06-18"

// Tool is one tool a server exposes. InputSchema is a JSON Schema object —
// the same shape claude.Tool.InputSchema expects, so it can be reused as is.
type Tool struct {
	Name        string           `json:"name"`
	Description string           `json:"description"`
	InputSchema json.RawMessage  `json:"inputSchema"`
	Annotations *ToolAnnotations `json:"annotations,omitempty"`
}

// ToolAnnotations are optional MCP hints supplied by the tool's server.
// A present false ReadOnlyHint is deliberately different from no annotations:
// callers must not infer that an unannotated tool is safe to run.
type ToolAnnotations struct {
	ReadOnlyHint bool `json:"readOnlyHint,omitempty"`
}

// Client talks to one MCP server. Create with New, then call Initialize
// before ListTools or CallTool.
type Client struct {
	Name  string // local label, e.g. "search" — not sent to the server
	URL   string
	Token string // optional Bearer token
	HTTP  *http.Client
	// Usage is optional. Only the configured `search` server is metered;
	// bootstrap calls (Initialize/ListTools) deliberately are not.
	Usage *usage.Recorder

	sessionID atomic.Value // string, set from the server's Mcp-Session-Id
	reconnect sync.Mutex
	nextID    atomic.Int64
}

func New(name, url, token string) *Client {
	return &Client{Name: name, URL: url, Token: token, HTTP: netguard.NewHTTPClient(30 * time.Second)}
}

type rpcRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      *int64 `json:"id,omitempty"` // omitted → a notification, no response expected
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type rpcResponse struct {
	Result json.RawMessage `json:"result"`
	Error  *rpcError       `json:"error"`
}

// Initialize performs the MCP handshake. Call it once before any other method.
func (c *Client) Initialize(ctx context.Context) error {
	previousSession := c.currentSession()
	params := map[string]any{
		"protocolVersion": protocolVersion,
		"capabilities":    map[string]any{},
		"clientInfo":      map[string]any{"name": "ziz", "version": "0.1"},
	}
	if _, err := c.callWithSession(ctx, "initialize", params, ""); err != nil {
		return fmt.Errorf("initialize: %w", err)
	}
	if err := c.notify(ctx, "notifications/initialized"); err != nil {
		c.sessionID.Store(previousSession)
		return fmt.Errorf("notifications/initialized: %w", err)
	}
	return nil
}

// ListTools returns the server's tools.
func (c *Client) ListTools(ctx context.Context) ([]Tool, error) {
	raw, err := c.call(ctx, "tools/list", nil)
	if err != nil {
		return nil, fmt.Errorf("tools/list: %w", err)
	}
	var out struct {
		Tools []Tool `json:"tools"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("tools/list: decode: %w", err)
	}
	return out.Tools, nil
}

// CallTool invokes a tool and returns its text content, joined with
// newlines. nil, empty, or JSON null args represent an empty object.
func (c *Client) CallTool(ctx context.Context, name string, args json.RawMessage) (string, error) {
	if trimmed := bytes.TrimSpace(args); len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		args = json.RawMessage("{}")
	}
	raw, err := c.call(ctx, "tools/call", map[string]any{"name": name, "arguments": json.RawMessage(args)})
	if err != nil {
		return "", fmt.Errorf("tools/call %s: %w", name, err)
	}
	var out struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		IsError bool `json:"isError"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("tools/call %s: decode: %w", name, err)
	}
	var parts []string
	for _, b := range out.Content {
		if b.Type == "text" && b.Text != "" {
			parts = append(parts, b.Text)
		}
	}
	text := strings.Join(parts, "\n")
	if out.IsError {
		if text == "" {
			text = "tool reported an error"
		}
		return "", fmt.Errorf("tools/call %s: %s", name, text)
	}
	if c.Usage != nil && strings.EqualFold(c.Name, "search") {
		_, _ = c.Usage.RecordContext(ctx, usage.Event{Provider: "parallel", Model: name, Requests: 1})
	}
	return text, nil
}

// call sends a JSON-RPC request expecting a result and returns its raw
// "result" field.
func (c *Client) call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	sid := c.currentSession()
	raw, err := c.callWithSession(ctx, method, params, sid)
	var expired *sessionExpiredError
	if !errors.As(err, &expired) || sid == "" {
		return raw, err
	}
	// Only one caller performs the handshake; others reuse the new session.
	c.reconnect.Lock()
	defer c.reconnect.Unlock()
	if c.currentSession() == sid {
		if err := c.Initialize(ctx); err != nil {
			return nil, fmt.Errorf("reconnect: %w", err)
		}
	}
	return c.callWithSession(ctx, method, params, c.currentSession())
}

type sessionExpiredError struct{ message string }

func (e *sessionExpiredError) Error() string { return e.message }

func (c *Client) currentSession() string {
	sid, _ := c.sessionID.Load().(string)
	return sid
}

func (c *Client) callWithSession(ctx context.Context, method string, params any, sid string) (json.RawMessage, error) {
	id := c.nextID.Add(1)
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", ID: &id, Method: method, Params: params})
	if err != nil {
		return nil, err
	}
	resp, err := c.send(ctx, body, sid)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 {
		message := fmt.Sprintf("HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
		if resp.StatusCode == http.StatusNotFound && sid != "" {
			return nil, &sessionExpiredError{message: message}
		}
		return nil, errors.New(message)
	}
	if isEventStream(resp.Header.Get("Content-Type")) {
		if raw, err = sseData(raw); err != nil {
			return nil, err
		}
	}
	var out rpcResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("decode: %w", err)
	}
	if out.Error != nil {
		return nil, fmt.Errorf("%s (code %d)", out.Error.Message, out.Error.Code)
	}
	if method == "initialize" {
		c.sessionID.Store(resp.Header.Get("Mcp-Session-Id"))
	}
	return out.Result, nil
}

// notify sends a JSON-RPC notification (no id, no response body expected).
func (c *Client) notify(ctx context.Context, method string) error {
	body, err := json.Marshal(rpcRequest{JSONRPC: "2.0", Method: method})
	if err != nil {
		return err
	}
	resp, err := c.send(ctx, body, c.currentSession())
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode >= 300 {
		return fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return nil
}

func (c *Client) send(ctx context.Context, body []byte, sid string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.URL, bytes.NewReader(body))
	if err != nil {
		return nil, redact.Secret(err, c.Token)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	if sid != "" {
		req.Header.Set("Mcp-Session-Id", sid)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, redact.Secret(err, c.Token)
	}
	return resp, nil
}

func isEventStream(contentType string) bool {
	return strings.Contains(contentType, "text/event-stream")
}

// sseData extracts the JSON payload from one SSE "message" event: the lines
// starting with "data:" up to the first blank line, joined with "\n" per
// the SSE spec. One Streamable HTTP response carries exactly one such event.
func sseData(raw []byte) ([]byte, error) {
	sc := bufio.NewScanner(bytes.NewReader(raw))
	sc.Buffer(make([]byte, 0, 64*1024), 8<<20)
	var data []string
	for sc.Scan() {
		line := sc.Text()
		if line == "" {
			if len(data) > 0 {
				return []byte(strings.Join(data, "\n")), nil
			}
			continue
		}
		if rest, ok := strings.CutPrefix(line, "data:"); ok {
			data = append(data, strings.TrimPrefix(rest, " "))
		}
	}
	if len(data) > 0 {
		return []byte(strings.Join(data, "\n")), nil
	}
	return nil, errors.New("mcp: no data in SSE stream")
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// Connect performs the full bootstrap for one server: handshake then
// tools/list. Callers should log and continue without the server on error —
// Ziz must work fine with any MCP server unavailable.
func Connect(ctx context.Context, name, url, token string) (*Client, []Tool, error) {
	c := New(name, url, token)
	return connect(ctx, c)
}

func connect(ctx context.Context, c *Client) (*Client, []Tool, error) {
	if err := c.Initialize(ctx); err != nil {
		return nil, nil, err
	}
	tools, err := c.ListTools(ctx)
	if err != nil {
		return nil, nil, err
	}
	return c, tools, nil
}
