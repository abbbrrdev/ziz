package agent

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

type collectionActions interface {
	CollectionAction(context.Context, group.Message, string, string, string, string, string, float64, []string, string, bool) (any, error)
}

func collectionTool() tool {
	return tool{def: claude.Tool{Name: "group_collection", Description: "Вести список заявленных взносов в этой группе. create: только по просьбе, title, amount, recipient_name (имя получателя) и, если получатель сам автор («переводить мне»), recipient_id=self; получатель не платит сам себе и не входит в names и сумму; names — необязательный список, reminders=true только если создатель явно включил напоминания; mark: автор сообщил о своём взносе (target не указывать), либо получатель явно отметил другого (target — имя; обязательно ответом на сообщение участника или упоминанием); bind_recipient: создатель назначает получателя ответом на его сообщение или упоминанием; list: показать список с учётом полноты состава; close: закрыть по просьбе организатора. Не проверяет оплату и не переводит деньги. Не выдумывай имена и ID.", InputSchema: schema(`{"type":"object","required":["action"],"properties":{"action":{"type":"string","enum":["create","mark","list","close","bind_recipient"]},"id":{"type":"string"},"title":{"type":"string"},"recipient_id":{"type":"string"},"amount":{"type":"number"},"recipient_name":{"type":"string"},"names":{"type":"array","items":{"type":"string"}},"target":{"type":"string"},"reminders":{"type":"boolean"}}}`)}, run: runCollection}
}
func runCollection(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.group == nil {
		return nil, errors.New("сбор доступен только в группе")
	}
	actions, ok := a.groups.(collectionActions)
	if !ok {
		return nil, errors.New("сбор недоступен")
	}
	var p struct {
		Action        string   `json:"action"`
		ID            string   `json:"id"`
		Recipient     string   `json:"recipient_id"`
		RecipientName string   `json:"recipient_name"`
		Amount        float64  `json:"amount"`
		Title         string   `json:"title"`
		Names         []string `json:"names"`
		Target        string   `json:"target"`
		Reminders     bool     `json:"reminders"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if p.Recipient == "self" {
		p.Recipient = tc.group.Author.ID
	} else {
		p.Recipient = ""
	}
	return actions.CollectionAction(ctx, *tc.group, p.Action, p.ID, p.Title, p.Recipient, p.RecipientName, p.Amount, p.Names, p.Target, p.Reminders)
}
