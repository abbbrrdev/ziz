package helpers

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/jpeg"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func jpegImage(t *testing.T, w, h int) []byte {
	t.Helper()
	im := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			im.Set(x, y, color.RGBA{R: 200, G: uint8(x), B: uint8(y), A: 255})
		}
	}
	var b bytes.Buffer
	if err := jpeg.Encode(&b, im, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

type scriptedLLM struct {
	resps []*claude.Response
	reqs  []claude.Request
}

func (s *scriptedLLM) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	s.reqs = append(s.reqs, r)
	resp := s.resps[0]
	s.resps = s.resps[1:]
	return resp, nil
}

func TestMealClassifierEstimateUsesOneImageRequest(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn",
		Content: []claude.Block{{Type: "text", Text: `{"is_food":true,"note":"Тарелка с курицей и овощами — выглядит сбалансированно"}`}}}}}
	got, err := NewMealClassifier(llm).Estimate(context.Background(), jpegImage(t, 800, 600), "image/jpeg", "обед")
	if err != nil {
		t.Fatal(err)
	}
	if !got.IsFood || got.Note == "" || len(llm.reqs) != 1 {
		t.Fatalf("result=%+v requests=%d", got, len(llm.reqs))
	}
	blocks := llm.reqs[0].Messages[0].Content
	if len(blocks) != 2 || blocks[1].Type != "image" || blocks[1].Source == nil || blocks[1].Source.Data == "" {
		t.Fatalf("image blocks=%+v", blocks)
	}
}

func TestMealClassifierNotConfidentlyFoodReturnsNoError(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: `{"is_food":false}`}}}}}
	got, err := NewMealClassifier(llm).Estimate(context.Background(), jpegImage(t, 400, 300), "image/jpeg", "где купить такую футболку")
	if err != nil {
		t.Fatalf("not-food is not an error: %v", err)
	}
	if got.IsFood || got.Note != "" {
		t.Fatalf("expected empty non-food result, got %+v", got)
	}
}

func TestMealClassifierRejectsInvalidImage(t *testing.T) {
	llm := &scriptedLLM{}
	if _, err := NewMealClassifier(llm).Estimate(context.Background(), []byte("not an image"), "image/jpeg", ""); err == nil {
		t.Fatal("expected an error for an undecodable image")
	}
}

func TestMealClassifierRejectsEmptyNote(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: `{"is_food":true,"note":""}`}}}}}
	if _, err := NewMealClassifier(llm).Estimate(context.Background(), jpegImage(t, 400, 300), "image/jpeg", ""); err == nil {
		t.Fatal("expected an error for an empty note")
	}
}

func TestMealClassifierRejectsBadJSON(t *testing.T) {
	llm := &scriptedLLM{resps: []*claude.Response{{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: "not json"}}}}}
	if _, err := NewMealClassifier(llm).Estimate(context.Background(), jpegImage(t, 400, 300), "image/jpeg", ""); err == nil {
		t.Fatal("expected an error for a non-JSON response")
	}
}

func TestMealClassifierNilLLM(t *testing.T) {
	var c *MealClassifier
	if _, err := c.Estimate(context.Background(), jpegImage(t, 400, 300), "image/jpeg", ""); err == nil {
		t.Fatal("expected an error with no model configured")
	}
}
