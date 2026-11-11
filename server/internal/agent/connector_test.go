package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/connector"
	"github.com/rauan/ziz/internal/crypt"
	"github.com/rauan/ziz/internal/mcp"
)

type fakeConnectorClient struct {
	calls []connectorToolCall
}

type connectorToolCall struct {
	name string
	args json.RawMessage
}

func (f *fakeConnectorClient) CallTool(_ context.Context, name string, args json.RawMessage) (string, error) {
	f.calls = append(f.calls, connectorToolCall{name: name, args: append(json.RawMessage(nil), args...)})
	return "done", nil
}

func testConnectorStore(t *testing.T) *connector.Store {
	t.Helper()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{1}, 32)
	token, err := crypt.Encrypt(key, []byte("test-token"))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := json.Marshal([]connector.Connector{{
		Owner: "tg:1", Name: "github", URL: "https://mcp.example.invalid", Auth: "bearer", Token: token,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "connectors.json"), rows, 0600); err != nil {
		t.Fatal(err)
	}
	s, err := connector.Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	return s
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
