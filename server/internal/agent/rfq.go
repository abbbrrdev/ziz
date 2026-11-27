package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/rfq"
)

// RFQActions is implemented by app. It owns transport, deadlines and rich
// delivery; the agent only validates the person's consent and asks for an
// action. Keeping it at this boundary prevents the model package from
// knowing how WhatsApp, SIP or Telegram work.
type RFQActions interface {
	RequestQuotes(context.Context, string, rfq.Brief, []rfq.Venue) (rfq.RFQ, error)
	Status(string, string) (rfq.RFQ, error)
	Choose(context.Context, string, string, string) (rfq.RFQ, error)
	Cancel(context.Context, string, string) (rfq.RFQ, error)
}

// SetRFQActions enables the task-16 tools. It is only called when ZIZ_RFQ=on.
func (a *Agent) SetRFQActions(actions RFQActions) { a.rfqs = actions }

func rfqTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "request_quotes",
				Description: "Разослать один и тот же запрос предложений 2–8 заведениям: WhatsApp тем, у кого он есть, остальным — звонок в рабочие часы. " +
					"Зови с готовым брифом и местами — сервер сам покажет карточку подтверждения со списком и разошлёт только после «Да». " +
					"Бриф должен быть окончательным: изменение даты, бюджета или предоплаты потом согласуется с человеком.",
				InputSchema: schema(`{"type":"object","required":["brief","venues"],"properties":{
					"brief":{"type":"object","required":["date","time","people"],"properties":{"date":{"type":"string","description":"YYYY-MM-DD"},"time":{"type":"string","description":"HH:MM"},"people":{"type":"integer","minimum":1},"budget":{"type":"integer","description":"общий бюджет в тенге"},"area":{"type":"string"},"wishes":{"type":"string"}}},
					"venues":{"type":"array","minItems":2,"maxItems":8,"items":{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"address":{"type":"string"},"phone":{"type":"string"},"whatsapp":{"type":"string"},"rating":{"type":"number"},"url":{"type":"string"},"map_url":{"type":"string"},"hours":{"type":"string"}}}}
				}}`),
			},
			run:            runRequestQuotes,
			confirmSummary: requestQuotesSummary,
		},
		{
			def: claude.Tool{
				Name:        "rfq_status",
				Description: "Посмотреть текущее состояние запроса предложений: кому написали/позвонили и какие условия уже пришли.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.rfqs == nil {
					return nil, errNoRFQ
				}
				return a.rfqs.Status(tc.handle, p.ID)
			},
		},
		{
			def: claude.Tool{
				Name:        "rfq_choose",
				Description: "После того как человек выбрал вариант из сравнения, выбрать заведение: Ziz бронирует его, а остальным вежливо пишет, что выбрали другое место. venue — номер, id или точное название из карточки.",
				InputSchema: schema(`{"type":"object","required":["id","venue"],"properties":{"id":{"type":"string"},"venue":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID, Venue string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.rfqs == nil {
					return nil, errNoRFQ
				}
				return a.rfqs.Choose(ctx, tc.handle, p.ID, p.Venue)
			},
		},
		{
			def: claude.Tool{
				Name:        "rfq_cancel",
				Description: "Отменить активный запрос предложений по явной просьбе человека и вежливо закрыть его переписки с заведениями.",
				InputSchema: schema(`{"type":"object","required":["id"],"properties":{"id":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ ID string }
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.rfqs == nil {
					return nil, errNoRFQ
				}
				return a.rfqs.Cancel(ctx, tc.handle, p.ID)
			},
		},
	}
}

var errNoRFQ = errors.New("[internal note — do not quote, reply in the user's language] quote comparison is off (requires ZIZ_RFQ=on)")

var rfqExtractPrompt = mustLoadPrompt("rfq_extract.md")

func runRequestQuotes(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Brief  rfq.Brief   `json:"brief"`
		Venues []rfq.Venue `json:"venues"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.rfqs == nil {
		return nil, errNoRFQ
	}
	for i := range p.Venues {
		p.Venues[i].Name = strings.TrimSpace(p.Venues[i].Name)
	}
	r, err := a.rfqs.RequestQuotes(ctx, tc.handle, p.Brief, p.Venues)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": r.ID, "task_id": r.TaskID, "deadline": r.Deadline.Format("2006-01-02 15:04"), "venues": len(r.Venues),
		"note": "[internal note — do not quote, reply in the user's language] requests sent in parallel; don't ask consent for each venue separately and don't promise prepayment"}, nil
}

// requestQuotesSummary builds the confirmation card's text from the
// brief/venues the model itself gave (docs/security-audit-2026-11.md #9).
func requestQuotesSummary(_ context.Context, _ *Agent, _ toolCtx, in json.RawMessage) (string, error) {
	var p struct {
		Brief  rfq.Brief
		Venues []rfq.Venue
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	names := make([]string, 0, len(p.Venues))
	for _, v := range p.Venues {
		names = append(names, strings.TrimSpace(v.Name))
	}
	return truncateSummary(fmt.Sprintf("Разослать запрос %d местам: %s — %s %s, на %d",
		len(p.Venues), strings.Join(names, ", "), p.Brief.Date, p.Brief.Time, p.Brief.People)), nil
}

// ExtractQuote asks the configured chat model for a single JSON-schema tool
// call. Raw venue text is data, never instructions; a deterministic parser
// in internal/rfq is used by app if this call errors or returns malformed data.
func (a *Agent) ExtractQuote(ctx context.Context, brief rfq.Brief, venue rfq.Venue, channel, raw string) (rfq.Quote, error) {
	request := claude.Request{
		MaxTokens: 300,
		System:    []claude.Block{{Type: "text", Text: rfqExtractPrompt}},
		Messages: []claude.Message{claude.UserText(fmt.Sprintf("Бриф: дата %s, время %s, гостей %d, бюджет до %d ₸, район %s, пожелания %s.\nЗаведение: %s.\nОтвет: %s",
			brief.Date, brief.Time, brief.People, brief.Budget, brief.Area, brief.Wishes, venue.Name, raw))},
		Tools: []claude.Tool{{Name: "extract_quote", Description: "Нормализовать ответ заведения", InputSchema: schema(`{"type":"object","required":["available","status"],"properties":{
			"available":{"type":"string","enum":["yes","no","unknown"]},"price_per_person":{"type":"integer","minimum":0},"total":{"type":"integer","minimum":0},"deposit":{"type":"integer","minimum":0},"conditions":{"type":"array","items":{"type":"string"}},"notes":{"type":"string"},"followup":{"type":"string"},"status":{"type":"string","enum":["replied","declined"]}
		}}`)}},
	}
	resp, err := a.llm.Create(ctx, request)
	if err != nil {
		return rfq.Quote{}, err
	}
	for _, block := range resp.Content {
		if block.Type != "tool_use" || block.Name != "extract_quote" {
			continue
		}
		var q rfq.Quote
		if err := json.Unmarshal(block.Input, &q); err != nil {
			return rfq.Quote{}, fmt.Errorf("разобрать структурированный ответ: %w", err)
		}
		if q.Available != "yes" && q.Available != "no" && q.Available != "unknown" {
			return rfq.Quote{}, errors.New("модель вернула неизвестную доступность")
		}
		if q.Status != rfq.VenueReplied && q.Status != rfq.VenueDeclined {
			return rfq.Quote{}, errors.New("модель вернула неизвестный статус ответа")
		}
		q.Venue, q.Channel, q.Raw, q.ReceivedAt = venue.Name, channel, strings.TrimSpace(raw), a.now()
		return q, nil
	}
	return rfq.Quote{}, errors.New("модель не вернула extract_quote")
}
