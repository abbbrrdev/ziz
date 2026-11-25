package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/store"
)

// Elder mode (задача 19): a person identified by elder.Store gets a
// simplified, slow, one-step-at-a-time persona and a narrow allowlist of
// tools instead of the regular persona (persona.go) and full tool set.
// Anti-fraud and emergency phrases are caught deterministically in Handle,
// before the model ever sees the message — see elderGuard below and
// internal/elder/antifraud.go. See docs/architecture/elder.md.
//
// Three consents are asked and stored separately (elder.AreaHelp/AreaAlerts/
// AreaDigest) — a "да" to one never implies the others, and all three start
// false.

// HelperNotifier tells one or more trusted relatives something short — a
// fraud/emergency alert, a call-back request, or that the elder revoked a
// consent — without going through the model. A fraud alert must carry only
// the fact and the time, never the elder's own words (see
// docs/tasks/19-elder-mode.md). Implemented by app, which sends it through
// the dispatcher.
type HelperNotifier func(ctx context.Context, to []string, text string) error

// SetElders enables elder mode and registers its tools. app wires the
// notifier and consent caller separately, once the dispatcher (and calls
// service) exist — see SetElderNotifier, SetElderConsentCaller.
func (a *Agent) SetElders(s *elder.Store) {
	a.elders = s
	if a.elderToolsRegistered {
		return
	}
	for _, t := range elderTools() {
		a.toolIndex[t.def.Name] = t
		a.toolDefs = append(a.toolDefs, t.def)
	}
	a.elderToolsRegistered = true
}

// SetElderNotifier wires the short, content-free reports and alerts sent to
// an elder's helpers (fraud/emergency, call-back requests, call summaries,
// consent changes).
func (a *Agent) SetElderNotifier(notify HelperNotifier) { a.notifyHelpers = notify }

// SetElderConsentCaller wires the one-off outbound call that asks an
// elder's own explicit yes/no to all three consent areas (elder_add,
// elder_recheck_consent). Left nil when phone calls are off: elder_add
// still creates the profile, just without consent yet.
func (a *Agent) SetElderConsentCaller(fn func(context.Context, elder.Elder) error) {
	a.elderConsentCaller = fn
}

// elderGuard deterministically intercepts a fraud script or a safety
// emergency before any model call. handled=false means Handle should
// proceed normally (with the simplified elder persona and tool set). Ziz
// always warns her directly; helpers are told only with elder.AreaAlerts
// consent — see docs/architecture/elder.md.
func (a *Agent) elderGuard(ctx context.Context, e elder.Elder, text string, now time.Time) (reply string, handled bool) {
	if elder.AlarmSignal(text) {
		if e.ConsentAlerts {
			a.tellHelpers(ctx, e, fmt.Sprintf("🚨 %s говорит, что ей плохо. Время: %s. Пожалуйста, свяжитесь с ней.",
				e.Name, now.Format("15:04, 02.01.2006")))
		}
		return elderAlarmReply(e), true
	}
	if cat, ok := elder.ScamSignal(text); ok {
		if e.ConsentAlerts {
			a.tellHelpers(ctx, e, fmt.Sprintf("⚠️ %s: похоже, кто-то пытается обмануть (%s). Время: %s.",
				e.Name, cat.Label(), now.Format("15:04, 02.01.2006")))
		}
		return elderScamReply(e), true
	}
	return "", false
}

// handleElder runs the simplified elder persona through the normal
// tool-use loop, with elderToolDefs restricting which tools the model may
// call. Reached only after elderGuard found no fraud/emergency signal.
func (a *Agent) handleElder(ctx context.Context, e elder.Elder, handle, text string, now time.Time) ([]string, error) {
	u := a.store.User(handle, 0)
	tc := toolCtx{handle: handle, now: now, userText: text, elder: &e}
	msgs := historyMessages(u.History)
	msgs = append(msgs, claude.UserText(text))
	system := []claude.Block{{Type: "text", Text: elderSystemPrompt(e, now), CacheControl: &claude.CacheControl{Type: "ephemeral"}}}

	reply, err := a.runConversation(ctx, tc, system, msgs)
	if err != nil {
		return nil, err
	}
	reply = strings.TrimSpace(reply)
	if reply == "" {
		reply = "Хорошо."
	}
	if err := a.store.AppendHistory(handle,
		store.Turn{Role: "user", Text: text, At: now},
		store.Turn{Role: "assistant", Text: reply, At: a.now()},
	); err != nil {
		a.log.Warn("elder: save history", "err", err)
	}
	return SplitBubbles(reply), nil
}

func (a *Agent) tellHelpers(ctx context.Context, e elder.Elder, text string) {
	if a.notifyHelpers == nil {
		return
	}
	if err := a.notifyHelpers(ctx, elder.Helpers(e), text); err != nil {
		a.log.Warn("elder: notify helpers", "phone", e.Phone, "err", err)
	}
}

func elderScamReply(e elder.Elder) string {
	helper := "родным"
	if len(e.Helpers) > 0 && e.Helpers[0].Name != "" {
		helper = e.Helpers[0].Name
	}
	if e.Language == "kk" {
		return fmt.Sprintf("Бұл алаяқтық болуы мүмкін. Ешкімге SMS кодын айтпаңыз, ақша аударманыз. Телефонды қойыңыз. Мен %s-ға жаздым.", helper)
	}
	return fmt.Sprintf("Это похоже на обман. Никому не говори код из СМС и не переводи деньги. Положи трубку. Я уже написал %s.", helper)
}

func elderAlarmReply(e elder.Elder) string {
	if e.Language == "kk" {
		return "Қазір 103 немесе 112-ге қоңырау шалыңыз. Мен жақындарыңызға жаздым."
	}
	return "Позвони сейчас 103 или 112. Я уже написал твоим близким."
}

// elderPrompt is the static, non-parameterized middle of elderSystemPrompt
// — how to talk, what's allowed, the revoke rule — loaded from
// prompts/elder.md (English; {{LANGUAGE}} is substituted below). The
// dynamic greeting/helpers/schedule/notes around it stay in Go, same as
// persona.go's dynamicPrompt.
var elderPrompt = mustLoadPrompt("elder.md")

// elderSystemPrompt replaces persona.go's systemPrompt entirely for an
// elder conversation: short, simple, one step at a time, no jargon. The
// language rule is explicit and NOT open-ended like the main persona's
// (задача "Промпты, часть 2" п.1): an elder calls in by voice, over an
// ordinary phone, so there is no typed message to detect a language
// from — default to Russian/Kazakh, whichever e.Language actually says.
func elderSystemPrompt(e elder.Elder, now time.Time) string {
	lang := "Russian"
	if e.Language == "kk" {
		lang = "Kazakh"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "You are Ziz, %s's assistant on an ordinary phone. It is now %s.\n\n", e.Name, now.Format("15:04, Monday 02.01.2006"))
	b.WriteString(strings.ReplaceAll(elderPrompt, "{{LANGUAGE}}", lang))
	if len(e.Helpers) > 0 {
		b.WriteString("\n\nHer/his relatives (call them via call_relative by name):")
		for _, h := range e.Helpers {
			fmt.Fprintf(&b, " %s;", h.Name)
		}
	}
	if len(e.Schedule) > 0 {
		b.WriteString("\n\nHer/his reminder schedule (answer \"what pills\" and similar from this, never invent it):")
		for _, r := range e.Schedule {
			fmt.Fprintf(&b, "\n- %s: %s", r.Time, r.Text)
		}
	}
	if e.Notes != "" {
		fmt.Fprintf(&b, "\n\nWhat matters to remember about her/him: %s", e.Notes)
	}
	return b.String()
}

// elderToolAllowed is a positive list, like groupToolAllowed: a tool is off
// in elder mode until it is explicitly judged simple and safe enough.
func elderToolAllowed(name string) bool {
	switch name {
	case "set_reminder", "find_places", "contact_business", "business_reply", "close_business_chat", "call_business", "call_relative",
		"elder_revoke", "show_options", "get_weather":
		return true
	default:
		return false
	}
}

func elderToolDefs(all []claude.Tool) []claude.Tool {
	return slices.DeleteFunc(slices.Clone(all), func(t claude.Tool) bool { return !elderToolAllowed(t.Name) })
}

func elderTools() []tool {
	return []tool{
		{
			def: claude.Tool{
				Name: "elder_add",
				Description: "Завести «режим для старших» (задача 19) для близкого человека без смартфона, который звонит Ziz по обычному " +
					"телефону. Без голосового ответа самой(ого) на звонке согласия профиль не работает — Ziz сам позвонит, представится и " +
					"спросит три отдельных вопроса (помогать, предупреждать вас о подозрительных звонках, присылать вечерний итог дня).",
				InputSchema: schema(`{"type":"object","required":["name","phone","helper_name"],"properties":{
					"name":{"type":"string","description":"как зовут, например «Роза апа»"},
					"phone":{"type":"string","description":"её номер +7…"},
					"helper_name":{"type":"string","description":"как называть ТЕБЯ при ней, например «внук Рауан»"},
					"language":{"type":"string","enum":["ru","kk"],"description":"ru по умолчанию, kk — если говорит по-казахски"}}}`),
			},
			run: runElderAdd,
		},
		{
			def: claude.Tool{Name: "elder_list", Description: "Показать профили «режим для старших», которыми ты можешь помогать.",
				InputSchema: schema(`{"type":"object"}`)},
			run: runElderList,
		},
		{
			def: claude.Tool{
				Name: "elder_recheck_consent",
				Description: "Позвонить близкому в режиме для старших ещё раз и переспросить все три согласия — единственный способ снова " +
					"включить что-то, что было выключено (например, вечерний итог после elder_reports_off, или что-то, что отключил сам(а) " +
					"старший(ая) словами «перестань звонить» / «не рассказывай им»).",
				InputSchema: schema(`{"type":"object","required":["phone"],"properties":{"phone":{"type":"string"}}}`),
			},
			run: runElderRecheckConsent,
		},
		{
			def: claude.Tool{
				Name: "elder_reports_off",
				Description: "Выключить вечерний итог дня и обычные отчёты о звонках близкого в режиме для старших. Только помощник; " +
					"включить обратно может только сам(а) старший(ая) на звонке — elder_recheck_consent.",
				InputSchema: schema(`{"type":"object","required":["phone"],"properties":{"phone":{"type":"string"}}}`),
			},
			run: runElderReportsOff,
		},
		{
			def: claude.Tool{
				Name:        "elder_schedule_add",
				Description: "Добавить звонок-напоминание по расписанию (таблетки, давление, врач) для близкого в режиме для старших. Время нельзя ставить в тихие часы (22:00–08:00).",
				InputSchema: schema(`{"type":"object","required":["phone","time","text"],"properties":{
					"phone":{"type":"string"},
					"time":{"type":"string","description":"HH:MM по местному времени, вне 22:00–08:00"},
					"text":{"type":"string","description":"что напомнить, например «вечерние таблетки»"}}}`),
			},
			run: runElderScheduleAdd,
		},
		{
			def: claude.Tool{Name: "elder_schedule_remove", Description: "Убрать напоминание по расписанию у близкого в режиме для старших.",
				InputSchema: schema(`{"type":"object","required":["phone","id"],"properties":{"phone":{"type":"string"},"id":{"type":"string"}}}`)},
			run: runElderScheduleRemove,
		},
		{
			def: claude.Tool{
				Name: "elder_schedule_resume",
				Description: "Включить обратно напоминание, которое Ziz сам поставил на паузу после трёх недозвонов подряд — " +
					"используй, когда помощник подтвердил, что всё в порядке.",
				InputSchema: schema(`{"type":"object","required":["phone","id"],"properties":{"phone":{"type":"string"},"id":{"type":"string"}}}`),
			},
			run: runElderScheduleResume,
		},
		{
			def: claude.Tool{
				Name: "call_relative",
				Description: "Только в разговоре с человеком в режиме для старших: попросить одного из его близких перезвонить — " +
					"Ziz напишет ему короткое сообщение в чат.",
				InputSchema: schema(`{"type":"object","required":["who"],"properties":{
					"who":{"type":"string","description":"имя близкого, как его назвал собеседник"},
					"reason":{"type":"string","description":"коротко, зачем позвонить"}}}`),
			},
			run: runCallRelative,
		},
		{
			def: claude.Tool{
				Name: "elder_revoke",
				Description: "Только в разговоре со старшим: он(а) своими словами попросил(а) больше не звонить/не помогать (area=help), " +
					"не рассказывать близким о подозрительных звонках и самочувствии (area=alerts), или не присылать им вечерний итог " +
					"(area=digest). Вызови для каждой названной области — без уточняющих вопросов о причине.",
				InputSchema: schema(`{"type":"object","required":["area"],"properties":{"area":{"type":"string","enum":["help","alerts","digest"]}}}`),
			},
			run: runElderRevoke,
		},
	}
}

func runElderAdd(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if a.elders == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] elder mode is disabled")
	}
	var p struct{ Name, Phone, HelperName, Language string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	e, err := a.elders.Add(elder.Elder{
		Name: p.Name, Phone: p.Phone, Language: p.Language, AddedBy: tc.handle,
		Helpers: []elder.Helper{{Handle: tc.handle, Name: strings.TrimSpace(p.HelperName)}},
	})
	if err != nil {
		return nil, err
	}
	return startElderConsentCall(ctx, a, e)
}

func runElderRecheckConsent(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	e, err := a.elderOwnedBy(tc.handle, in)
	if err != nil {
		return nil, err
	}
	return startElderConsentCall(ctx, a, e)
}

func startElderConsentCall(ctx context.Context, a *Agent, e elder.Elder) (any, error) {
	if a.elderConsentCaller == nil {
		return map[string]any{"phone": e.Phone, "consent_call": "unavailable", "note": "[internal note — do not quote, reply in the user's language] calls are off — consent must be obtained another way"}, nil
	}
	if err := a.elderConsentCaller(ctx, e); err != nil {
		return map[string]any{"phone": e.Phone, "consent_call": "failed", "error": err.Error()}, nil
	}
	return map[string]any{"phone": e.Phone, "consent_call": "started"}, nil
}

func runElderReportsOff(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	e, err := a.elderOwnedBy(tc.handle, in)
	if err != nil {
		return nil, err
	}
	if err := a.elders.SetConsentArea(e.Phone, elder.AreaDigest, false, a.now()); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func runElderList(_ context.Context, a *Agent, tc toolCtx, _ json.RawMessage) (any, error) {
	if a.elders == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] elder mode is disabled")
	}
	list := a.elders.List(tc.handle)
	out := make([]map[string]any, 0, len(list))
	for _, e := range list {
		out = append(out, map[string]any{
			"phone": e.Phone, "name": e.Name,
			"consent_help": e.ConsentHelp, "consent_alerts": e.ConsentAlerts, "consent_digest": e.ConsentDigest,
			"schedule": e.Schedule,
		})
	}
	return out, nil
}

func runElderScheduleAdd(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	e, err := a.elderOwnedBy(tc.handle, in)
	if err != nil {
		return nil, err
	}
	var p struct{ Phone, Time, Text string }
	_ = json.Unmarshal(in, &p)
	r, err := a.elders.AddReminder(e.Phone, p.Time, p.Text)
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": r.ID}, nil
}

func runElderScheduleRemove(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	e, err := a.elderOwnedBy(tc.handle, in)
	if err != nil {
		return nil, err
	}
	var p struct{ Phone, ID string }
	_ = json.Unmarshal(in, &p)
	if err := a.elders.RemoveReminder(e.Phone, p.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

func runElderScheduleResume(_ context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	e, err := a.elderOwnedBy(tc.handle, in)
	if err != nil {
		return nil, err
	}
	var p struct{ Phone, ID string }
	_ = json.Unmarshal(in, &p)
	if err := a.elders.ResumeReminder(e.Phone, p.ID); err != nil {
		return nil, err
	}
	return map[string]any{"ok": true}, nil
}

// elderOwnedBy loads the elder named by the "phone" field of in and makes
// sure handle is actually one of her helpers before letting a tool touch
// her schedule or consents.
func (a *Agent) elderOwnedBy(handle string, in json.RawMessage) (elder.Elder, error) {
	if a.elders == nil {
		return elder.Elder{}, errors.New("[internal note — do not quote, reply in the user's language] elder mode is disabled")
	}
	var p struct{ Phone string }
	if err := json.Unmarshal(in, &p); err != nil {
		return elder.Elder{}, err
	}
	e, ok := a.elders.FindByPhone(p.Phone)
	if !ok {
		return elder.Elder{}, errors.New("[internal note — do not quote, reply in the user's language] profile not found")
	}
	if !slices.ContainsFunc(e.Helpers, func(h elder.Helper) bool { return h.Handle == handle }) {
		return elder.Elder{}, errors.New("[internal note — do not quote, reply in the user's language] this is not your profile")
	}
	return e, nil
}

func runCallRelative(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.elder == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] call_relative is only available in elder mode")
	}
	var p struct{ Who, Reason string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	who := strings.TrimSpace(p.Who)
	i := slices.IndexFunc(tc.elder.Helpers, func(h elder.Helper) bool {
		return strings.Contains(strings.ToLower(h.Name), strings.ToLower(who)) || strings.Contains(strings.ToLower(who), strings.ToLower(h.Name))
	})
	if i < 0 {
		return nil, fmt.Errorf("[internal note — do not quote, reply in the user's language] couldn't find %q among relatives — clarify the name", who)
	}
	helper := tc.elder.Helpers[i]
	text := fmt.Sprintf("📞 %s просит, чтобы вы ей позвонили.", tc.elder.Name)
	if p.Reason != "" {
		text += " Причина: " + strings.TrimSpace(p.Reason)
	}
	if a.notifyHelpers == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] couldn't message the relative — try later")
	}
	if err := a.notifyHelpers(ctx, []string{helper.Handle}, text); err != nil {
		return nil, err
	}
	return map[string]any{"notified": helper.Name}, nil
}

// runElderRevoke lets the elder herself turn off one consent area mid-
// conversation ("не рассказывай им" / "перестань звонить"). Helpers always
// hear that something was turned off, with no reason and no content — see
// docs/architecture/elder.md.
func runElderRevoke(ctx context.Context, a *Agent, tc toolCtx, in json.RawMessage) (any, error) {
	if tc.elder == nil {
		return nil, errors.New("[internal note — do not quote, reply in the user's language] elder_revoke is only available in conversation with an elder")
	}
	var p struct{ Area string }
	if err := json.Unmarshal(in, &p); err != nil {
		return nil, err
	}
	switch p.Area {
	case elder.AreaHelp, elder.AreaAlerts, elder.AreaDigest:
	default:
		return nil, fmt.Errorf("unknown area %q", p.Area)
	}
	if err := a.elders.SetConsentArea(tc.elder.Phone, p.Area, false, a.now()); err != nil {
		return nil, err
	}
	a.tellHelpers(ctx, *tc.elder, fmt.Sprintf("%s попросила(ал) отключить: %s. Причину и подробности разговора она(он) не называла(ал).",
		tc.elder.Name, elderAreaLabel(p.Area)))
	return map[string]any{"ok": true}, nil
}

func elderAreaLabel(area string) string {
	switch area {
	case elder.AreaHelp:
		return "звонки и помощь"
	case elder.AreaAlerts:
		return "уведомления о подозрительных звонках и самочувствии"
	case elder.AreaDigest:
		return "вечерний итог дня"
	default:
		return area
	}
}
