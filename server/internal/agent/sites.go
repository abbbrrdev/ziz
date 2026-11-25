package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/rich"
	"github.com/rauan/ziz/internal/sites"
)

// SitesActions is implemented by internal/sites.Service. It has no messenger
// knowledge; rich buttons remain at the agent/app boundary.
type SitesActions interface {
	Create(context.Context, string, string, string) (sites.Result, error)
	Update(context.Context, string, string, string) (sites.Result, error)
	List(string) []sites.Result
	Hide(string, string) (sites.Result, error)
	RSVPs(string, string) ([]sites.RSVP, error)
}

func (a *Agent) SetSitesActions(actions SitesActions) {
	a.sites = actions
	// Keep site capabilities completely absent unless app enabled ZIZ_SITES.
	// Tool definitions are sent to the model, so a nil implementation alone is
	// not an adequate feature flag.
	if _, exists := a.toolIndex["site_create"]; !exists {
		for _, tool := range siteTools() {
			a.toolIndex[tool.def.Name] = tool
			a.toolDefs = append(a.toolDefs, tool.def)
		}
	}
}

var errNoSites = errors.New("[internal note — do not quote, reply in the user's language] mini-sites are off (requires ZIZ_SITES=on)")

func siteTools() []tool {
	return []tool{
		{
			def: claude.Tool{Name: "site_create", Description: "Создать мини-сайт: приглашение, визитку или меню. НЕ вызывай, пока не собрал все ключевые поля для этого вида, даже если их часть и так понятна: для wedding/toi/birthday/kids/event — повод/для кого, имена, дата, место; для business-card — название и чем занимается; для menu — название и что предлагаете. Одной детали (только повод, только имя) недостаточно — доспрашивай за один-два коротких вопроса (можно сразу спросить про несколько полей в одном вопросе, не обязательно по одному). Исключение: если человек после вопроса явно отказывается уточнять дальше («давай просто так», «остальное потом») — тогда вызывай с тем, что есть, не настаивай больше. kind: wedding, toi, birthday, kids, event, business-card, menu. text — все факты, которые человек уже сообщил, без догадок. url в результате — готовая публичная ссылка; вставь её в ответ как есть, не строй и не переписывай сам. Если missing не пустой, коротко спроси только эти данные; если rejected не пустой, попроси человека сообщить эти факты явно. qr_url не присылай как ссылку в чат: если он не пуст, сервер уже отправил печатный QR отдельным сообщением-картинкой на доступном канале; просто упомяни, что QR отправлен (или, если qr_url пуст, что для этого сайта он недоступен). Текст ответа после результата (как и уточняющие вопросы до вызова) — строго на языке последнего сообщения человека, как обычно в разговоре; то, что сам этот текст инструкции на русском, ничего не значит.", InputSchema: schema(`{"type":"object","required":["kind","text"],"properties":{"kind":{"type":"string"},"text":{"type":"string"}}}`)},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Kind, Text string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.sites == nil {
					return nil, errNoSites
				}
				return a.sites.Create(ctx, tc.handle, p.Kind, p.Text)
			},
		},
		{
			def: claude.Tool{Name: "site_update", Description: "Частично изменить свой мини-сайт по slug: цвет, стиль, текст, программа, RSVP и т.п. change — дословная просьба человека. Фраза «добавь фото» прикрепляет все ожидающие фото за последние 30 минут в порядке отправки, до 15 фото на сайт. url из результата — готовая публичная ссылка, вставь её в ответ как есть. Если photos_added больше нуля, обязательно скажи человеку точное число добавленных фото. Если rejected не пустой, спроси явно эти факты. Текст ответа — на языке последнего сообщения человека, как обычно; язык этой инструкции ни на что не влияет.", InputSchema: schema(`{"type":"object","required":["slug","change"],"properties":{"slug":{"type":"string"},"change":{"type":"string"}}}`)},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Slug, Change string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.sites == nil {
					return nil, errNoSites
				}
				return a.sites.Update(ctx, tc.handle, strings.TrimSpace(p.Slug), p.Change)
			},
		},
		{
			def: claude.Tool{Name: "site_list", Description: "Список только своих мини-сайтов с их состоянием и серверными короткими ссылками.", InputSchema: schema(`{"type":"object","properties":{}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
				if a.sites == nil {
					return nil, errNoSites
				}
				return a.sites.List(tc.handle), nil
			},
		},
		{
			def: claude.Tool{Name: "site_preview_styles", Description: "Показать кнопки выбора дизайна/палитры для сайта. Сначала вызови без style: получишь дизайны; после выбора вызови с выбранным style: получишь палитры. slug нужен, чтобы выбор было легко применить следующей командой site_update.", InputSchema: schema(`{"type":"object","required":["slug","kind"],"properties":{"slug":{"type":"string"},"kind":{"type":"string"},"style":{"type":"string"}}}`)},
			run: runSitePreviewStyles,
		},
		{
			def: claude.Tool{Name: "site_rsvp_list", Description: "Сводка приватных RSVP-ответов гостей для владельца сайта. Никогда не вызывай в группе.", InputSchema: schema(`{"type":"object","required":["slug"],"properties":{"slug":{"type":"string"}}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Slug string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.sites == nil {
					return nil, errNoSites
				}
				rsvps, err := a.sites.RSVPs(tc.handle, strings.TrimSpace(p.Slug))
				if err != nil {
					return nil, err
				}
				return rsvpSummary(rsvps), nil
			},
		},
		{
			def: claude.Tool{Name: "site_hide", Description: "Скрыть свой мини-сайт по slug. Страница и RSVP сразу перестают быть доступны публично, данные остаются у владельца.", InputSchema: schema(`{"type":"object","required":["slug"],"properties":{"slug":{"type":"string"}}}`)},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Slug string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.sites == nil {
					return nil, errNoSites
				}
				return a.sites.Hide(tc.handle, strings.TrimSpace(p.Slug))
			},
		},
	}
}

func runSitePreviewStyles(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct{ Slug, Kind, Style string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.sites == nil {
		return nil, errNoSites
	}
	options := sites.StyleOptions(strings.TrimSpace(p.Kind), strings.TrimSpace(p.Style))
	if p.Style == "" && len(options) == 1 {
		// Kinds without alternative layouts still need a palette picker.
		p.Style = options[0].Style
		options = sites.StyleOptions(strings.TrimSpace(p.Kind), p.Style)
	}
	if len(options) == 0 {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] no such style for this site type")
	}
	if a.rich == nil || len(options) == 1 {
		return options, nil
	}
	items := make([]rich.Option, 0, len(options))
	for _, option := range options {
		choice := fmt.Sprintf("site_update %s: стиль %s", strings.TrimSpace(p.Slug), option.Style)
		if option.Theme != "" {
			choice += ", палитра " + option.Theme
		}
		items = append(items, rich.Option{Title: option.Label, Choice: choice})
	}
	title := "Выбери стиль"
	if p.Style != "" {
		title = "Выбери палитру"
	}
	if err := a.rich.ShowOptions(ctx, tc.handle, tc.group, rich.Options{Title: title, Items: items}); err != nil {
		if errors.Is(err, rich.ErrAlreadyShown) {
			return map[string]any{"shown": false, "note": "[internal note — do not quote, reply in the user's language] card already shown; wait for their choice"}, nil
		}
		return nil, err
	}
	return map[string]any{"shown": true, "next": "[internal note — do not quote, reply in the user's language] get the person's choice and call site_update with their slug and change"}, nil
}

func rsvpSummary(in []sites.RSVP) map[string]any {
	counts := map[string]int{"yes": 0, "maybe": 0, "no": 0}
	guests := 0
	items := make([]map[string]any, 0, len(in))
	for _, v := range in {
		counts[v.Answer]++
		if v.Answer == "yes" || v.Answer == "maybe" {
			guests += v.Guests
		}
		items = append(items, map[string]any{"name": v.Name, "answer": v.Answer, "guests": v.Guests, "wish": v.Wish})
	}
	return map[string]any{"total": len(in), "yes": counts["yes"], "maybe": counts["maybe"], "no": counts["no"], "guests_yes_or_maybe": guests, "responses": items}
}
