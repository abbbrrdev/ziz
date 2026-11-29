package app

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/voice"
)

type holdCardSender interface {
	SendCard(context.Context, int64, string, [][]telegram.InlineButton) error
	AnswerCallback(context.Context, string, string) error
}
type holdChoice struct {
	chatID  int64
	expires time.Time
	answer  chan voice.OwnerDecision
	lang    string
}
type liveCallHold struct {
	mu      sync.Mutex
	sender  holdCardSender
	choices map[string]*holdChoice
}

func newLiveCallHold(sender holdCardSender) *liveCallHold {
	return &liveCallHold{sender: sender, choices: map[string]*holdChoice{}}
}

func (h *liveCallHold) request(ctx context.Context, chatID int64, condition string, langs ...string) <-chan voice.OwnerDecision {
	lang := ""
	if len(langs) > 0 {
		lang = langs[0]
	}
	answer := make(chan voice.OwnerDecision, 1)
	// Strip controls and bound the untrusted transcript displayed on the card.
	condition = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, condition))
	if h == nil || h.sender == nil || condition == "" || len([]rune(condition)) > 500 {
		close(answer)
		return answer
	}
	var nonce [12]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		close(answer)
		return answer
	}
	id := hex.EncodeToString(nonce[:])
	entry := &holdChoice{chatID: chatID, expires: time.Now().Add(60 * time.Second), answer: answer, lang: lang}
	h.mu.Lock()
	h.choices[id] = entry
	h.mu.Unlock()
	rows := [][]telegram.InlineButton{{{Text: i18n.T(lang, "live_call.hold_yes"), Data: "lch:" + id + ":yes"}, {Text: i18n.T(lang, "live_call.hold_no"), Data: "lch:" + id + ":no"}, {Text: i18n.T(lang, "live_call.hold_other_time"), Data: "lch:" + id + ":other_time"}}}
	go func() {
		if err := h.sender.SendCard(ctx, chatID, i18n.T(lang, "live_call.hold_condition", condition), rows); err != nil {
			h.mu.Lock()
			if h.choices[id] == entry {
				delete(h.choices, id)
				close(answer)
			}
			h.mu.Unlock()
			return
		}
		timer := time.NewTimer(time.Until(entry.expires))
		defer timer.Stop()
		select {
		case <-ctx.Done():
		case <-timer.C:
		}
		h.mu.Lock()
		delete(h.choices, id)
		h.mu.Unlock()
	}()
	return answer
}
func (h *liveCallHold) callback(ctx context.Context, m telegram.Message) {
	parts := strings.Split(m.CallbackData, ":")
	if len(parts) != 3 || m.ChatID <= 0 || m.UserID != m.ChatID {
		return
	}
	choice := voice.OwnerDecision(parts[2])
	if choice != voice.OwnerAccept && choice != voice.OwnerDecline && choice != voice.OwnerOtherTime {
		return
	}
	h.mu.Lock()
	entry := h.choices[parts[1]]
	if entry != nil && entry.chatID == m.ChatID && time.Now().Before(entry.expires) {
		delete(h.choices, parts[1])
		entry.answer <- choice
	} else {
		entry = nil
	}
	h.mu.Unlock()
	lang := ""
	if entry != nil {
		lang = entry.lang
	}
	text := i18n.T(lang, "live_call.hold_saved")
	if entry == nil {
		text = i18n.T(lang, "live_call.hold_unavailable")
	}
	_ = h.sender.AnswerCallback(ctx, m.CallbackID, text)
}
