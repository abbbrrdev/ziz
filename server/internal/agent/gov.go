package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/gov"
)

var errNoGov = errors.New("[internal note — do not quote, reply in the user's language] gov services and auto are disabled (requires ZIZ_GOV=on)")

// SetGov makes private document memory available only when the explicit
// feature flag is on. These tools are not group-safe and groupToolDefs keeps
// them out of group conversations as a second line of defence.
func (a *Agent) SetGov(s *gov.Store) {
	a.gov = s
	if a.govToolsRegistered {
		return
	}
	for _, t := range govTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.govToolsRegistered = true
}

func govTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "doc_add",
				Description: "Лично сохранить только тип документа и дату окончания; для авто — также марку, модель и госномер, только если человек сам их назвал. " +
					"Типы: driver_license, insurance (ОГПО), inspection (техосмотр), identity_card, passport, vehicle (профиль авто без даты). " +
					"НЕ передавай и НЕ сохраняй ИИН, номер удостоверения/паспорта/прав/техпаспорта, ЭЦП, пароль или код СМС. Для vehicle expires_on не нужен, для остальных обязателен.",
				InputSchema: schema(`{"type":"object","required":["type"],"properties":{
					"type":{"type":"string","enum":["driver_license","insurance","inspection","identity_card","passport","vehicle"]},
					"expires_on":{"type":"string","description":"дата YYYY-MM-DD, обязательна кроме vehicle"},
					"make":{"type":"string","description":"марка авто, только если человек её назвал"},
					"model":{"type":"string","description":"модель авто, только если человек её назвал"},
					"plate":{"type":"string","description":"госномер, только если человек его назвал"}
				}}`),
			},
			run: runDocAdd,
		},
		{
			def: claude.Tool{
				Name:        "doc_list",
				Description: "Показать человеку его сохранённые документы и авто («мои документы»). Личный инструмент; не вызывай в группе.",
				InputSchema: schema(`{"type":"object","properties":{}}`),
			},
			run: runDocList,
		},
		{
			def: claude.Tool{
				Name:        "doc_remove",
				Description: "Удалить сохранённый тип документа или авто по просьбе человека («удали страховку»). Для «забудь мои документы» вызови all=true. plate укажи только для конкретной машины; пусто — удалить все документы этого типа.",
				InputSchema: schema(`{"type":"object","properties":{
					"type":{"type":"string","enum":["driver_license","insurance","inspection","identity_card","passport","vehicle"]},
					"plate":{"type":"string"},"all":{"type":"boolean"}
				}}`),
			},
			run: runDocRemove,
		},
		{
			def: claude.Tool{
				Name: "gov_guide",
				Description: "Получить короткую официальную пошаговую инструкцию по замене прав, ОГПО, техосмотру, перерегистрации авто, записи в ЦОН или справке. " +
					"Отдай ссылку из результата точно как есть. Ziz не входит в eGov/Kaspi/банк и не делает действий от имени человека: вход, ЭЦП, пароль, СМС-код и оплата — только человек.",
				InputSchema: schema(`{"type":"object","required":["topic"],"properties":{
					"topic":{"type":"string","enum":["replace_driver_license","auto_insurance","inspection","vehicle_reregistration","psc_appointment","certificates"]},
					"language":{"type":"string","enum":["ru","kk"],"description":"ru по умолчанию"}
				}}`),
			},
			run: runGovGuide,
		},
	}
}

func personalGov(a *Agent, tc toolCtx) error {
	if a.gov == nil {
		return errNoGov
	}
	if tc.group != nil {
		return errors.New("[internal note — do not quote, reply in the user's language] documents and auto are available only in personal chat")
	}
	return nil
}

func runDocAdd(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalGov(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		Kind      string `json:"type"`
		ExpiresOn string `json:"expires_on"`
		Make      string `json:"make"`
		Model     string `json:"model"`
		Plate     string `json:"plate"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	p.Kind = strings.TrimSpace(p.Kind)
	var expires time.Time
	var err error
	if p.Kind != gov.KindVehicle {
		expires, err = time.ParseInLocation(time.DateOnly, strings.TrimSpace(p.ExpiresOn), a.loc)
		if err != nil {
			return nil, errors.New("expires_on must be YYYY-MM-DD")
		}
	}
	doc, err := a.gov.Add(gov.Document{Owner: tc.handle, Kind: p.Kind, ExpiresOn: expires, Make: p.Make, Model: p.Model, Plate: p.Plate})
	if err != nil {
		return nil, err
	}
	return safeDocument(doc), nil
}

func runDocList(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if err := personalGov(a, tc); err != nil {
		return nil, err
	}
	docs := a.gov.List(tc.handle)
	out := make([]map[string]string, 0, len(docs))
	for _, doc := range docs {
		out = append(out, safeDocument(doc))
	}
	return map[string]any{"documents": out, "note": "[internal note — do not quote, reply in the user's language] show only these fields; IIN and document numbers are not stored"}, nil
}

func runDocRemove(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalGov(a, tc); err != nil {
		return nil, err
	}
	var p struct {
		Kind  string `json:"type"`
		Plate string `json:"plate"`
		All   bool   `json:"all"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	var n int
	var err error
	if p.All {
		n, err = a.gov.RemoveAll(tc.handle)
	} else {
		n, err = a.gov.Remove(tc.handle, p.Kind, p.Plate)
	}
	if err != nil {
		return nil, err
	}
	return map[string]any{"removed": n, "type": strings.TrimSpace(p.Kind), "all": p.All}, nil
}

func runGovGuide(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if err := personalGov(a, tc); err != nil {
		return nil, err
	}
	var p struct{ Topic, Language string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	guide, err := gov.GuideFor(p.Language, p.Topic)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"title": guide.Title, "steps": guide.Steps, "bring": guide.Bring,
		"official_url": guide.URL, "note": guide.Note,
		"privacy": "[internal note — do not quote, reply in the user's language] don't ask for or repeat IIN, document numbers, digital signature, password or SMS code; don't log in or pay on behalf of the person",
	}, nil
}

func safeDocument(doc gov.Document) map[string]string {
	out := map[string]string{"type": doc.Kind}
	if !doc.ExpiresOn.IsZero() {
		out["expires_on"] = doc.ExpiresOn.Format(time.DateOnly)
	}
	if doc.Make != "" {
		out["make"] = doc.Make
	}
	if doc.Model != "" {
		out["model"] = doc.Model
	}
	if doc.Plate != "" {
		out["plate"] = doc.Plate
	}
	return out
}

// DocumentReminderText is deterministic so a background reminder never needs
// to expose a document to the model. It deliberately contains only allowed
// fields.
func DocumentReminderText(reminder gov.Reminder) string {
	date := reminder.Document.ExpiresOn.Format("02.01.2006")
	name := documentName(reminder.Document.Kind)
	if reminder.Document.Plate != "" {
		name += " для авто " + reminder.Document.Plate
	}
	return fmt.Sprintf("Напоминание: %s заканчивается %s — осталось %d дн.", name, date, reminder.Days)
}

func documentName(kind string) string {
	switch kind {
	case gov.KindDriverLicense:
		return "водительские права"
	case gov.KindInsurance:
		return "страховка"
	case gov.KindInspection:
		return "техосмотр"
	case gov.KindIdentityCard:
		return "удостоверение личности"
	case gov.KindPassport:
		return "паспорт"
	default:
		return "документ"
	}
}
