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
		def: claude.Tool{Name: "my_data", Description: "Личные данные человека. ОБЯЗАТЕЛЬНО вызывай при точных фразах «мои данные», «что ты обо мне знаешь», «выгрузи мои данные», «удали все мои данные», «удали мои документы», «удали мои сайты». Для delete_all сначала вызови action=delete_all без confirmed: сервер сам покажет кнопки с перечнем. Повторный вызов delete_all с confirmed=true допустим ТОЛЬКО после нажатия серверной кнопки «Да» в этой карточке. Не пересказывай содержание данных оператору и не проси токены.", InputSchema: schema(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["summary","export","delete_all","delete_documents","delete_sites"]},"confirmed":{"type":"boolean"}}}`)},
		run: runMyData,
	}}
}

func runMyData(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.myData == nil {
		return nil, errors.New("управление личными данными пока не настроено")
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
		return map[string]string{"status": "архив отправлен отдельным файлом и ссылкой на 24 часа; не повторяй ссылку сам"}, nil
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
			return map[string]string{"status": "показано подтверждение удаления; жди нажатия", "plan": plan}, nil
		}
		if !myDataButtonYes(tc.userText) || !a.myData.ConfirmDelete(owner) {
			return nil, errors.New("не вижу подтверждения кнопкой на удаление данных")
		}
		result, err := a.myData.Delete(ctx, owner, tc.userText)
		return map[string]string{"result": result}, err
	default:
		return nil, errors.New("неизвестное действие с личными данными")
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
