package app

import (
	"context"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/voice"
	"testing"
	"time"
)

type holdSenderFake struct {
	card chan [][]telegram.InlineButton
	text chan string
}

func (s *holdSenderFake) SendCard(_ context.Context, _ int64, text string, rows [][]telegram.InlineButton) error {
	if s.text != nil {
		s.text <- text
	}
	s.card <- rows
	return nil
}
func (*holdSenderFake) AnswerCallback(context.Context, string, string) error { return nil }
func TestLiveCallHoldOwnerAndOneShot(t *testing.T) {
	s := &holdSenderFake{card: make(chan [][]telegram.InlineButton, 1)}
	h := newLiveCallHold(s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	answer := h.request(ctx, 42, "депозит 5000 тенге")
	rows := <-s.card
	data := rows[0][0].Data
	h.callback(ctx, telegram.Message{ChatID: 42, UserID: 43, CallbackData: data})
	select {
	case <-answer:
		t.Fatal("wrong user accepted")
	default:
	}
	h.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackData: data})
	select {
	case got := <-answer:
		if got != voice.OwnerAccept {
			t.Fatal(got)
		}
	case <-time.After(time.Second):
		t.Fatal("no answer")
	}
	h.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackData: data})
	select {
	case <-answer:
		t.Fatal("replayed choice")
	default:
	}
}

func TestLiveCallHoldLocalized(t *testing.T) {
	for _, tc := range []struct{ lang, text, yes string }{
		{"ru", "Заведение предлагает условие: «deposit». Согласиться?", "Да"},
		{"kk", "Мекеме мына шартты ұсынады: «deposit». Келісесіз бе?", "Иә"},
		{"en", "The venue proposes this condition: “deposit”. Agree?", "Yes"},
	} {
		t.Run(tc.lang, func(t *testing.T) {
			s := &holdSenderFake{card: make(chan [][]telegram.InlineButton, 1), text: make(chan string, 1)}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			newLiveCallHold(s).request(ctx, 42, "deposit", tc.lang)
			if got := <-s.text; got != tc.text {
				t.Errorf("text = %q", got)
			}
			if got := (<-s.card)[0][0].Text; got != tc.yes {
				t.Errorf("button = %q", got)
			}
		})
	}
}
