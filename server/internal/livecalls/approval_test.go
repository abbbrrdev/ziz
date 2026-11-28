package livecalls

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/pending"
)

func TestApprovalScopedAndSingleUse(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	if err = a.Open("call1", "alice"); err != nil {
		t.Fatal(err)
	}
	p, _, ch, err := a.Offer("call1", "alice", json.RawMessage(`{"time":"20:30"}`), "Время 20:30?")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Resolve("call1", "bob", p.ID, true); err == nil {
		t.Fatal("wrong owner accepted")
	}
	if err = a.Resolve("call2", "alice", p.ID, true); err == nil {
		t.Fatal("wrong call accepted")
	}
	if err = a.Resolve("call1", "alice", p.ID, true); err != nil {
		t.Fatal(err)
	}
	d := <-ch
	if !d.Approved || string(d.Args) != `{"time":"20:30"}` {
		t.Fatalf("decision=%+v", d)
	}
	if err = a.Resolve("call1", "alice", p.ID, true); err == nil {
		t.Fatal("replay accepted")
	}
}
func TestApprovalCloseAndTimeout(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	now := time.Now()
	a.now = func() time.Time { return now }
	if err = a.Open("call1", "alice"); err != nil {
		t.Fatal(err)
	}
	p, _, ch, err := a.Offer("call1", "alice", json.RawMessage(`{"time":"20:30"}`), "Время 20:30?")
	if err != nil {
		t.Fatal(err)
	}
	now = p.ExpiresAt
	if err = a.Resolve("call1", "alice", p.ID, true); err == nil {
		t.Fatal("expired answer accepted")
	}
	if err = a.Close("call1", "alice"); err != nil {
		t.Fatal(err)
	}
	if _, open := <-ch; open {
		t.Fatal("decision channel remains open")
	}
	if err = a.Resolve("call1", "alice", p.ID, true); err == nil {
		t.Fatal("answer after hangup accepted")
	}
}

func TestApprovalWaitCancellationRejectsLateReply(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	if err = a.Open("call", "owner"); err != nil {
		t.Fatal(err)
	}
	p, _, ch, err := a.Offer("call", "owner", json.RawMessage(`{"time":"20:30"}`), "Изменить время?")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := a.Wait(ctx, "call", "owner", ch); ok {
		t.Fatal("cancelled call granted")
	}
	if err = a.Resolve("call", "owner", p.ID, true); err == nil {
		t.Fatal("late answer accepted")
	}
}

func TestApprovalNeverPersistsCardNumber(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	if err = a.Open("call", "owner"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = a.Offer("call", "owner", json.RawMessage(`{"card":"4111 1111 1111 1111"}`), "Депозит"); err == nil {
		t.Fatal("card number accepted")
	}
}

func TestDecisionBeforeWaitIsNotLost(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	if err = a.Open("call", "owner"); err != nil {
		t.Fatal(err)
	}
	p, _, ch, err := a.Offer("call", "owner", json.RawMessage(`{"time":"20:30"}`), "Время 20:30?")
	if err != nil {
		t.Fatal(err)
	}
	if err = a.Resolve("call", "owner", p.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = a.Offer("call", "owner", json.RawMessage(`{}`), "Следующее?"); err == nil {
		t.Fatal("replaced undelivered decision")
	}
	d, ok := a.Wait(context.Background(), "call", "owner", ch)
	if !ok || !d.Approved {
		t.Fatalf("lost decision: %+v %v", d, ok)
	}
}

func TestWaitTimesOutAndBurnsPendingAction(t *testing.T) {
	store, err := pending.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a := NewApprovals(store)
	if err = a.Open("call", "owner"); err != nil {
		t.Fatal(err)
	}
	p, _, ch, err := a.Offer("call", "owner", json.RawMessage(`{"time":"20:30"}`), "Изменить время?")
	if err != nil {
		t.Fatal(err)
	}
	a.now = func() time.Time { return p.ExpiresAt.Add(-time.Millisecond) }
	if _, ok := a.Wait(context.Background(), "call", "owner", ch); ok {
		t.Fatal("timeout granted")
	}
	if _, err = store.Resolve(p.ID, "owner", true); err == nil {
		t.Fatal("timed-out action still approved")
	}
}
