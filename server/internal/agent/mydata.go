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
		def: claude.Tool{Name: "my_data", Description: "Сводка/экспорт/удаление личных данных ЦЕЛИКОМ или по категориям (документы, сайты) — не список конкретных документов с названиями и ссылками, для этого doc_list. ОБЯЗАТЕЛЬНО вызывай при точных фразах «мои данные», «что ты обо мне знаешь», «выгрузи мои данные», «удали все мои данные», «удали мои документы», «удали мои сайты». Для delete_all просто вызови action=delete_all — сервер сам покажет карточку подтверждения и удалит только после настоящего нажатия «Да» человеком; не жди и не проси подтверждение сам, не зови этот инструмент снова. Не пересказывай содержание данных оператору и не проси токены.", InputSchema: schema(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["summary","export","delete_all","delete_documents","delete_sites"]}}}`)},
		run: runMyData,
	}}
}

// MyDataDeleteAllArgs is what Agent.RunConfirmedTool replays for my_data
// once a verified Да approved the pending action — fixed and server-owned,
// never anything the model's own tool call could have supplied (see
// toolCtx.confirmed's doc, docs/security-audit-2026-11.md #9). Exported so
// internal/app's own "удали все мои данные" text fast-path (HandleText,
// bypassing the model) can propose the exact same pending action.
const MyDataDeleteAllArgs = `{"action":"delete_all"}`

func runMyData(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.myData == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] personal data management isn't set up yet")
	}
	var p struct {
		Action string `json:"action"`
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
		if !tc.confirmed {
			summary, err := a.myData.RequestDelete(ctx, owner)
			if err != nil {
				return nil, err
			}
			if err := a.ProposePendingAction(ctx, tc, "my_data", summary, json.RawMessage(MyDataDeleteAllArgs)); err != nil {
				return nil, err
			}
			// A side-channel confirmation card (RequestDelete's detailed plan
			// text, then the pending-action card) is the whole reply — mark it
			// shown so Handle doesn't mistake the model's intentionally empty
			// text for silence and send a stray 👍 right after it.
			claude.TurnFrom(ctx).MarkCardShown("[internal note — do not quote, reply in the user's language] [showed data deletion confirmation]")
			return map[string]string{"status": "[internal note — do not quote, reply in the user's language] deletion confirmation shown; wait for the person's answer, don't call this again"}, nil
		}
		// tc.confirmed is true only via RunConfirmedTool, strictly after a
		// verified Да consumed the matching pending action exactly once.
		result, err := a.myData.Delete(ctx, owner)
		return map[string]string{"result": result}, err
	default:
		return nil, errors.New("[internal note — do not quote, reply in the user's language] unknown personal data action")
	}
}
