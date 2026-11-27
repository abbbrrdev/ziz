package agent

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/memory"
)

type blockingMemoryEmbedder struct {
	started chan struct{}
	release chan struct{}
}

func (e blockingMemoryEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	select {
	case e.started <- struct{}{}:
	default:
	}
	select {
	case <-e.release:
		out := make([][]float32, len(texts))
		for i := range out {
			out[i] = []float32{1, 0}
		}
		return out, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

func TestPersonalMemoryIndexingDoesNotDelayReply(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{
		StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "Готово."}},
	}}}
	a, _ := newTestAgent(t, llm)
	embedder := blockingMemoryEmbedder{started: make(chan struct{}, 1), release: make(chan struct{})}
	defer func() {
		select {
		case <-embedder.release:
		default:
			close(embedder.release)
		}
	}()
	m, err := memory.Open(t.TempDir(), agentMemoryTestKey, 365, embedder)
	if err != nil {
		t.Fatal(err)
	}
	a.SetMemory(m)
	t.Cleanup(a.memoryIndexWG.Wait)
	done := make(chan error, 1)
	go func() {
		_, err := a.Handle(context.Background(), "tg:1", "Запомни подарок маме")
		done <- err
	}()
	select {
	case <-embedder.started:
	case <-time.After(time.Second):
		t.Fatal("background embedding did not start")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(250 * time.Millisecond):
		t.Fatal("reply waited for the blocked memory embedder")
	}
	close(embedder.release)
	waitForMemory(t, m, "tg:1", "подарок")
}
