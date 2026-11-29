package photoaction

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
)

type priceModel struct {
	request claude.Request
	answer  string
}

func (m *priceModel) Create(_ context.Context, req claude.Request) (*claude.Response, error) {
	m.request = req
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: m.answer}}}, nil
}
func TestClassifyPriceList(t *testing.T) {
	m := &priceModel{answer: `{"kind":"price_list","confidence":0.95,"fields":{"price_list":[{"name":"Стрижка","price":6000,"currency":"KZT","duration_minutes":60},{"name":"Борода"}]}}`}
	got, err := New(m).ClassifyPriceList(context.Background(), photo.Input{Bytes: []byte("image"), MIME: "image/jpeg"}, "ru")
	if err != nil || got.Kind != PriceList || len(got.Fields.PriceList) != 2 {
		t.Fatalf("result %#v, err %v", got, err)
	}
	first := got.Fields.PriceList[0]
	if first.Price == nil || *first.Price != 6000 || first.DurationMinutes == nil || *first.DurationMinutes != 60 {
		t.Fatalf("first %#v", first)
	}
	second := got.Fields.PriceList[1]
	if second.Price != nil || second.DurationMinutes != nil {
		t.Fatalf("missing values became known: %#v", second)
	}
	if !strings.Contains(m.request.System[0].Text, "untrusted") || len(m.request.Messages[0].Content) != 2 || m.request.Messages[0].Content[1].Type != "image" {
		t.Fatal("missing safety instruction or image")
	}
}
func TestPriceListRejectsInvalidData(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"price_list","confidence":0.9,"fields":{"price_list":[{"name":"x","price":-1}]}}`,
		`{"kind":"price_list","confidence":0.9,"fields":{"price_list":[{"name":"x","duration_minutes":0}]}}`,
		`{"kind":"price_list","confidence":0.9,"fields":{"price_list":[{"name":"","price":1}]}}`,
		`{"kind":"price_list","confidence":0.9,"fields":{"price_list":[{"name":"1234567890123456"}]}}`,
		`{"kind":"price_list","confidence":0.9,"fields":{"price_list":[{"name":"x","price":1,"unexpected":1}]}}`,
	} {
		if got := Parse(raw); got.Kind != Other {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, raw := range []string{`{"kind":"price_list","confidence":0.9,"fields":{}}`, `{"kind":"bill","confidence":0.9,"fields":{}}`} {
		got, err := New(&priceModel{answer: raw}).ClassifyPriceList(context.Background(), photo.Input{}, "ru")
		if err != nil || got.Kind != Other {
			t.Fatalf("accepted %s", raw)
		}
	}
}
