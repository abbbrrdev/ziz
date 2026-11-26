package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
)

func myDataTools() []tool {
	return []tool{{
		def: claude.Tool{Name: "my_data", Description: "Сводка/экспорт/удаление личных данных ЦЕЛИКОМ или по категориям (документы, сайты) — не список конкретных документов с названиями и ссылками, для этого doc_list. ОБЯЗАТЕЛЬНО вызывай при точных фразах «мои данные», «что ты обо мне знаешь», «выгрузи мои данные», «удали все мои данные», «удали мои документы», «удали мои сайты». Для delete_all сначала вызови action=delete_all без confirmed: сервер сам покажет кнопки с перечнем. Повторный вызов delete_all с confirmed=true допустим ТОЛЬКО после нажатия серверной кнопки «Да» в этой карточке. Не пересказывай содержание данных оператору и не проси токены.", InputSchema: schema(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["summary","export","delete_all","delete_documents","delete_sites"]},"confirmed":{"type":"boolean"}}}`)},
		run: runMyData,
	}}
}

func runMyData(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.myData == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] personal data management isn't set up yet")
	}
	var p struct {
		Action    string `json:"action"`
		Confirmed bool   `json:"confirmed"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	owner := tc.handle
	if tc.group != nil {
		owner = tc.author.ID
	}
	switch strings.ToLower(strings.TrimSpace(p.Action)) {
	case "summary":
		text, err := a.myData.Summary(ctx, owner)
		return map[string]string{"summary": text}, err
	case "export":
		if err := a.myData.Export(ctx, owner); err != nil {
			return nil, err
		}
		return map[string]string{"status": "[internal note — do not quote, reply in the user's language] archive sent as a separate file and link (valid for 24 hours); don't repeat the link yourself"}, nil
	case "delete_documents":
		n, err := a.myData.DeleteDocuments(ctx, owner)
		return map[string]any{"deleted": n, "what": "документы"}, err
	case "delete_sites":
		n, err := a.myData.DeleteSites(ctx, owner)
		return map[string]any{"deleted": n, "what": "сайты"}, err
	case "delete_all":
		if !p.Confirmed {
			plan, err := a.myData.RequestDelete(ctx, owner)
			if err != nil {
				return nil, err
			}
			// RequestDelete shows its own confirmation card directly (see
			// internal/app's myDataManager.RequestDelete), not through the
			// model calling ask_choice — mark it here too so Handle doesn't
			// mistake the model's intentionally empty reply for silence and
			// send a stray 👍 right after a destructive-action confirmation.
			claude.TurnFrom(ctx).MarkCardShown("[internal note — do not quote, reply in the user's language] [showed data deletion confirmation]")
			return map[string]string{"status": "[internal note — do not quote, reply in the user's language] deletion confirmation shown; wait for the button click", "plan": plan}, nil
		}
		if !myDataButtonYes(tc.userText) || !a.myData.ConfirmDelete(owner) {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] no button confirmation for data deletion found")
		}
		result, err := a.myData.Delete(ctx, owner, tc.userText)
		return map[string]string{"result": result}, err
	default:
		return nil, errors.New("[internal note — do not quote, reply in the user's language] unknown personal data action")
	}
}

func myDataButtonYes(text string) bool {
	text = strings.TrimSpace(text)
	if !strings.HasPrefix(text, "[Нажал «") {
		return false
	}
	_, value, ok := strings.Cut(text, "] ")
	return ok && strings.HasPrefix(value, "mydata_delete:") && len(strings.TrimPrefix(value, "mydata_delete:")) > 0
}
