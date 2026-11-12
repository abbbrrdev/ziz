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
}

func (a *Agent) SetRichActions(actions RichActions) { a.rich = actions }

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
			Description: "ОБЯЗАТЕЛЬНО вызывать, когда предлагаешь человеку выбрать из 2–8 вариантов: сеансы, кинотеатры, места, рестораны, барберы, время, подтверждение да/нет. " +
				"Показывает красивую карточку с кнопками/опросом вместо текстового списка — никогда не перечисляй варианты текстом и не спрашивай «какой удобнее?», если можно вызвать этот инструмент. " +
				"choice — точная фраза, которую ты должен получить после выбора; url — ссылка «Билеты», если она есть; image_url — необязательная публичная HTTPS-картинка одного варианта; " +
				"map_url — если у find_places для места не было адреса с улицей, оно вернёт готовую короткую ссылку на карту в этом поле места — передай её сюда как есть, НЕ печатай и не придумывай координаты сам.",
			InputSchema: schema(`{"type":"object","required":["title","items"],"properties":{
				"title":{"type":"string"},
				"note":{"type":"string"},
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
		return nil, errors.New("карточки пока не настроены")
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
			return map[string]any{"shown": false, "note": "карточка уже показана, жди выбора или упомяни одной строкой"}, nil
		}
		return nil, err
	}
	return map[string]any{"shown": true, "count": len(options.Items), "note": "карточка уже показана; не перечисляй варианты заново, попроси выбрать"}, nil
}
