package sticker

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPickEmotionsClamps(t *testing.T) {
	if got := len(PickEmotions(2)); got != MinCount {
		t.Errorf("count below minimum: got %d, want %d", got, MinCount)
	}
	if got := len(PickEmotions(99)); got != MaxCount {
		t.Errorf("count above maximum: got %d, want %d", got, MaxCount)
	}
	eight := PickEmotions(8)
	if len(eight) != 8 || eight[0].RU != "привет" {
		t.Errorf("PickEmotions(8) = %+v", eight)
	}
}

func TestPromptIncludesTopicAndEmotion(t *testing.T) {
	p := Prompt("кот в шапке-тымаке", Emotions[0])
	if !strings.Contains(p, "кот в шапке-тымаке") || !strings.Contains(p, "привет") {
		t.Errorf("prompt missing topic or emotion: %q", p)
	}
	if !strings.Contains(p, "прозрачный фон") {
		t.Errorf("prompt missing transparent-background instruction: %q", p)
	}
}

func TestCheckTopicRefusesBrandsAndCelebrities(t *testing.T) {
	cases := []string{"стикеры с Микки Маусом", "сделай пикачу", "Илон Маск машет рукой", "nike кроссовки"}
	for _, topic := range cases {
		if err := CheckTopic(topic); err != ErrForbidden {
			t.Errorf("CheckTopic(%q) = %v, want ErrForbidden", topic, err)
		}
	}
}

func TestCheckTopicAllowsOriginalTopics(t *testing.T) {
	cases := []string{"кот в шапке-тымаке", "моя собака хаски", "смешной верблюд"}
	for _, topic := range cases {
		if err := CheckTopic(topic); err != nil {
			t.Errorf("CheckTopic(%q) = %v, want nil", topic, err)
		}
	}
}

func TestStoreDailyLimit(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	owner, date := "tg:1", "2026-11-17"
	for range 2 {
		if !s.Allow(owner, date, 2) {
			t.Fatal("expected Allow before reaching the limit")
		}
		if err := s.Mark(owner, date); err != nil {
			t.Fatal(err)
		}
	}
	if s.Allow(owner, date, 2) {
		t.Error("expected Allow to refuse once the daily limit is reached")
	}
	if !s.Allow(owner, "2026-11-18", 2) {
		t.Error("expected Allow to reset on a new day")
	}
	if !s.Allow("tg:2", date, 2) {
		t.Error("expected a different owner to have their own quota")
	}
}

func TestStorePersists(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Mark("tg:1", "2026-11-17"); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if reopened.Allow("tg:1", "2026-11-17", 1) {
		t.Error("expected the limit to survive a reopen")
	}
	if _, err := filepath.Glob(filepath.Join(dir, "stickers.json")); err != nil {
		t.Fatal(err)
	}
}
