package app

import (
	"context"
	"errors"
	"sync"
	"testing"
)

type fakeLiveCallStatus struct {
	mu      sync.Mutex
	sends   int
	edits   []string
	sendErr error
}

func (f *fakeLiveCallStatus) SendStatus(_ context.Context, _ int64, _ string) (int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sends++
	return 9, f.sendErr
}
func (f *fakeLiveCallStatus) EditStatus(_ context.Context, chatID, messageID int64, text string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if chatID != 42 || messageID != 9 {
		panic("wrong message")
	}
	f.edits = append(f.edits, text)
	return nil
}
func TestLiveCallProgressLifecycle(t *testing.T) {
	ctx := context.Background()
	f := &fakeLiveCallStatus{}
	p := newLiveCallProgress(f)
	if err := p.Start(ctx, "call", "owner", 42, "start"); err != nil {
		t.Fatal(err)
	}
	if err := p.Start(ctx, "call", "owner", 42, "again"); err == nil {
		t.Fatal("duplicate start accepted")
	}
	if err := p.Update(ctx, "call", "other", 1, "foreign"); err == nil {
		t.Fatal("foreign owner accepted")
	}
	if err := p.Update(ctx, "call", "owner", 2, "new"); err != nil {
		t.Fatal(err)
	}
	if err := p.Update(ctx, "call", "owner", 1, "old"); err != nil {
		t.Fatal(err)
	}
	if err := p.Finish(ctx, "call", "owner", 3, "done"); err != nil {
		t.Fatal(err)
	}
	if err := p.Update(ctx, "call", "owner", 4, "late"); err != nil {
		t.Fatal(err)
	}
	if f.sends != 1 || len(f.edits) != 2 || f.edits[0] != "new" || f.edits[1] != "done" {
		t.Fatalf("unexpected calls: %+v", f)
	}
}
func TestLiveCallProgressFailedSendIsNotRetried(t *testing.T) {
	f := &fakeLiveCallStatus{sendErr: errors.New("ambiguous")}
	p := newLiveCallProgress(f)
	ctx := context.Background()
	if p.Start(ctx, "call", "owner", 42, "start") == nil {
		t.Fatal("expected error")
	}
	if p.Start(ctx, "call", "owner", 42, "retry") == nil {
		t.Fatal("retry accepted")
	}
	if err := p.Update(ctx, "call", "owner", 1, "update"); err != nil {
		t.Fatal(err)
	}
	if f.sends != 1 || len(f.edits) != 0 {
		t.Fatal("unexpected retry")
	}
}
func TestLiveCallProgressConcurrentUpdates(t *testing.T) {
	f := &fakeLiveCallStatus{}
	p := newLiveCallProgress(f)
	ctx := context.Background()
	if err := p.Start(ctx, "call", "owner", 42, "start"); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := uint64(1); i <= 100; i++ {
		wg.Add(1)
		go func(seq uint64) { defer wg.Done(); _ = p.Update(ctx, "call", "owner", seq, "update") }(i)
	}
	wg.Wait()
	if p.entries["call"].sequence != 100 {
		t.Fatal("latest sequence lost")
	}
}

func TestLiveCallProgressFinalOverridesStaleSequence(t *testing.T) {
	f := &fakeLiveCallStatus{}
	p := newLiveCallProgress(f)
	ctx := context.Background()
	if err := p.Start(ctx, "call", "owner", 42, "start"); err != nil {
		t.Fatal(err)
	}
	if err := p.Update(ctx, "call", "owner", 5, "talking"); err != nil {
		t.Fatal(err)
	}
	if err := p.Finish(ctx, "call", "owner", 4, "done"); err != nil {
		t.Fatal(err)
	}
	if err := p.Update(ctx, "call", "owner", 6, "late"); err != nil {
		t.Fatal(err)
	}
	if len(f.edits) != 2 || f.edits[1] != "done" {
		t.Fatalf("edits=%v", f.edits)
	}
}
