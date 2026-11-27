package heroes

import (
	"bytes"
	"context"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

type fakeModel struct {
	response *claude.Response
	requests []claude.Request
}

func (f *fakeModel) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	f.requests = append(f.requests, r)
	return f.response, nil
}
func TestEngineIsolationAndSafety(t *testing.T) {
	s, err := OpenStore(t.TempDir(), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create("alice", Hero{Name: "hero", Visibility: "all", WritesFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	m := &fakeModel{response: &claude.Response{Content: []claude.Block{{Type: "text", Text: "hello"}}}}
	e := NewEngine(s, m)
	if _, err = e.Chat(context.Background(), "bob", h.ID, "hidden"); err != ErrNotFound {
		t.Fatal(err)
	}
	if len(m.requests) != 0 {
		t.Fatal("model called before access check")
	}
	if err = s.SetPublication("alice", h.ID, "approved", h.Revision); err != nil {
		t.Fatal(err)
	}
	if _, err = e.Chat(context.Background(), "bob", h.ID, "не пиши мне первым"); err != nil {
		t.Fatal(err)
	}
	if len(m.requests[0].Tools) != 0 {
		t.Fatal("tools exposed")
	}
	history, err := s.History("bob", h.ID)
	if err != nil || len(history) != 2 {
		t.Fatal(history, err)
	}
	if got := s.Candidates(); len(got) != 0 {
		t.Fatal("opt out ignored")
	}
	m.response = &claude.Response{Content: []claude.Block{{Type: "tool_use"}}}
	if _, err = e.Chat(context.Background(), "bob", h.ID, "next"); err == nil {
		t.Fatal("tool call accepted")
	}
	if ok, err := e.CheckPublication(context.Background(), h); ok || err == nil {
		t.Fatal(ok, err)
	}
	m.response = &claude.Response{Content: []claude.Block{{Type: "text", Text: "ALLOW"}}}
	if ok, err := e.CheckPublication(context.Background(), h); !ok || err != nil {
		t.Fatal(ok, err)
	}
}
