package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/rich"
)

// RichActions is implemented by app. It owns messenger delivery and the
// persisted action ids; the agent only chooses what a person should see.
type RichActions interface {
	ShowOptions(context.Context, string, *group.Message, rich.Options) error
	AskChoice(context.Context, string, *group.Message, rich.Choices) error
}

func (a *Agent) SetRichActions(actions RichActions) {
	a.rich = actions
	if _, exists := a.toolIndex["ask_choice"]; !exists {
		for _, t := range buttonTools() {
			a.toolIndex[t.def.Name] = t
			a.toolDefs = append(a.toolDefs, t.def)
		}
	}
}

// BriefingSender delivers the morning briefing right now (send_briefing_now),
// picking text or a richer form depending on the channel — see
// internal/app.briefingSender, which is also what the daily schedule uses,
// so an on-demand briefing and a scheduled one never duplicate.
type BriefingSender interface {
	SendBriefingNow(ctx context.Context, handle string) error
}

func (a *Agent) SetBriefingSender(s BriefingSender) { a.briefingSender = s }

func richTools() []tool {
	return []tool{{
		def: claude.Tool{
			Name: "show_options",
			Description: "ОБЯЗАТЕЛЬНО вызывать, когда предлагаешь человеку выбрать из 2–8 развёрнутых вариантов: сеансы, кинотеатры, места, рестораны, барберы. Для короткого вопроса, быстрых действий или подтверждения используй ask_choice. " +
				"Показывает красивую карточку с кнопками/опросом вместо текстового списка — никогда не перечисляй варианты текстом и не спрашивай «какой удобнее?», если можно вызвать этот инструмент. " +
				"choice — точная фраза, которую ты должен получить после выбора; url — ссылка на конкретный вариант (страница товара, билеты на сеанс), если она есть; не ставь одну и ту же ссылку на сайт всем вариантам — общую ссылку сервер покажет одной строкой; kind — тип вариантов: tickets (сеансы/билеты), product (товары, торты, блюда), place (заведения), link (прочее); image_url — необязательная публичная HTTPS-картинка одного варианта; " +
				"map_url — если у find_places для места не было адреса с улицей, оно вернёт готовую короткую ссылку на карту в этом поле места — передай её сюда как есть, НЕ печатай и не придумывай координаты сам.",
			InputSchema: schema(`{"type":"object","required":["title","items"],"properties":{
				"title":{"type":"string"},
				"note":{"type":"string"},
				"kind":{"type":"string","enum":["tickets","product","place","link"]},
				"items":{"type":"array","minItems":2,"maxItems":8,"items":{"type":"object","required":["title"],"properties":{
					"title":{"type":"string"},"subtitle":{"type":"string"},"price":{"type":"string"},"image_url":{"type":"string"},"url":{"type":"string"},"map_url":{"type":"string"},"choice":{"type":"string"}
				}}}
			}}`),
		},
		run: runShowOptions,
	}}
}

func runShowOptions(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.rich == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] cards aren't set up yet")
	}
	var options rich.Options
	if err := json.Unmarshal(in, &options); err != nil {
		return nil, err
	}
	options.Title = strings.TrimSpace(options.Title)
	options.Note = strings.TrimSpace(options.Note)
	for i := range options.Items {
		options.Items[i].Title = strings.TrimSpace(options.Items[i].Title)
		options.Items[i].Subtitle = strings.TrimSpace(options.Items[i].Subtitle)
		options.Items[i].Price = strings.TrimSpace(options.Items[i].Price)
		options.Items[i].Choice = strings.TrimSpace(options.Items[i].Choice)
	}
	if err := options.Validate(); err != nil {
		return nil, err
	}
	if err := a.rich.ShowOptions(ctx, tc.handle, tc.group, options); err != nil {
		if errors.Is(err, rich.ErrAlreadyShown) {
			return map[string]any{"shown": false, "note": "[internal note — do not quote, reply in the user's language] options were already sent and not yet chosen — don't resend them and don't mention a card/buttons (some channels have none); wait for the answer, at most one brief passing reminder in a single line"}, nil
		}
		return nil, err
	}
	claude.TurnFrom(ctx).MarkCardShown(options.HistorySummary())
	// This note must read the same regardless of channel: on Telegram it was
	// buttons or a widget, on iMessage/WhatsApp just a numbered list the
	// person already sees in full (reply hint included) — so never say
	// "карточка" or "кнопки" here, and never ask the model to add anything
	// else about it, or a text-only channel ends up with the list AND a
	// separate "показал карточку" message that doesn't match what was sent.
	return map[string]any{"shown": true, "count": len(options.Items), "note": "[internal note — do not quote, reply in the user's language] options were already sent to the person as a separate message — don't repeat them and don't write anything else about it (don't say \"card\", \"buttons\", \"pick above\" — on some channels it's just a numbered list with a reply hint); just wait for their answer"}, nil
}
