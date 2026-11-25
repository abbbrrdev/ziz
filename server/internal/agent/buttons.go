package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/rich"
)

func buttonTools() []tool {
	return []tool{{
		def: claude.Tool{
			Name:        "ask_choice",
			Description: "Задать короткий вопрос с 1–6 готовыми вариантами: время, стиль, быстрое действие или подтверждение. label — короткая подпись кнопки (до 24 символов), value — точный ответ, который ты получишь после нажатия. Никогда не придумывай callback_data. Для важного действия наружу поставь confirmation=true; у кнопки «Отправить» value должно быть «да», чтобы это было явным подтверждением. Для длинных карточек мест, сеансов и цен используй show_options.",
			InputSchema: schema(`{"type":"object","required":["title","buttons"],"properties":{"title":{"type":"string"},"confirmation":{"type":"boolean"},"buttons":{"type":"array","minItems":1,"maxItems":6,"items":{"type":"object","required":["label","value"],"properties":{"label":{"type":"string"},"value":{"type":"string"}}}}}}`),
		},
		run: runAskChoice,
	}}
}

func runAskChoice(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.rich == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] answer choices aren't set up yet")
	}
	var choices rich.Choices
	if err := json.Unmarshal(in, &choices); err != nil {
		return nil, err
	}
	choices.Title = strings.TrimSpace(choices.Title)
	for i := range choices.Buttons {
		choices.Buttons[i].Label = strings.TrimSpace(choices.Buttons[i].Label)
		choices.Buttons[i].Value = strings.TrimSpace(choices.Buttons[i].Value)
	}
	if err := choices.Validate(); err != nil {
		return nil, err
	}
	if err := a.rich.AskChoice(ctx, tc.handle, tc.group, choices); err != nil {
		if errors.Is(err, rich.ErrAlreadyShown) {
			return map[string]any{"shown": false, "note": "[internal note — do not quote, reply in the user's language] choices were already sent and are awaiting an answer; don't resend them"}, nil
		}
		return nil, err
	}
	claude.TurnFrom(ctx).MarkCardShown("[internal note — do not quote, reply in the user's language] [showed choices \"" + choices.Title + "\"]")
	return map[string]any{"shown": true, "count": len(choices.Buttons), "note": "[internal note — do not quote, reply in the user's language] choices were already sent as a separate message; don't repeat them and wait for the answer"}, nil
}
