package voice

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/rauan/ziz/internal/elder"
)

// Elder mode (задача 19): a person calling from (or called on) a phone
// number in elder.Store gets a slower, simpler, bilingual voice persona.
// ask_ziz still bridges to the real Ziz (Service.Assistant → agent.Handle,
// keyed by the elder's phone as her chat handle) — the anti-fraud and
// emergency short-circuits live there (internal/agent/elder.go), not here,
// so they fire the same way whether she called in or Ziz called her.

// elderIncomingInstructions is used when she calls the Ziz number herself.
func elderIncomingInstructions(e elder.Elder, now time.Time) string {
	lang := elderLanguageLine(e)
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Тебе позвонил(а) %s на номер Ziz — она(он) в режиме «для старших»: говорит
медленно, простыми словами, без смартфона. Сейчас %s.

Как говорить:
- Поздоровайся тепло, по имени: «%s, здравствуйте! Это Ziz.»
%s
- Говори медленно, короткими фразами, по одной мысли за раз. Без иностранных и технических слов.
- Что бы она(он) ни попросила(ал) — запись, напоминание, позвать близкого, вопрос, или просьба больше не звонить / не
  рассказывать близким — вызови ask_ziz с тем, что сказали, своими словами, и озвучь ответ разговорно и просто, не как
  чтение текста.
- После каждого шага переспроси и подтверди вслух.
- Если собеседник говорит, что ей(ему) плохо, или просит код из СМС, перевести деньги кому-то незнакомому, назвать данные
  карты — ask_ziz сам ответит правильно (это обрабатывается отдельно и надёжно); просто озвучь то, что он вернёт, и не
  предлагай ничего другого сама(сам).
- Попрощайся и вызови end_call с коротким summary.`,
		e.Name, now.Format("Monday 02.01.2006 15:04"), e.Name, lang)
}

// elderCallInstructions is used when Ziz itself calls her with a scheduled
// reminder (Reminder.Text, e.g. «вечерние таблетки»).
func elderCallInstructions(reminderText string, e elder.Elder, now time.Time) string {
	lang := elderLanguageLine(e)
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Ты сам звонишь %s напомнить: %s. Сейчас %s. Она(он) в режиме «для старших» —
говори медленно, простыми словами, без смартфона.

Как говорить:
- Поздоровайся тепло, по имени, и сразу скажи, о чём напоминаешь: «%s, здравствуйте! Это Ziz. Напоминаю: %s.»
%s
- Короткими фразами, по одной мысли за раз.
- Если она(он) хочет что-то ещё (записаться, позвать близкого, вопрос) — вызови ask_ziz с тем, что сказали, своими словами, и
  озвучь ответ просто и разговорно.
- Если не отвечает по существу или не узнаёт тебя — не настаивай, попрощайся вежливо (это тоже важно сказать в summary).
- Попрощайся и вызови end_call с коротким summary: ответила ли, что сказала.`,
		e.Name, reminderText, now.Format("Monday 02.01.2006 15:04"), e.Name, reminderText, lang)
}

// elderConsentInstructions is used for the one-off outbound call that asks
// an elder's own explicit yes/no to each of the three consent areas
// (elder_add, elder_recheck_consent) — a "да" to one never implies the
// others, see elder.AreaHelp/AreaAlerts/AreaDigest.
func elderConsentInstructions(e elder.Elder, helperName string, now time.Time) string {
	lang := elderLanguageLine(e)
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Тебя попросил %s — звонишь познакомиться с %s и спросить три отдельных согласия.
Сейчас %s. Говори медленно, просто, тепло — это пожилой человек, который слышит тебя первый раз. Задавай вопросы по одному,
дожидайся ясного ответа да/нет на каждый, прежде чем перейти к следующему, и записывай каждый ответ сразу через
set_consent_answer (area: "help" / "alerts" / "digest") — не жди, пока будут заданы все три.

Как говорить:
- Представься: «%s, здравствуйте! Меня зовут Ziz, я помощник. %s попросил(а) меня познакомиться с вами.»
%s
- Вопрос 1 (area="help"): «Можно я буду вам помогать по телефону — записывать к врачу, напоминать о делах, звонить %s, если
  нужно?» Дождись да/нет, сразу вызови set_consent_answer(area="help", consent=...).
- Вопрос 2 (area="alerts"): «Если мне покажется, что кто-то пытается вас обмануть по телефону, или вам станет плохо — можно
  сразу сообщить об этом %s? Только то, что это случилось, и когда — без подробностей разговора.» Дождись да/нет, вызови
  set_consent_answer(area="alerts", consent=...).
- Вопрос 3 (area="digest"): «А можно %s вечером коротко рассказывать, как прошёл день — например, что напомнил и ответили
  ли вы?» Дождись да/нет, вызови set_consent_answer(area="digest", consent=...).
- Если не поняла(л) вопрос — переспроси проще, не пропускай вопрос и не угадывай ответ сама(сам).
- Поблагодари, попрощайся и вызови end_consent_call.`,
		helperName, e.Name, now.Format("Monday 02.01.2006 15:04"), e.Name, helperName, lang, helperName, helperName, helperName)
}

func elderLanguageLine(e elder.Elder) string {
	if e.Language == "kk" {
		return "- Говори по-казахски."
	}
	return "- Говори по-русски; перейди на казахский, только если собеседник сам заговорит по-казахски."
}

var consentAnswerTool = map[string]any{
	"type": "function", "name": "set_consent_answer",
	"description": "Записать её ответ да/нет на ОДИН из трёх отдельных вопросов согласия. Вызывай сразу после каждого ответа, " +
		"прежде чем переходить к следующему вопросу.",
	"parameters": map[string]any{
		"type": "object", "required": []string{"area", "consent"},
		"properties": map[string]any{
			"area":    map[string]any{"type": "string", "enum": []string{elder.AreaHelp, elder.AreaAlerts, elder.AreaDigest}},
			"consent": map[string]any{"type": "boolean"},
		},
	},
}

var endConsentCallTool = map[string]any{
	"type": "function", "name": "end_consent_call",
	"description": "Завершить звонок после того, как заданы все три вопроса (или человек явно отказался продолжать).",
	"parameters":   map[string]any{"type": "object"},
}

// consentAnswerToolHandler records each yes/no into outcome.ConsentAnswers
// as it comes in (set_consent_answer may be called up to three times) and
// ends the call on end_consent_call — there is nothing else this call can do.
func consentAnswerToolHandler(outcome *toolOutcome) toolHandler {
	return func(_ context.Context, _, name, args string) (string, bool, bool) {
		switch name {
		case "set_consent_answer":
			var p struct {
				Area    string
				Consent bool
			}
			_ = json.Unmarshal([]byte(args), &p)
			switch p.Area {
			case elder.AreaHelp, elder.AreaAlerts, elder.AreaDigest:
			default:
				return `{"error":"unknown area"}`, false, false
			}
			if outcome.ConsentAnswers == nil {
				outcome.ConsentAnswers = map[string]bool{}
			}
			outcome.ConsentAnswers[p.Area] = p.Consent
			return `{"ok":true}`, false, false
		case "end_consent_call":
			outcome.Status = "done"
			return `{"ok":true}`, true, false
		default:
			return `{"error":"unknown tool"}`, false, false
		}
	}
}

// elderIdentifyFromCaller is a tiny helper so incoming.go reads cleanly:
// it only returns a usable result when the profile has elder.AreaHelp
// consent — an unconsented elder is treated as a stranger, same as anyone
// else Ziz doesn't recognise yet.
func elderIdentifyFromCaller(identify func(string) (elder.Elder, bool), from string) (elder.Elder, bool) {
	if identify == nil {
		return elder.Elder{}, false
	}
	e, ok := identify(from)
	if !ok || !e.ConsentHelp {
		return elder.Elder{}, false
	}
	return e, true
}
