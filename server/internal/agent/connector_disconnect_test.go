package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestDisconnectConnectorCallsRevokerAndReportsFailure(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	s := testConnectorStore(t)
	a.SetConnectors(s, nil)
	call := claude.Block{Type: "tool_use", ID: "disconnect", Name: "disconnect_connector", Input: json.RawMessage(`{"name":"github"}`)}
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); !got.IsError {
		t.Fatal("disconnect succeeded without revoker")
	}
	requests := 0
	providerErr := errors.New("provider failed")
	a.SetConnectorDisconnect(func(_ context.Context, owner, name string) error {
		requests++
		if owner != "tg:1" || name != "github" {
			t.Error("wrong owner or service")
		}
		return providerErr
	})
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); !got.IsError {
		t.Fatal("provider failure was hidden")
	}
	if requests != 1 {
		t.Fatal("revoker not called")
	}
	if _, err := s.Get("tg:1", "github"); err != nil {
		t.Fatal("credential erased after failure")
	}
	a.SetConnectorDisconnect(func(_ context.Context, owner, name string) error { return s.Remove(owner, name) })
	if got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, call); got.IsError {
		t.Fatalf("disconnect failed: %+v", got)
	}
}
