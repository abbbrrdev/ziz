package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/mcp"
)

type fakeConnectorClient struct {
	calls []connectorToolCall
	err   error
}

type connectorToolCall struct {
	name string
	args json.RawMessage
}

func (f *fakeConnectorClient) CallTool(_ context.Context, name string, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, connectorToolCall{name: name, args: append(json.RawMessage(nil), args...)})
	if f.err != nil {
		err := f.err
		f.err = nil
		return "", err
	}
	return "done", nil
}

func testConnectorStore(t *testing.T, rows ...connector.Connector) *connector.Store {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{1}, 32)
	if len(rows) == 0 {
		rows = []connector.Connector{{Owner: "tg:1", Name: "github", URL: "https://mcp.example.invalid", Auth: "bearer", Token: "test-token"}}
	}
	for i := range rows {
		for _, token := range []*string{&rows[i].Token, &rows[i].RefreshToken} {
			if *token == "" {
				continue
			}
			encrypted, err := crypt.Encrypt(key, []byte(*token))
			if err != nil {
				t.Fatal(err)
			}
			*token = encrypted
		}
	}
	b, err := json.Marshal(rows)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "connectors.json"), b, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := connector.Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestConnectorRefreshesAfterUnauthorizedResponse(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetConnectors(testConnectorStore(t, connector.Connector{
		Owner: "tg:1", Name: "github", URL: "https://mcp.example.invalid", Auth: "oauth", Token: "old", RefreshToken: "refresh",
	}), nil)
	client := &fakeConnectorClient{}
	var opened []string
	a.connectorOpen = func(_ context.Context, x connector.Connector) (connectorClient, []mcp.Tool, error) {
		opened = append(opened, x.Token)
		if x.Token == "old" {
			return nil, nil, errors.New("initialize: HTTP 401")
		}
		return client, []mcp.Tool{{Name: "list_issues"}}, nil
	}
	var refreshes []bool
	a.SetConnectorRefresh(func(_ context.Context, x connector.Connector, force bool) (connector.Connector, error) {
		refreshes = append(refreshes, force)
		if force {
			x.Token = "new"
		}
		return x, nil
	})
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, connectorCall("list_issues", `{}`))
	if got.IsError || len(client.calls) != 1 || fmt.Sprint(opened) != "[old new]" || fmt.Sprint(refreshes) != "[false true]" {
		t.Fatalf("refresh/retry = %+v; opened=%v refreshes=%v calls=%v", got, opened, refreshes, client.calls)
	}
}

func TestConnectorRefreshesAfterUnauthorizedToolCall(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetConnectors(testConnectorStore(t, connector.Connector{
		Owner: "tg:1", Name: "github", URL: "https://mcp.example.invalid", Auth: "oauth", Token: "old", RefreshToken: "refresh",
	}), nil)
	client := &fakeConnectorClient{err: errors.New("tools/call list_issues: HTTP 401")}
	var opened []string
	a.connectorOpen = func(_ context.Context, x connector.Connector) (connectorClient, []mcp.Tool, error) {
		opened = append(opened, x.Token)
		return client, []mcp.Tool{{Name: "list_issues"}}, nil
	}
	var refreshes []bool
	a.SetConnectorRefresh(func(_ context.Context, x connector.Connector, force bool) (connector.Connector, error) {
		refreshes = append(refreshes, force)
		if force {
			x.Token = "new"
		}
		return x, nil
	})
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, connectorCall("list_issues", `{}`))
	if got.IsError || len(client.calls) != 2 || fmt.Sprint(opened) != "[old new]" || fmt.Sprint(refreshes) != "[false true]" {
		t.Fatalf("refresh/retry call = %+v; opened=%v refreshes=%v calls=%v", got, opened, refreshes, client.calls)
	}
}

func TestConnectorSessionIsCachedForTenMinutes(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetConnectors(testConnectorStore(t), nil)
	now := a.now()
	a.now = func() time.Time { return now }
	client := &fakeConnectorClient{}
	opens := 0
	a.connectorOpen = func(context.Context, connector.Connector) (connectorClient, []mcp.Tool, error) {
		opens++
		return client, []mcp.Tool{{Name: "list_issues"}}, nil
	}
	call := connectorCall("list_issues", `{}`)
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); got.IsError {
		t.Fatal(got)
	}
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); got.IsError {
		t.Fatal(got)
	}
	if opens != 1 || len(client.calls) != 2 {
		t.Fatalf("within TTL: opens=%d calls=%d", opens, len(client.calls))
	}
	now = now.Add(connectorCacheTTL + time.Second)
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); got.IsError {
		t.Fatal(got)
	}
	if opens != 2 || len(client.calls) != 3 {
		t.Fatalf("after TTL: opens=%d calls=%d", opens, len(client.calls))
	}
}

func connectorCall(tool, args string) claude.Block {
	return claude.Block{Type: "tool_use", ID: "connector", Name: "use_connector", Input: json.RawMessage(`{"connector":"github","tool":"` + tool + `","arguments":` + args + `}`)}
}

func TestConnectorActionRequiresStoredExactConfirmation(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetConnectors(testConnectorStore(t), nil)
	client := &fakeConnectorClient{}
	a.connectorOpen = func(context.Context, connector.Connector) (connectorClient, []mcp.Tool, error) {
		return client, []mcp.Tool{{Name: "create_issue"}}, nil
	}

	for _, text := range []string{"когда будет?", "надо бы", "создай issue"} {
		got := a.runTool(context.Background(), toolCtx{handle: "tg:1", userText: text}, connectorCall("create_issue", `{"title":"A"}`))
		if got.IsError || !bytes.Contains([]byte(got.Content), []byte(`"confirmation_required":true`)) {
			t.Fatalf("%q: %v", text, got)
		}
		if len(client.calls) != 0 {
			t.Fatalf("%q executed an unconfirmed action: %+v", text, client.calls)
		}
	}

	// A yes for another action cannot consume the stored confirmation.
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1", userText: "да"}, connectorCall("create_issue", `{"title":"B"}`))
	if got.IsError || len(client.calls) != 0 {
		t.Fatalf("different action was executed: %+v; calls=%+v", got, client.calls)
	}
	// It has now been replaced with B, so A still cannot run.
	got = a.runTool(context.Background(), toolCtx{handle: "tg:1", userText: "да"}, connectorCall("create_issue", `{"title":"A"}`))
	if got.IsError || len(client.calls) != 0 {
		t.Fatalf("stale action was executed: %+v; calls=%+v", got, client.calls)
	}
	// Only an identical action in the following explicitly consenting message runs.
	got = a.runTool(context.Background(), toolCtx{handle: "tg:1", userText: "да, создавай"}, connectorCall("create_issue", `{"title":"A"}`))
	if got.IsError || len(client.calls) != 1 || string(client.calls[0].args) != `{"title":"A"}` {
		t.Fatalf("confirmed action: %+v; calls=%+v", got, client.calls)
	}
}

func TestConnectorReadOnlyRules(t *testing.T) {
	if !connectorToolReadOnly(mcp.Tool{Name: "list_issues"}) {
		t.Fatal("safe conventional read tool was blocked")
	}
	if connectorToolReadOnly(mcp.Tool{Name: "create_issue"}) || connectorToolReadOnly(mcp.Tool{Name: "list_issues", Annotations: &mcp.ToolAnnotations{}}) {
		t.Fatal("unannotated or explicitly non-read-only tool was allowed")
	}
	if !connectorToolReadOnly(mcp.Tool{Name: "anything", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true}}) {
		t.Fatal("server read-only annotation was ignored")
	}
}

func TestAutomationCannotRunConnectorWrite(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetConnectors(testConnectorStore(t), nil)
	client := &fakeConnectorClient{}
	a.connectorOpen = func(context.Context, connector.Connector) (connectorClient, []mcp.Tool, error) {
		return client, []mcp.Tool{{Name: "create_issue"}}, nil
	}
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1", automation: true}, connectorCall("create_issue", `{"title":"A"}`))
	if !got.IsError || len(client.calls) != 0 {
		t.Fatalf("automation ran connector write: %+v; calls=%+v", got, client.calls)
	}
}
