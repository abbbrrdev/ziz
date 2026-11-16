package agent

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/rauan/ziz/internal/research"
)

type fakeResearchActions struct {
	owner string
	req   research.Request
	err   error
}

func (f *fakeResearchActions) Start(_ context.Context, owner string, req research.Request) error {
	f.owner, f.req = owner, req
	return f.err
}

func TestResearchStartForwardsRequestAndReturnsOK(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	fake := &fakeResearchActions{}
	a.SetResearchActions(fake)
	in := json.RawMessage(`{"topic":"рынок кофеен в Астане","details":"цены и конкуренты"}`)
	out, err := a.toolIndex["research_start"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in)
	if err != nil {
		t.Fatal(err)
	}
	if fake.owner != "tg:1" || fake.req.Topic != "рынок кофеен в Астане" || fake.req.Details != "цены и конкуренты" {
		t.Fatalf("request = %#v", fake.req)
	}
	m, ok := out.(map[string]any)
	if !ok || m["started"] != true {
		t.Fatalf("out = %#v", out)
	}
}

func TestResearchStartForwardsError(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	a.SetResearchActions(&fakeResearchActions{err: errors.New("уже идёт другое исследование")})
	in := json.RawMessage(`{"topic":"x"}`)
	if _, err := a.toolIndex["research_start"].run(context.Background(), a, toolCtx{handle: "tg:1"}, in); err == nil {
		t.Fatal("expected the manager's error to be forwarded")
	}
}

// Review-style guard, same as docs/sites: without SetResearchActions the
// tool must not exist at all, not just fail at run-time.
func TestResearchToolAbsentWithoutResearchActions(t *testing.T) {
	a, _ := newTestAgent(t, nil)
	if _, ok := a.toolIndex["research_start"]; ok {
		t.Fatal("research_start present without SetResearchActions")
	}
}
