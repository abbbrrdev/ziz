package connector

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestOAuthStartAtomicAndExpiry(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	o := NewOAuth(nil, func(path string) string { return "https://ziz.example" + path })
	o.now = func() time.Time { return now }
	raw, err := o.StartPreconfigured(context.Background(), "tg:1", "github", "https://1.1.1.1/mcp", "id", "secret")
	if err != nil {
		t.Fatal(err)
	}
	state := raw[strings.LastIndex(raw, "/")+1:]
	for i := 0; i < 2; i++ {
		if _, _, _, _, ok := o.StartAuthorization(state); !ok {
			t.Fatal("preview consumed state")
		}
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, _, ok := o.BeginAuthorization(state); ok {
				wins.Add(1)
			}
		}()
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatalf("successful starts: %d", wins.Load())
	}
	if _, _, _, _, ok := o.StartAuthorization(state); ok {
		t.Fatal("spent start resolved")
	}
	now = now.Add(10 * time.Minute)
	if _, _, ok := o.BeginAuthorization(state); ok {
		t.Fatal("expired start accepted")
	}
}
