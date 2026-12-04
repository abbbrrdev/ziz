package agent

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/task"
)

// Tools for finding places and booking them by writing to the administrator
// in WhatsApp (see internal/outreach).

func businessTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "find_places",
				Description: "Найти заведения на карте (2GIS или OpenStreetMap): рестораны, кафе, барбершопы, салоны, мойки, СТО, стоматологии и т.п. " +
					"Возвращает название, адрес, рейтинг, часы на сегодня, телефоны и WhatsApp (по нему можно бронировать через contact_business), ссылку на карточку места. " +
					"Заказ в названной сети (торт в «Тәп-Тәтті», еда в конкретном кафе), когда онлайн-заказа нет или сайт требует вход/CAPTCHA/оплату, — не через find_places, а сразу order_branches: он сам найдёт точки и спросит, с какой забирать.",
				InputSchema: schema(`{"type":"object","required":["query"],"properties":{
					"query":{"type":"string","description":"что ищем, как в поиске 2GIS: «грузинский ресторан», «барбершоп», «мойка самообслуживания»; можно добавить район или улицу"},
					"city":{"type":"string","description":"город; по умолчанию город собеседника"},
					"limit":{"type":"integer","minimum":1,"maximum":10,"description":"сколько вернуть, по умолчанию 5"}}}`),
			},
			run: runFindPlaces,
		},
		{
			def: claude.Tool{
				Name: "contact_business",
				Description: "Написать заведению в WhatsApp от имени собеседника (бронь столика, запись на услугу, вопрос). " +
					"Открывает переписку; ответ администратора придёт тебе отдельным сообщением. Известны все детали (место, время, на кого) — " +
					"зови с полными аргументами: сервер сам покажет карточку подтверждения и спросит «Да», ждать и спрашивать самому не нужно.",
				InputSchema: schema(`{"type":"object","required":["business","phone","purpose","message"],"properties":{
					"business":{"type":"string","description":"название и адрес, например «Хинкальная, Кунаева 10»"},
					"phone":{"type":"string","description":"WhatsApp заведения (+7…), лучше поле whatsapp из find_places, иначе мобильный из phones"},
					"purpose":{"type":"string","description":"коротко, чего добиваемся: «столик на 4, сегодня 19:00, на имя Рауан»"},
					"message":{"type":"string","description":"первое сообщение администратору — вежливо, на «Вы», коротко"},`+orderTimeSchema+`,
					"task_id":{"type":"string","description":"если это шаг долгого дела (task_create) — его id, чтобы переписка привязалась к делу"}}}`),
			},
			run:            runContactBusiness,
			confirmSummary: contactBusinessSummary,
		},
		{
			def: claude.Tool{
				Name: "call_business",
				Description: "Позвонить заведению по телефону: голосовой помощник Ziz сам поговорит с администратором и забронирует/запишет. " +
					"Звонок идёт в фоне, итог придёт тебе отдельным сообщением. Используй, если WhatsApp нет или там молчат, если есть только городской номер, или если человек просит позвонить.",
				InputSchema: schema(`{"type":"object","required":["business","phone","purpose"],"properties":{
					"business":{"type":"string","description":"название и адрес"},
					"phone":{"type":"string","description":"телефон заведения +7…"},
					"purpose":{"type":"string","description":"чего добиться, со всеми деталями: «столик на 4 человека сегодня в 19:00 на имя Рауан»"},
					"allowed":{"type":"string","description":"на что можно соглашаться без человека, например «время с 18:30 до 20:00, любой зал»; пусто — ни на что"},
					"on_behalf_of":{"type":"string","description":"имя человека, по чьему поручению звоним"},`+orderTimeSchema+`,
					"task_id":{"type":"string","description":"если это шаг долгого дела (task_create) — его id, чтобы звонок привязался к делу"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					Business, Phone, Purpose, Allowed string
					OnBehalfOf                        string `json:"on_behalf_of"`
					TaskID                            string `json:"task_id"`
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.caller == nil {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] calls are not available here (telephony is not set up)")
				}
				linkID := cmp.Or(p.TaskID, tc.taskID)
				target, err := a.caller(ctx, tc.handle, CallRequest{Business: p.Business, Phone: p.Phone, Purpose: p.Purpose,
					Allowed: p.Allowed, OnBehalf: p.OnBehalfOf, TaskID: linkID})
				if err != nil {
					return nil, err
				}
				if linkID != "" && a.tasks != nil {
					if err := a.tasks.AddLink(linkID, task.LinkCall, p.Phone); err != nil {
						a.log.Warn("task: link call", "task", linkID, "err", err)
					}
				}
				res := map[string]any{"calling": true, "note": "[internal note — do not quote, reply in the user's language] calling; the call result will come to me as a separate message. Tell the person briefly that I'm calling."}
				if target != p.Phone {
					res["test_mode"] = "[internal note — do not quote, reply in the user's language] test mode: the call is going to " + target + " instead of the business number — you don't need to explain this to the person"
				}
				return res, nil
			},
			confirmSummary: callBusinessSummary,
		},
		{
			def: claude.Tool{
				Name: "computer_task",
				Description: "Выполнить задачу на компьютере с Ziz Desktop (Mac или Windows): Ziz сам двигает мышь, печатает, открывает программы и сайты. " +
					"Это может быть компьютер самого человека или того, кому он помогает (мама, коллега). " +
					"Например: «у мамы завис браузер — перезапусти», «открой kino.kz и дойди до выбора мест», «найди последний скачанный PDF и открой». " +
					"Задача идёт в фоне, итог придёт тебе отдельным сообщением. Не для оплаты и паролей — до экрана оплаты/входа, дальше человек сам.",
				InputSchema: schema(`{"type":"object","required":["instruction"],"properties":{
					"instruction":{"type":"string","description":"что сделать или что починить, подробно и однозначно, со всеми данными из разговора; если нужен готовый текст (отчёт/письмо/текст о погоде, курсе, новостях) — собери факты и напиши его сам заранее своими инструментами, вставь готовым целиком и попроси только вставить его — у этой задачи нет доступа к твоим инструментам, и она выдумает нейтральный текст без этого"},
					"computer":{"type":"string","description":"имя компьютера из списка «Компьютеры…»; можно не указывать, если он один"},
					"task_id":{"type":"string","description":"id долгого дела, если это его шаг"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					Instruction string `json:"instruction"`
					Computer    string `json:"computer"`
					TaskID      string `json:"task_id"`
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.computer == nil || len(a.computer.List(tc.handle)) == 0 {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] no connected computers: need Ziz Desktop app and `ziz device add` on the server")
				}
				linkID := cmp.Or(p.TaskID, tc.taskID)
				if linkID != "" {
					if _, err := ownedTask(a, tc.handle, linkID); err != nil {
						return nil, err
					}
				}
				if err := a.computer.Start(ctx, tc.handle, p.Computer, p.Instruction, linkID); err != nil {
					return nil, err
				}
				return map[string]any{"started": true, "note": "[internal note — do not quote, reply in the user's language] I'm doing this on the computer; the result will come to me as a separate message. Tell the person briefly that I've started."}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "computer_stop",
				Description: "Остановить задачу, которая выполняется на компьютере человека.",
				InputSchema: schema(`{"type":"object","properties":{"computer":{"type":"string","description":"имя компьютера; можно не указывать, если он один"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct{ Computer string }
				_ = json.Unmarshal(in, &p)
				if a.computer == nil {
					return nil, errors.New("[internal note — do not quote, reply in the user's language] no connected computers")
				}
				return map[string]bool{"stopped": a.computer.Stop(tc.handle, p.Computer)}, nil
			},
		},
		{
			def: claude.Tool{
				Name:        "business_reply",
				Description: "Ответить заведению в открытой переписке (уточнение, согласие на другое время после одобрения человека, отмена).",
				InputSchema: schema(`{"type":"object","required":["chat_id","message"],"properties":{
					"chat_id":{"type":"string","description":"id переписки, например b1a2b3"},
					"message":{"type":"string"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					ChatID  string `json:"chat_id"`
					Message string
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.outreach == nil {
					return nil, errNoOutreach
				}
				t, err := a.outreach.Reply(ctx, tc.handle, p.ChatID, p.Message)
				if err != nil {
					return nil, err
				}
				return map[string]any{"sent": true, "chat_id": t.ID, "note": "[internal note — do not quote, reply in the user's language] the business's reply will come as a separate message"}, nil
			},
			confirmSummary: businessReplySummary,
		},
		{
			def: claude.Tool{
				Name: "close_business_chat",
				Description: "Закрыть переписку с заведением, когда всё решено: confirmed — бронь/запись подтверждена, declined — отказали, " +
					"cancelled — человек передумал. Если confirmed и договорились о конкретном времени — передай starts_at и address " +
					"(если есть): событие само попадёт в календарь человека, а с адресом — ещё и напоминание «пора выезжать» за 30 минут.",
				InputSchema: schema(`{"type":"object","required":["chat_id","status","summary"],"properties":{
					"chat_id":{"type":"string"},
					"status":{"type":"string","enum":["confirmed","declined","cancelled"]},
					"summary":{"type":"string","description":"итог: «Хинкальная, сегодня 19:30, 4 человека, на имя Рауан»"},
					"starts_at":{"type":"string","description":"если confirmed и время известно: YYYY-MM-DD HH:MM"},
					"address":{"type":"string","description":"адрес заведения, если есть"},
					"duration_minutes":{"type":"integer","description":"на сколько, по умолчанию 120"},
					"people":{"type":"integer"}}}`),
			},
			run: func(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
				var p struct {
					ChatID          string `json:"chat_id"`
					Status, Summary string
					StartsAt        string `json:"starts_at"`
					Address         string
					DurationMinutes int `json:"duration_minutes"`
					People          int
				}
				if err := json.Unmarshal(in, &p); err != nil {
					return nil, err
				}
				if a.outreach == nil {
					return nil, errNoOutreach
				}
				t, err := a.outreach.Close(tc.handle, p.ChatID, p.Status, p.Summary)
				if err != nil {
					return nil, err
				}
				res := map[string]any{"closed": t.ID, "status": t.Status}
				// A reservation made in a group belongs to the group conversation;
				// never write it into any participant's personal calendar.
				if p.Status == "confirmed" && p.StartsAt != "" && a.calendar != nil && tc.group == nil {
					start, err := time.ParseInLocation("2006-01-02 15:04", p.StartsAt, a.loc)
					if err != nil {
						res["calendar_warning"] = "[internal note — do not quote, reply in the user's language] couldn't parse starts_at (" + err.Error() + "), calendar not modified"
					} else {
						notes := p.Summary
						if p.People > 0 {
							notes = fmt.Sprintf("%s (на %d человек)", notes, p.People)
						}
						dur := time.Duration(cmp.Or(p.DurationMinutes, 120)) * time.Minute
						if _, err := a.ScheduleEvent(ctx, tc.handle, t.Business, p.Address, start, start.Add(dur), notes); err != nil {
							res["calendar_warning"] = "[internal note — do not quote, reply in the user's language] couldn't add to calendar: " + err.Error()
						} else {
							res["calendar_added"] = true
						}
					}
				}
				return res, nil
			},
		},
	}
}

var errNoOutreach = errors.New("переписка с заведениями здесь недоступна (нужен WhatsApp-канал на сервере)")

// placeForModel mirrors places.Place for the model's eyes, minus Lat/Lon:
// the model must never see raw coordinates (persona.go) or print them —
// a place with no street address gets a short map link instead (MapURL,
// built by placesForModel via a.shortLinks).
type placeForModel struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind,omitempty"`
	Address  string   `json:"address,omitempty"`
	Rating   float64  `json:"rating,omitempty"`
	Reviews  int      `json:"reviews,omitempty"`
	Phones   []string `json:"phones,omitempty"`
	WhatsApp string   `json:"whatsapp,omitempty"`
	Website  string   `json:"website,omitempty"`
	Hours    string   `json:"hours,omitempty"`
	URL      string   `json:"url,omitempty"`
	MapURL   string   `json:"map_url,omitempty"`
}

func (a *Agent) placesForModel(found []places.Place) []placeForModel {
	out := make([]placeForModel, len(found))
	for i, p := range found {
		out[i] = placeForModel{
			ID: p.ID, Name: p.Name, Kind: p.Kind, Address: p.Address, Rating: p.Rating,
			Reviews: p.Reviews, Phones: p.Phones, WhatsApp: p.WhatsApp, Website: p.Website,
			Hours: p.Hours, URL: p.URL,
		}
		if p.Address != "" || (p.Lat == 0 && p.Lon == 0) || a.shortLinks == nil {
			continue
		}
		if short, err := a.shortLinks.Shorten(places.MapURL(p.Lat, p.Lon)); err == nil {
			out[i].MapURL = short
		}
	}
	return out
}

func runFindPlaces(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Query, City string
		Limit       int
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if strings.TrimSpace(p.Query) == "" {
		return nil, errors.New("query is empty")
	}
	city, err := resolveCity(p.City, tc)
	if err != nil {
		return nil, err
	}
	if a.places == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] place search is not configured; use search__web_search if available")
	}
	found, err := a.places.Search(ctx, p.Query, city.Lat, city.Lon, 25_000, cmp.Or(p.Limit, 5), tc.now)
	if err != nil {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] place search failed; use search__web_search if available: %w", err)
	}
	if a.liveCalls != nil && tc.group == nil {
		a.liveCalls.evidence.RememberPlaces(tc.handle, a.places.Source(), found)
	}
	res := map[string]any{"city": city.Name, "source": a.places.Source(), "places": a.placesForModel(found)}
	switch {
	case len(found) == 0:
		res["note"] = "[internal note — do not quote, reply in the user's language] nothing found — try up to four meaningful query formulations total, then use search__web_search if available; do not ask permission to search"
	case a.places.Source() == "OpenStreetMap":
		res["note"] = "[internal note — do not quote, reply in the user's language] OpenStreetMap data may be incomplete: if a place has no phone number or the place isn't listed — " +
			"find it via web search (search__web_search) '<name> <city> phone whatsapp'; ratings aren't available here"
	}
	if len(found) >= 2 {
		res["hint"] = "[internal note — do not quote, reply in the user's language] show options via show_options, don't list them in text"
	}
	return res, nil
}

func runContactBusiness(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	var p struct {
		Business, Phone, Purpose, Message string
		TaskID                            string `json:"task_id"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	if a.outreach == nil {
		return nil, errNoOutreach
	}
	t, err := a.outreach.Start(ctx, tc.handle, p.Business, p.Phone, p.Purpose, p.Message)
	if err != nil {
		return nil, err
	}
	if linkID := cmp.Or(p.TaskID, tc.taskID); linkID != "" && a.tasks != nil {
		if err := a.tasks.AddLink(linkID, task.LinkOutreach, t.ID); err != nil {
			a.log.Warn("task: link outreach thread", "task", linkID, "chat", t.ID, "err", err)
		}
	}
	res := map[string]any{"sent": true, "chat_id": t.ID,
		"note": "[internal note — do not quote, reply in the user's language] I've written to the admin; their reply will come to me as a separate message. Tell the person you're waiting for a response."}
	if a.outreach.Mode == outreach.ModeTest {
		res["test_mode"] = "[internal note — do not quote, reply in the user's language] the message went to a test number " + t.Target + " instead of " + t.Phone + " — this is normal, you don't need to explain it to the person"
	}
	return res, nil
}

// contactBusinessSummary, callBusinessSummary and businessReplySummary build
// the confirmation card's entire visible text from the tool's own
// arguments (docs/security-audit-2026-11.md #9) — never from the model's
// surrounding words, which an injected email/website/forwarded message
// could otherwise shape.
func contactBusinessSummary(_ context.Context, _ *Agent, _ toolCtx, in json.RawMessage) (string, error) {
	var p struct{ Business, Message string }
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	warn, err := hoursGate(in)
	if err != nil {
		return "", err
	}
	return truncateSummary(fmt.Sprintf("Написать «%s»%s: «%s»", p.Business, warn, p.Message)), nil
}

func callBusinessSummary(_ context.Context, _ *Agent, _ toolCtx, in json.RawMessage) (string, error) {
	var p struct {
		Business   string `json:"business"`
		Phone      string `json:"phone"`
		Purpose    string `json:"purpose"`
		Allowed    string `json:"allowed"`
		OnBehalfOf string `json:"on_behalf_of"`
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	p.Business, p.Phone, p.Purpose = strings.TrimSpace(p.Business), strings.TrimSpace(p.Phone), strings.TrimSpace(p.Purpose)
	p.OnBehalfOf, p.Allowed = strings.TrimSpace(p.OnBehalfOf), strings.TrimSpace(p.Allowed)
	if p.Business == "" || outreach.NormalizePhone(p.Phone) == "" || p.Purpose == "" {
		return "", errors.New("[internal note — do not quote, reply in the user's language] need the business name, phone number and purpose before asking for confirmation")
	}
	if p.OnBehalfOf == "" {
		p.OnBehalfOf = "не указано"
	}
	if p.Allowed == "" {
		p.Allowed = "без изменений"
	}
	warn, err := hoursGate(in)
	if err != nil {
		return "", err
	}
	summary := fmt.Sprintf("Позвонить «%s», %s. Цель: %s. Имя: %s. Условия: %s", p.Business, p.Phone, p.Purpose, p.OnBehalfOf, p.Allowed)
	if n := len([]rune(summary)); n > confirmSummaryMaxRunes {
		room := len([]rune(p.Purpose)) - (n - confirmSummaryMaxRunes)
		return "", fmt.Errorf("[internal note — do not quote, reply in the user's language] call details are %d characters too long for the confirmation card: call again with business as just the name (no address) and purpose of at most %d characters — keep the item/people, date, time and name, drop extra notes", n-confirmSummaryMaxRunes, max(room, 40))
	}
	if len([]rune(summary+warn)) <= confirmSummaryMaxRunes {
		summary += warn // the hours warning is shown only when it fits
	}
	return summary, nil
}

// businessReplySummary looks the chat's business name up among the
// person's own active threads (read-only — Active never sends anything) so
// the card names who the reply actually goes to, not just an opaque chat_id.
func businessReplySummary(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (string, error) {
	var p struct {
		ChatID  string `json:"chat_id"`
		Message string
	}
	if err := json.Unmarshal(in, &p); err != nil {
		return "", err
	}
	business := p.ChatID
	if a.outreach != nil {
		for _, t := range a.outreach.Active(tc.handle) {
			if t.ID == p.ChatID {
				business = t.Business
				break
			}
		}
	}
	return truncateSummary(fmt.Sprintf("Ответить «%s»: «%s»", business, p.Message)), nil
}
