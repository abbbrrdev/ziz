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
	case "get_weather", "get_rates", "find_places", "order_branches", "order_status", "search__web_search", "contact_business", "call_business", "business_reply", "close_business_chat", "web_task", "web_task_stop", "set_reminder", "create_poll", "close_poll", "split_bill", "show_options", "ask_choice", "remember_birthday", "gift_ideas", "group_catchup", "group_collection",
		"boardgame_meetup_create", "boardgame_meetup_summary", "boardgame_meetup_choose",
		"community_create", "community_report",
		"meetup_create", "meetup_cancel", "meetup_reschedule", "meetup_find_places", "meetup_choose_place", "meetup_propose_booking":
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
		collectionTool(),
		{def: claude.Tool{Name: "create_poll", Description: "Создать опрос в этой группе, когда надо согласовать 2–10 вариантов. Сначала коротко собери подходящие варианты, потом создай опрос.", InputSchema: schema(`{"type":"object","required":["question","options"],"properties":{"question":{"type":"string"},"options":{"type":"array","minItems":2,"maxItems":10,"items":{"type":"string"}},"multiple":{"type":"boolean"}}}`)}, run: runCreatePoll},
		{def: claude.Tool{Name: "close_poll", Description: "Закрыть опрос этой группы и получить итог голосования. Вызывай по просьбе «итог» или когда группа закончила выбирать.", InputSchema: schema(`{"type":"object","required":["poll_id"],"properties":{"poll_id":{"type":"string"}}}`)}, run: runClosePoll},
		{def: claude.Tool{Name: "split_bill", Description: "Только посчитать, как поровну разделить сумму. Вызывай только когда человек явно указал число или имена участников; никогда не угадывай их. Не проси и не передавай реквизиты, не собирай деньги.", InputSchema: schema(`{"type":"object","required":["total","people"],"properties":{"total":{"type":"number","minimum":0},"people":{"description":"число людей или массив их имён","oneOf":[{"type":"integer","minimum":2},{"type":"array","minItems":2,"items":{"type":"string"}}]}}}`)}, run: runSplitBill},
	}
}

func runCreatePoll(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group == nil || a.groups == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] polls are only available in a configured group")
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
	return map[string]any{"poll_id": poll.ID, "question": poll.Question, "options": poll.Options, "note": "[internal note — do not quote, reply in the user's language] poll created; don't retell the options, invite to vote"}, nil
}

func runClosePoll(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group == nil || a.groups == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] polls are only available in a configured group")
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
		return nil, errors.New("[internal note — do not quote, reply in the user's language] the amount must be a non-negative number")
	}
	n := 0
	var count int
	if err := json.Unmarshal(p.People, &count); err == nil {
		n = count
	} else {
		var names []string
		if err := json.Unmarshal(p.People, &names); err != nil {
			return nil, errors.New("[internal note — do not quote, reply in the user's language] people must be a number or list of names")
		}
		n = len(names)
	}
	if n < 2 || n > 100 {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] need between 2 and 100 people")
	}
	return map[string]any{"total": p.Total, "people": n, "each": math.Round(p.Total/float64(n)*100) / 100, "note": fmt.Sprintf("[internal note — do not quote, reply in the user's language] calculation only: %.2f per person", math.Round(p.Total/float64(n)*100)/100)}, nil
}

// groupPrompt is groupSystemPrompt's static rule block, loaded from
// prompts/group.md.
var groupPrompt = mustLoadPrompt("group.md")

func groupSystemPrompt(m group.Message, now interface{ Format(string) string }, knownCity, defaultCity string) string {
	name := strings.TrimSpace(m.Author.Name)
	address := "The author's name is unknown; do not use a name in the greeting."
	author := "the author"
	if name != "" {
		address = "Address the author by name: " + name + "."
		author = name
	}
	city := defaultCity
	if knownCity != "" {
		city = knownCity
	}
	return "You are Ziz in a group chat. Reply briefly and to the point. " + address + " " +
		"Now: " + now.Format("2006-01-02 15:04") + ". The group's city: " + city + ". " +
		groupPrompt +
		" Whoever asked for the action (" + author + ") is the only one who can confirm it."
}
