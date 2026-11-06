package router

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

type fake struct {
	name  string
	calls int
	resp  func(req claude.Request) (*claude.Response, error)
	tools [][]string
}

func (f *fake) Create(ctx context.Context, req claude.Request) (*claude.Response, error) {
	f.calls++
	var names []string
	for _, t := range req.Tools {
		names = append(names, t.Name)
	}
	f.tools = append(f.tools, names)
	return f.resp(req)
}

func text(s string) *claude.Response {
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: s}}}
}

func call(name, args string) *claude.Response {
	return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "x", Name: name, Input: json.RawMessage(args)}}}
}

func newRouter(local, cloud *fake) *Router {
	return &Router{Local: local, Cloud: cloud, Mode: ModeLocalFirst, Timeout: time.Second,
		MaxLocalStep: 3, MaxInput: 50, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

var req = claude.Request{
	Messages: []claude.Message{claude.UserText("привет")},
	Tools:    []claude.Tool{{Name: "get_weather", InputSchema: json.RawMessage(`{"type":"object"}`)}},
}

func TestLocalAnswersSimple(t *testing.T) {
	local := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("привет!"), nil }}
	cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("cloud"), nil }}
	ctx := claude.WithTurn(context.Background())
	resp, err := newRouter(local, cloud).Create(ctx, req)
	if err != nil || resp.Text() != "привет!" || cloud.calls != 0 {
		t.Fatalf("resp=%v err=%v cloud=%d", resp, err, cloud.calls)
	}
	// the local model is offered the escalate tool, the cloud model never is
	if got := strings.Join(local.tools[0], ","); got != "get_weather,escalate" {
		t.Fatalf("local tools = %s", got)
	}
	if turn := claude.TurnFrom(ctx); turn.Cloud || turn.Local != 1 {
		t.Fatalf("turn = %+v", turn)
	}
}

func TestEscalationIsStickyForTheTurn(t *testing.T) {
	local := &fake{resp: func(claude.Request) (*claude.Response, error) {
		return call("escalate", `{"reason":"сравнить 5 сеансов"}`), nil
	}}
	cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return call("get_weather", `{}`), nil }}
	r := newRouter(local, cloud)
	ctx := claude.WithTurn(context.Background())

	if resp, _ := r.Create(ctx, req); resp.Content[0].Name != "get_weather" || cloud.calls != 1 {
		t.Fatalf("first step must come from cloud: %+v", resp)
	}
	if strings.Contains(strings.Join(cloud.tools[0], ","), "escalate") {
		t.Fatal("cloud must not see the escalate tool")
	}
	r.Create(ctx, req) // second step of the same turn
	if local.calls != 1 || cloud.calls != 2 {
		t.Fatalf("after escalation the turn must stay in the cloud: local=%d cloud=%d", local.calls, cloud.calls)
	}
	if turn := claude.TurnFrom(ctx); !turn.Cloud || !strings.Contains(turn.Reason, "сравнить") {
		t.Fatalf("turn = %+v", turn)
	}
	// a new message starts on the local model again
	r.Create(claude.WithTurn(context.Background()), req)
	if local.calls != 2 {
		t.Fatal("new turn must try the local model first")
	}
}

func TestFallbacks(t *testing.T) {
	cases := map[string]func(claude.Request) (*claude.Response, error){
		"error":        func(claude.Request) (*claude.Response, error) { return nil, errors.New("connection refused") },
		"empty":        func(claude.Request) (*claude.Response, error) { return text("  "), nil },
		"unknown tool": func(claude.Request) (*claude.Response, error) { return call("book_flight", `{}`), nil },
		"broken args":  func(claude.Request) (*claude.Response, error) { return call("get_weather", `{city:`), nil },
	}
	for name, f := range cases {
		local := &fake{resp: f}
		cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("cloud"), nil }}
		resp, err := newRouter(local, cloud).Create(claude.WithTurn(context.Background()), req)
		if err != nil || resp.Text() != "cloud" {
			t.Errorf("%s: resp=%v err=%v", name, resp, err)
		}
	}
}

func TestTimeoutFallsBack(t *testing.T) {
	local := &fake{resp: nil}
	local.resp = func(claude.Request) (*claude.Response, error) {
		time.Sleep(50 * time.Millisecond)
		return nil, context.DeadlineExceeded
	}
	cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("cloud"), nil }}
	r := newRouter(local, cloud)
	r.Timeout = 10 * time.Millisecond
	if resp, _ := r.Create(claude.WithTurn(context.Background()), req); resp.Text() != "cloud" {
		t.Fatal("timeout must fall back to cloud")
	}
}

func TestPreRouting(t *testing.T) {
	local := &fake{resp: func(claude.Request) (*claude.Response, error) { return call("get_weather", `{}`), nil }}
	cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("cloud"), nil }}
	r := newRouter(local, cloud)

	long := claude.Request{Messages: []claude.Message{claude.UserText(strings.Repeat("очень длинное ", 10))}, Tools: req.Tools}
	r.Create(claude.WithTurn(context.Background()), long)
	if local.calls != 0 || cloud.calls != 1 {
		t.Fatal("long message must go straight to the cloud")
	}

	ctx := claude.WithTurn(context.Background())
	for range 4 { // MaxLocalStep = 3
		r.Create(ctx, req)
	}
	if local.calls != 3 || cloud.calls != 2 {
		t.Fatalf("after 3 local steps the turn must escalate: local=%d cloud=%d", local.calls, cloud.calls)
	}
}

func TestModes(t *testing.T) {
	local := &fake{resp: func(claude.Request) (*claude.Response, error) { return nil, errors.New("down") }}
	cloud := &fake{resp: func(claude.Request) (*claude.Response, error) { return text("cloud"), nil }}
	r := newRouter(local, cloud)
	r.Mode = ModeLocal
	if _, err := r.Create(context.Background(), req); err == nil || cloud.calls != 0 {
		t.Fatal("local mode must never use the cloud")
	}
	r.Mode = ModeCloud
	if resp, _ := r.Create(context.Background(), req); resp.Text() != "cloud" || local.calls != 1 {
		t.Fatal("cloud mode must skip the local model")
	}
}
