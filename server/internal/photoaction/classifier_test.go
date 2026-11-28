package photoaction

import (
	"context"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/photo"
	"testing"
)

func TestParse(t *testing.T) {
	cases := []struct {
		in   string
		want Kind
	}{
		{`{"kind":"event","confidence":0.9,"fields":{"title":"Концерт"}}`, Event},
		{`garbage`, Other}, {`{"kind":"event","kind":"bill","confidence":0.9,"fields":{}}`, Other}, {`{"kind":"event","confidence":0.9,"fields":{}} trailing`, Other},
		{`{"kind":"event","confidence":2,"fields":{}}`, Other},
		{`{"kind":"event","fields":{}}`, Other}, {`{"kind":"event","confidence":0.5,"fields":null}`, Other},
		{`{"kind":"event","confidence":0.5,"fields":{"unknown":true}}`, Other},
		{`{"kind":"invented","confidence":0.5,"fields":{}}`, Other},
	}
	for _, tc := range cases {
		if got := Parse(tc.in); got.Kind != tc.want {
			t.Errorf("Parse(%q)=%q, want %q", tc.in, got.Kind, tc.want)
		}
	}
}

func TestParseRejectsSensitiveAndNullConfidence(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"fine","confidence":0.9,"fields":{"payee":"1234567890123456"}}`,
		`{"kind":"event","confidence":null,"fields":{}}`,
	} {
		if got := Parse(raw); got.Kind != Other {
			t.Fatalf("expected safe fallback, got %q", got.Kind)
		}
	}
}

type recordingModel struct{ requests []claude.Request }

func (m *recordingModel) Create(_ context.Context, r claude.Request) (*claude.Response, error) {
	m.requests = append(m.requests, r)
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: `{"kind":"bill","confidence":0.9,"fields":{"total":100}}`}}}, nil
}
func TestClassifierMakesOneVisionCall(t *testing.T) {
	model := &recordingModel{}
	got, err := New(model).Classify(context.Background(), photo.Input{Bytes: []byte("image"), MIME: "image/jpeg"}, "en")
	if err != nil || got.Kind != Bill || len(model.requests) != 1 {
		t.Fatalf("got=%v calls=%d err=%v", got.Kind, len(model.requests), err)
	}
	blocks := model.requests[0].Messages[0].Content
	if len(blocks) != 2 || blocks[1].Type != "image" {
		t.Fatalf("image missing: %+v", blocks)
	}
}
