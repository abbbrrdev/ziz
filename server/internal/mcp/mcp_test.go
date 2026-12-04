package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeServer is a minimal MCP server for tests. sse controls whether
// responses are framed as a single SSE "message" event or plain JSON —
// real servers (e.g. Parallel's) do either depending on negotiation.
type fakeServer struct {
	sse        bool
	sessionID  string
	gotToken   string
	gotSession []string
	calls      []map[string]any
}

func (f *fakeServer) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.gotToken = r.Header.Get("Authorization")
		f.gotSession = append(f.gotSession, r.Header.Get("Mcp-Session-Id"))

		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatalf("bad request body: %v", err)
		}

		if req.ID == nil { // notification: no response body
			w.Header().Set("Mcp-Session-Id", f.sessionID)
			w.WriteHeader(http.StatusAccepted)
			return
		}

		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": protocolVersion, "capabilities": map[string]any{}}
		case "tools/list":
			result = map[string]any{"tools": []Tool{
				{Name: "web_search", Description: "search the web", InputSchema: json.RawMessage(`{"type":"object"}`)},
			}}
		case "tools/call":
			var call map[string]any
			_ = json.Unmarshal(req.Params, &call)
			f.calls = append(f.calls, call)
			name, _ := call["name"].(string)
			switch name {
			case "web_search":
				result = map[string]any{
					"isError": false,
					"content": []map[string]string{{"type": "text", "text": `{"results":["ok"]}`}},
				}
			case "boom":
				result = map[string]any{
					"isError": true,
					"content": []map[string]string{{"type": "text", "text": "rate limited"}},
				}
			default:
				http.Error(w, "unknown tool", 400)
				return
			}
		default:
			http.Error(w, "unknown method "+req.Method, 400)
			return
		}

		resp := map[string]any{"jsonrpc": "2.0", "id": *req.ID, "result": result}
		body, _ := json.Marshal(resp)

		w.Header().Set("Mcp-Session-Id", f.sessionID)
		if f.sse {
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(http.StatusOK)
			fmt.Fprintf(w, "event: message\ndata: %s\n\n", body)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write(body)
	}
}

func testHandshakeAndCall(t *testing.T, sse bool) {
	f := &fakeServer{sse: sse, sessionID: "sess-123"}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()

	c := New("search", srv.URL, "secret-token")
	c.HTTP = srv.Client() // local httptest is intentionally blocked in production.
	if err := c.Initialize(context.Background()); err != nil {
		t.Fatal(err)
	}
	if f.gotToken != "Bearer secret-token" {
		t.Fatalf("token header = %q", f.gotToken)
	}

	tools, err := c.ListTools(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "web_search" {
		t.Fatalf("tools = %+v", tools)
	}
	// Every request after initialize must carry the session id.
	for i, sid := range f.gotSession {
		if i > 0 && sid != "sess-123" {
			t.Fatalf("request %d: session id = %q", i, sid)
		}
	}

	text, err := c.CallTool(context.Background(), "web_search", json.RawMessage(`{"search_queries":["astana weather"]}`))
	if err != nil {
		t.Fatal(err)
	}
	if text != `{"results":["ok"]}` {
		t.Fatalf("text = %q", text)
	}
	if len(f.calls) != 1 || f.calls[0]["name"] != "web_search" {
		t.Fatalf("calls = %+v", f.calls)
	}

	if _, err := c.CallTool(context.Background(), "boom", nil); err == nil || !strings.Contains(err.Error(), "rate limited") {
		t.Fatalf("err = %v, want it to carry the tool's error text", err)
	}
}

func TestHandshakeAndCallJSON(t *testing.T) { testHandshakeAndCall(t, false) }
func TestHandshakeAndCallSSE(t *testing.T)  { testHandshakeAndCall(t, true) }

func TestCallToolArgumentsSerialization(t *testing.T) {
	f := &fakeServer{}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()
	c := New("test", srv.URL, "")
	c.HTTP = srv.Client()
	for _, tc := range []struct {
		name string
		args json.RawMessage
		want string
	}{
		{"nil", nil, `{}`},
		{"empty", json.RawMessage{}, `{}`},
		{"null", json.RawMessage(`null`), `{}`},
		{"padded null", json.RawMessage(" \n null \t"), `{}`},
		{"object", json.RawMessage(`{"query":"cake"}`), `{"query":"cake"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := c.CallTool(context.Background(), "web_search", tc.args); err != nil {
				t.Fatal(err)
			}
			got, err := json.Marshal(f.calls[len(f.calls)-1]["arguments"])
			if err != nil || string(got) != tc.want {
				t.Fatalf("arguments = %s, err = %v; want %s", got, err, tc.want)
			}
		})
	}
}

func TestConnectUnreachable(t *testing.T) {
	if _, _, err := Connect(context.Background(), "search", "http://127.0.0.1:1", ""); err == nil {
		t.Fatal("expected a connection error")
	}
}

func TestClientBlocksPrivateEndpoint(t *testing.T) {
	c := New("search", "https://100.64.0.1/mcp", "")
	if err := c.Initialize(context.Background()); err == nil || !strings.Contains(err.Error(), "private") {
		t.Fatalf("private endpoint error = %v", err)
	}
}

func TestConnectHelper(t *testing.T) {
	f := &fakeServer{sessionID: "s1"}
	srv := httptest.NewServer(f.handler(t))
	defer srv.Close()

	c := New("search", srv.URL, "")
	c.HTTP = srv.Client() // local httptest is intentionally blocked in production.
	_, tools, err := connect(context.Background(), c)
	if err != nil {
		t.Fatal(err)
	}
	if c == nil || len(tools) != 1 {
		t.Fatalf("tools = %+v", tools)
	}
}

func TestSSEDataNoBlankLineAtEOF(t *testing.T) {
	raw := []byte("event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"result\":{}}")
	data, err := sseData(raw)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != `{"jsonrpc":"2.0","id":1,"result":{}}` {
		t.Fatalf("data = %q", data)
	}
}

func TestSSEDataEmpty(t *testing.T) {
	if _, err := sseData([]byte("event: message\n\n")); err == nil {
		t.Fatal("expected an error for an event with no data")
	}
}
