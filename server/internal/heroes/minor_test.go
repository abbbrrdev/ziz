package heroes

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
)

func TestMinorDetection(t *testing.T) {
	for _, tc := range []struct {
		text string
		want bool
	}{{"Мне 16 лет", true}, {"Мне 17", true}, {"I'm 14 years old", true}, {"I am 12", true}, {"Мен 15 жастамын", true}, {"Менің жасым 13", true}, {"Мне 18 лет", false}, {"I am 25", false}, {"Мен 19 жастамын", false}} {
		if got := declaresMinor(tc.text); got != tc.want {
			t.Errorf("%q: %v", tc.text, got)
		}
	}
}
func TestMinorSafetySurvivesHistoryAndRestart(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{4}, 32)
	s, err := OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create("owner", Hero{Name: "Hero", Visibility: "me"})
	if err != nil {
		t.Fatal(err)
	}
	m := &fakeModel{response: &claude.Response{Content: []claude.Block{{Type: "text", Text: "hello"}}}}
	e := NewEngine(s, m)
	if _, err = e.Chat(context.Background(), "owner", h.ID, "Мне 16 лет"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 35; i++ {
		if err = s.AppendMessage("owner", h.ID, Message{Role: "user", Text: "обычная реплика"}); err != nil {
			t.Fatal(err)
		}
	}
	s, err = OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	e = NewEngine(s, m)
	if _, err = e.Chat(context.Background(), "owner", h.ID, "Мне 25 лет"); err != nil {
		t.Fatal(err)
	}
	req := m.requests[len(m.requests)-1]
	found := false
	for _, b := range req.System {
		if strings.Contains(b.Text, "under 18") {
			found = true
		}
	}
	if !found {
		t.Fatal("minor safety missing")
	}
	for _, msg := range req.Messages {
		for _, b := range msg.Content {
			if b.Text == "Мне 16 лет" {
				t.Fatal("test did not trim old message")
			}
		}
	}
	adult, err := s.Create("owner", Hero{Name: "adult", Visibility: "me"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = e.Chat(context.Background(), "owner", adult.ID, "Мне 18 лет"); err != nil {
		t.Fatal(err)
	}
	req = m.requests[len(m.requests)-1]
	for _, b := range req.System {
		if strings.Contains(b.Text, "under 18") {
			t.Fatal("adult incorrectly marked")
		}
	}
}
