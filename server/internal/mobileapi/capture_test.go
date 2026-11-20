package mobileapi

import (
	"context"
	"testing"
	"time"
)

func TestCaptureContext(t *testing.T) {
	if _, ok := CaptureFrom(context.Background()); ok {
		t.Fatal("found a capture in a plain context")
	}
	c := NewCapture("tg:1")
	ctx := WithCapture(context.Background(), c)
	got, ok := CaptureFrom(ctx)
	if !ok || got != c {
		t.Fatalf("got=%v ok=%v", got, ok)
	}
}

func idSeq() func() string {
	n := 0
	return func() string { n++; return "m" + string(rune('0'+n)) }
}

func TestCaptureTranslatesEachKind(t *testing.T) {
	c := NewCapture("tg:1")
	c.AddText("Готово: поставил напоминаний — 2.")
	c.AddOptions("Какой зал?", []OptionItem{{Title: "Зал А"}, {Title: "Зал Б"}})
	c.AddOptions("Билет", []OptionItem{{Title: "Kino Park, 19:00", URL: "https://kino.kz/tickets/42"}})
	c.AddImage("https://ziz.example.kz/v1/mobile/files/abc", "Вот стикер")
	c.AddDocument("https://ziz.example.kz/v1/mobile/files/doc1", "invoice.docx")

	msgs := c.Messages("ziz", Author{ID: "ziz", Name: "Ziz", IsAI: true}, idSeq(), time.Now())
	if len(msgs) != 5 {
		t.Fatalf("len(msgs) = %d, want 5", len(msgs))
	}
	if msgs[0].Type != "text" {
		t.Fatalf("msgs[0] = %#v", msgs[0])
	}
	if msgs[1].Type != "choices" || len(msgs[1].Options) != 2 {
		t.Fatalf("msgs[1] = %#v", msgs[1])
	}
	if msgs[2].Type != "link" || msgs[2].URL == "" || msgs[2].Cover == nil {
		t.Fatalf("msgs[2] = %#v", msgs[2])
	}
	if msgs[3].Type != "image" || msgs[3].URI == "" {
		t.Fatalf("msgs[3] = %#v", msgs[3])
	}
	if msgs[4].Type != "link" || msgs[4].Title != "invoice.docx" {
		t.Fatalf("msgs[4] = %#v", msgs[4])
	}
	for i, m := range msgs {
		if m.ID == "" || m.ChatID != "ziz" || m.CreatedAt == "" {
			t.Fatalf("msgs[%d] missing envelope fields: %#v", i, m)
		}
	}
}

func TestCapturePlainTextForJournal(t *testing.T) {
	c := NewCapture("tg:1")
	c.AddText("Привет")
	c.AddOptions("Выбери", []OptionItem{{Title: "A"}, {Title: "B"}})
	lines := c.PlainText()
	if len(lines) != 2 || lines[0] != "Привет" || lines[1] != "Выбери: A, B" {
		t.Fatalf("lines = %#v", lines)
	}
}
