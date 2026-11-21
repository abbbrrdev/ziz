package agent

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

type fakePlatonus struct {
	connectCalls                     int
	lastURL, lastEmail, lastPassword string
	connectErr                       error
	statusSummary                    string
	statusOK                         bool
	disconnectOK                     bool
	disconnectErr                    error
}

func (f *fakePlatonus) Connect(_ context.Context, _, url, email, password string) (string, error) {
	f.connectCalls++
	f.lastURL, f.lastEmail, f.lastPassword = url, email, password
	if f.connectErr != nil {
		return "", f.connectErr
	}
	return "Platonus подключён.", nil
}

func (f *fakePlatonus) Status(string) (string, bool) { return f.statusSummary, f.statusOK }

func (f *fakePlatonus) Disconnect(string) (bool, error) { return f.disconnectOK, f.disconnectErr }

func TestPlatonusConnectDelegatesCredentials(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakePlatonus{}
	a.SetPlatonus(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "platonus_connect", Input: json.RawMessage(`{
		"url":"https://sdu.platonus.kz/login","email":"a@sdu.kz","password":"secret"
	}`)})
	if result.IsError {
		t.Fatalf("platonus_connect = %+v", result)
	}
	if fake.connectCalls != 1 || fake.lastEmail != "a@sdu.kz" || fake.lastPassword != "secret" {
		t.Fatalf("Connect got email=%q password=%q calls=%d", fake.lastEmail, fake.lastPassword, fake.connectCalls)
	}
}

func TestPlatonusToolsRejectedInGroup(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetPlatonus(&fakePlatonus{})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1", group: &group.Message{}}, claude.Block{Type: "tool_use", ID: "x", Name: "platonus_status", Input: json.RawMessage(`{}`)})
	if !result.IsError {
		t.Fatal("platonus_status must be rejected in a group chat")
	}
}

func TestPlatonusStatusReportsNotConnected(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.SetPlatonus(&fakePlatonus{statusOK: false})

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "platonus_status", Input: json.RawMessage(`{}`)})
	if result.IsError {
		t.Fatalf("platonus_status = %+v", result)
	}
}

func TestPlatonusDisconnect(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	fake := &fakePlatonus{disconnectOK: true}
	a.SetPlatonus(fake)

	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "platonus_disconnect", Input: json.RawMessage(`{}`)})
	if result.IsError {
		t.Fatalf("platonus_disconnect = %+v", result)
	}
}

func TestPlatonusToolsErrorWithoutSetPlatonus(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	// platonusToolsRegistered must still be false, so the tool isn't even
	// known yet — runTool should report it as unknown, not call a nil a.platonus.
	result := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "x", Name: "platonus_status", Input: json.RawMessage(`{}`)})
	if !result.IsError {
		t.Fatal("platonus_status must error when Platonus was never configured")
	}
}
