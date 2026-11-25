package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
)

// set_my_phone (identity for call_me and incoming calls) and call_me
// (Ziz phoning its own person instead of writing). See docs/tasks/05-calls.md.
// Calling a business is call_business (internal/agent/business.go) — this
// file is only about calling the person themselves.

func callTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "set_my_phone",
				Description: "Запомнить номер телефона собеседника — нужен для звонков самому человеку (call_me) и чтобы Ziz узнавал его " +
					"при входящем звонке на номер Ziz. В WhatsApp номер определяется сам, можно не передавать phone. В Telegram и iMessage " +
					"(если это не сам номер) — спроси номер и передай явно.",
				InputSchema: schema(`{"type":"object","properties":{
					"phone":{"type":"string","description":"+7…; можно не передавать в WhatsApp — возьмётся само из чата"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Phone string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				phone := strings.TrimSpace(p.Phone)
				if phone == "" {
					phone = phoneFromHandle(tc.handle)
				}
				if phone == "" {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] couldn't determine the number automatically — ask for it and pass it explicitly in format +7…")
				}
				norm, err := a.store.SetPhone(tc.handle, phone)
				if err != nil {
					return nil, err
				}
				return map[string]string{"phone": norm}, nil
			},
		},
		{
			def: claude.Tool{
				Name: "call_me",
				Description: "Позвонить самому собеседнику голосом в указанное время (не заведению) — разбудить, напомнить важное, срочно " +
					"сообщить, спросить решение голосом вместо сообщения. Нужен номер (set_my_phone, вызови сам, если не знаешь). Во время " +
					"звонка человек может ответить голосом («да, бронируй», «нет, не надо») — это дойдёт до тебя как обычное сообщение от " +
					"него, можешь действовать как в чате.",
				InputSchema: schema(`{"type":"object","required":["at","purpose"],"properties":{
					"at":{"type":"string","description":"локальное время YYYY-MM-DD HH:MM"},
					"purpose":{"type":"string","description":"зачем звонишь и что сказать, своими словами"}}}`),
			},
			run: runCallMe,
		},
	}
}

// phoneFromHandle guesses a phone number from the handle itself, without
// asking: WhatsApp's handle carries the number (digits before "@"); iMessage
// handles already are "+7…" when the contact has a phone (not an email);
// Telegram's handle is an opaque chat id, never a phone.
func phoneFromHandle(handle string) string {
	switch {
	case strings.HasPrefix(handle, "wa:"):
		raw := strings.TrimPrefix(handle, "wa:")
		if at := strings.IndexByte(raw, '@'); at >= 0 {
			raw = raw[:at]
		}
		return raw
	case strings.HasPrefix(handle, "tg:"):
		return ""
	default:
		return handle
	}
}

func runCallMe(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ At, Purpose string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.tasks == nil {
		return nil, errNoTasks
	}
	purpose := strings.TrimSpace(p.Purpose)
	if purpose == "" {
		return nil, errors.New("purpose is empty")
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", strings.TrimSpace(p.At), a.loc)
	if err != nil {
		return nil, err
	}
	if !at.After(tc.now) {
		return nil, errors.New("this time is already in the past")
	}
	if a.store.User(tc.handle, 0).Phone == "" {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] no saved phone number — ask for it and call set_my_phone")
	}
	t, err := a.tasks.CreateCallMe(tc.handle, purpose, at)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": t.ID, "at": at.Format("2006-01-02 15:04")}, nil
}
