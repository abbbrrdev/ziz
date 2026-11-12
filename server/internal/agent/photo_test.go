package agent

import (
	"context"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
)

func TestPhotoClassifierUsesOneImageRequest(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: `{"kind":"receipt","confidence":0.9,"extracted":{"summary":"Кафе","total":3200,"currency":"KZT","items":[{"name":"чай","price":1200}]}}`}}}}}
	got, err := NewPhotoClassifier(llm).Classify(context.Background(), photo.Input{Bytes: []byte("jpeg"), MIME: "image/jpeg", Caption: "обед"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Kind != photo.Receipt || len(llm.reqs) != 1 {
		t.Fatalf("result=%+v requests=%d", got, len(llm.reqs))
	}
	blocks := llm.reqs[0].Messages[0].Content
	if len(blocks) != 2 || blocks[1].Type != "image" || blocks[1].Source == nil || blocks[1].Source.Data == "" {
		t.Fatalf("image blocks=%+v", blocks)
	}
}
