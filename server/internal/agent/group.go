package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

// groupToolAllowed is intentionally a positive list. A new personal tool is
// therefore private until somebody explicitly decides it is safe in groups.
func groupToolAllowed(name string) bool {
	if strings.HasPrefix(name, "kino_") || strings.HasPrefix(name, "task_") {
		return true
	}
	switch name {
	case "get_weather", "get_rates", "find_places", "contact_business", "call_business", "business_reply", "close_business_chat", "web_task", "web_task_stop", "set_reminder", "create_poll", "close_poll", "split_bill", "show_options", "ask_choice", "remember_birthday", "gift_ideas", "group_catchup":
		return true
	default:
		return false
	}
}

func groupToolDefs(all []claude.Tool) []claude.Tool {
	return slices.DeleteFunc(slices.Clone(all), func(t claude.Tool) bool { return !groupToolAllowed(t.Name) })
}

func groupTools() []tool {
	return []tool{
		{def: claude.Tool{Name: "create_poll", Description: "Создать опрос в этой группе, когда надо согласовать 2–10 вариантов. Сначала коротко собери подходящие варианты, потом создай опрос.", InputSchema: schema(`{"type":"object","required":["question","options"],"properties":{"question":{"type":"string"},"options":{"type":"array","minItems":2,"maxItems":10,"items":{"type":"string"}},"multiple":{"type":"boolean"}}}`)}, run: runCreatePoll},
		{def: claude.Tool{Name: "close_poll", Description: "Закрыть опрос этой группы и получить итог голосования. Вызывай по просьбе «итог» или когда группа закончила выбирать.", InputSchema: schema(`{"type":"object","required":["poll_id"],"properties":{"poll_id":{"type":"string"}}}`)}, run: runClosePoll},
		{def: claude.Tool{Name: "split_bill", Description: "Только посчитать, как поровну разделить сумму. Не проси и не передавай реквизиты, не собирай деньги.", InputSchema: schema(`{"type":"object","required":["total","people"],"properties":{"total":{"type":"number","minimum":0},"people":{"description":"число людей или массив их имён","oneOf":[{"type":"integer","minimum":2},{"type":"array","minItems":2,"items":{"type":"string"}}]}}}`)}, run: runSplitBill},
	}
}

func runCreatePoll(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group == nil || a.groups == nil {
		return nil, errors.New("опросы доступны только в настроенной группе")
	}
	var p struct {
		Question string   `json:"question"`
		Options  []string `json:"options"`
		Multiple bool     `json:"multiple"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	poll, err := a.groups.CreatePoll(ctx, *tc.group, p.Question, p.Options, p.Multiple)
	if err != nil {
		return nil, err
	}
	return map[string]any{"poll_id": poll.ID, "question": poll.Question, "options": poll.Options, "note": "опрос создан; не пересказывай варианты заново, пригласи проголосовать"}, nil
}

func runClosePoll(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group == nil || a.groups == nil {
		return nil, errors.New("опросы доступны только в настроенной группе")
	}
	var p struct {
		ID string `json:"poll_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	result, err := a.groups.ClosePoll(ctx, *tc.group, p.ID)
	if err != nil {
		return nil, err
	}
	return result, nil
}

func runSplitBill(_ context.Context, _ *Agent, _ toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Total  float64         `json:"total"`
		People json.RawMessage `json:"people"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Total < 0 || math.IsNaN(p.Total) || math.IsInf(p.Total, 0) {
		return nil, errors.New("сумма должна быть неотрицательным числом")
	}
	n := 0
	var count int
	if err := json.Unmarshal(p.People, &count); err == nil {
		n = count
	} else {
		var names []string
		if err := json.Unmarshal(p.People, &names); err != nil {
			return nil, errors.New("people должен быть числом или списком имён")
		}
		n = len(names)
	}
	if n < 2 || n > 100 {
		return nil, errors.New("нужно от 2 до 100 человек")
	}
	return map[string]any{"total": p.Total, "people": n, "each": math.Round(p.Total/float64(n)*100) / 100, "note": fmt.Sprintf("только расчёт: по %.2f на человека", math.Round(p.Total/float64(n)*100)/100)}, nil
}

func groupSystemPrompt(m group.Message, now interface{ Format(string) string }, knownCity, defaultCity string) string {
	name := strings.TrimSpace(m.Author.Name)
	if name == "" {
		name = "участнику"
	}
	city := defaultCity
	if knownCity != "" {
		city = knownCity
	}
	return "Ты Ziz в групповом чате. Отвечай коротко и по делу, обращайся к автору по имени: " + name + ". " +
		"Сейчас: " + now.Format("2006-01-02 15:04") + ". Город группы: " + city + ". " +
		"Можно использовать лёгкую разметку (**жирный**, *курсив*, списки и [подпись](ссылка)); таблицы и голые длинные URL нельзя. " +
		"У тебя нет и не может быть доступа к личной памяти участников, почте, календарю, коннекторам или компьютерам. " +
		"На такую просьбу скажи: «это личное, напиши мне в личку». Не выдавай личные факты. " +
		"Исключение: если автор сам написал «запомни МОЙ день рождения», вызови remember_birthday только с его собственным именем; чужую дату не сохраняй. " +
		"Для подарка группе можешь вызвать gift_ideas только с предпочтениями, которые прозвучали в этой группе, затем создай опрос и при необходимости split_bill (это только расчёт, без денег). " +
		"Кто попросил действие (" + name + "), тот один может его подтвердить; чужое «да» не подходит. " +
		"Если спросили, что пропустили в этом чате, обязательно вызови group_catchup. В самой группе покажи только его summary и private_delivery; personal никогда не пересказывай группе. " +
		"Если облачный браузер дошёл до живого вида или оплаты, объясни, что отправишь это только автору в личку, а деньги и реквизиты не трогай. " +
		"Для карточки 2–8 вариантов используй show_options; в Telegram выбрать может только автор запроса, а WhatsApp покажет опрос. Брони и звонки допустимы только после явного подтверждения автора; итог сообщай группе."
}
