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
}

func (s *holdSenderFake) SendCard(_ context.Context, _ int64, _ string, rows [][]telegram.InlineButton) error {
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
