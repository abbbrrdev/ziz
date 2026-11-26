package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

// languageTools holds set_language — the one tool that lets a person
// override internal/i18n's automatic detection (store.DetectAndUpdateLang)
// for the handful of direct, non-model messages the server sends itself
// (codes, errors, button captions — see docs/tasks/52-i18n.md). Everything
// the model writes already follows the person's language on its own
// (langReminder); this only affects that other, hardcoded text.
func languageTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "set_language",
				Description: "Запомнить явную просьбу человека отвечать на другом языке («говори по-казахски», «switch to English», " +
					"«parle français»...). Вызывай ТОЛЬКО когда человек явно попросил сменить язык ответов — не угадывай по одному " +
					"случайному сообщению на другом языке, это не для того. lang_code — код ISO 639-1 (ru, kk, en, tr, zh, fr, …) того " +
					"языка, который попросили. Меняет язык немедленно, без обычной задержки в два сообщения, которая защищает от " +
					"случайного переключения.",
				InputSchema: schema(`{"type":"object","required":["lang_code"],"properties":{
					"lang_code":{"type":"string","description":"ISO 639-1, например ru/kk/en/tr/zh"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					LangCode string `json:"lang_code"`
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				code := strings.ToLower(strings.TrimSpace(p.LangCode))
				if code == "" {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] lang_code is required")
				}
				if err := a.store.SetLang(tc.handle, code); err != nil {
					return nil, err
				}
				return map[string]string{"lang": code}, nil
			},
		},
	}
}
