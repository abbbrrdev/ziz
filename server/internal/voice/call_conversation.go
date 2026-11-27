package voice

// The conversation loop and tool-call handling for an in-progress call —
// what happens once Service.call has dialled and the realtime model is
// connected. Split out of call.go, which places/orchestrates the call
// itself.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"
)

// toolOutcome accumulates what a realtime function call decided — set by
// onTool, read back by the caller of converse once it returns (converse
// itself only returns the parts it owns directly: transcript, duration).
type toolOutcome struct {
	Status, Summary, StartsAt, Address string
	People                             int
	ConsentAnswers                     map[string]bool // elder consent call only, see consentAnswerToolHandler
}

// toolHandler reacts to one function call from the realtime model: output is
// the function_call_output to send back, hangup asks converse to end the
// call shortly after, speak asks the model to say something right away
// (otherwise it stays silent until it decides to speak on its own).
type toolHandler func(ctx context.Context, callID, name, args string) (output string, hangup, speak bool)

// finishToolHandler is the tool set for business calls (call_business):
// just finish_call, parsed into outcome.
func finishToolHandler(outcome *toolOutcome) toolHandler {
	return func(_ context.Context, _, name, args string) (string, bool, bool) {
		if name != "finish_call" {
			return `{"error":"unknown tool"}`, false, false
		}
		var p struct {
			Status, Summary, Address string
			StartsAt                 string `json:"starts_at"`
			People                   int
		}
		_ = json.Unmarshal([]byte(args), &p)
		outcome.Status, outcome.Summary = p.Status, strings.TrimSpace(p.Summary)
		outcome.StartsAt, outcome.Address, outcome.People = strings.TrimSpace(p.StartsAt), strings.TrimSpace(p.Address), p.People
		return `{"ok":true}`, true, false
	}
}

// assistToolHandler is the tool set for talking to a known person by voice
// (call_me, and incoming calls once identified): ask_ziz bridges to the real
// Ziz (agent.Handle, via Service.Assistant) and end_call hangs up.
func (s *Service) assistToolHandler(owner string, outcome *toolOutcome) toolHandler {
	return func(ctx context.Context, _, name, args string) (string, bool, bool) {
		switch name {
		case "ask_ziz":
			var p struct{ Request string }
			_ = json.Unmarshal([]byte(args), &p)
			if s.Assistant == nil {
				return `{"error":"ziz is unavailable right now"}`, false, true
			}
			reply, err := s.Assistant(ctx, owner, p.Request)
			if err != nil {
				s.Log.Warn("call: ask_ziz", "owner", owner, "err", err)
				return `{"error":"не получилось спросить Ziz, скажи, что перезвонишь"}`, false, true
			}
			b, _ := json.Marshal(map[string]string{"reply": reply})
			return string(b), false, true
		case "end_call":
			var p struct{ Summary string }
			_ = json.Unmarshal([]byte(args), &p)
			outcome.Status, outcome.Summary = "done", strings.TrimSpace(p.Summary)
			return `{"ok":true}`, true, false
		default:
			return `{"error":"unknown tool"}`, false, false
		}
	}
}

var askZizTool = map[string]any{
	"type": "function", "name": "ask_ziz",
	"description": "Передать настоящему Ziz (текстовому мозгу) то, что попросил человек — бронь, напоминание, вопрос, погода, что угодно, " +
		"что умеет Ziz в чате. Возвращает ответ словами — скажи его собеседнику разговорно, не как чтение текста. " +
		"Долгие дела Ziz сделает в фоне и напишет в чат сам — скажи человеку, что увидит это в Telegram/WhatsApp.",
	"parameters": map[string]any{
		"type": "object", "required": []string{"request"},
		"properties": map[string]any{"request": map[string]any{"type": "string", "description": "что сказал человек, своими словами"}},
	},
}

var endCallTool = map[string]any{
	"type": "function", "name": "end_call",
	"description": "Завершить звонок. Вызывай ПОСЛЕ того, как попрощался.",
	"parameters": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"summary": map[string]any{"type": "string", "description": "коротко, о чём был звонок и чем закончился, для памяти"},
		},
	},
}

// converse runs the conversation until the model finishes the call, the
// other side hangs up or time runs out. in is this call's stream of SIP
// messages — the caller's own connection (d.s.in) for an outbound call, or a
// per-call channel fed by the shared listener for an incoming one (see
// Service.Listen), since that connection is read by many calls at once.
func (s *Service) converse(ctx context.Context, d *dialog, in <-chan *sipMsg, rt *realtime, media *rtpSession, log *slog.Logger, onTool toolHandler) (res Result) {
	events := rt.Events(ctx)
	answered := time.Now()
	modelEvents := map[string]int{}
	defer func() { log.Info("call: model events", "counts", fmt.Sprint(modelEvents)) }()
	greet := time.NewTimer(2500 * time.Millisecond) // the model hasn't started talking 2.5 s after pickup → it starts
	defer greet.Stop()
	modelTalking := false
	var hangupAt <-chan time.Time
	weHangUp := func() { d.bye() }

	for {
		select {
		case <-ctx.Done():
			if res.Status == "" {
				res.Summary = "звонок затянулся — я его завершил"
			}
			weHangUp()
			return res

		case <-hangupAt: // the model said goodbye; let the audio play out, then hang up
			if media.Pending() > 0 {
				hangupAt = time.After(200 * time.Millisecond)
				continue
			}
			time.Sleep(600 * time.Millisecond)
			weHangUp()
			return res

		case <-greet.C:
			if !modelTalking {
				log.Debug("call: greeting first")
				_ = rt.Respond()
			}

		case m, ok := <-in:
			if !ok {
				return res
			}
			if m.IsRequest() {
				if d.handleRequest(m) {
					log.Info("call: they hung up", "after_answer", time.Since(answered).Round(100*time.Millisecond), "q850", m.Get("Reason"))
					return res
				}
			} else if m.Status >= 200 && m.Status < 300 {
				if _, method := m.CSeq(); method == "INVITE" {
					_ = d.s.send(d.ack(m)) // our ACK was lost
				}
			}

		case e, ok := <-events:
			if !ok {
				log.Warn("call: model connection closed")
				weHangUp()
				return res
			}
			if !strings.HasSuffix(e.Type, ".delta") || modelEvents[e.Type] == 0 {
				log.Debug("call: model event", "type", e.Type)
			}
			modelEvents[e.Type]++
			switch e.Type {
			case "response.created":
				modelTalking = true
			case "response.output_audio.delta", "response.audio.delta":
				modelTalking = true
				if b, err := base64.StdEncoding.DecodeString(e.Delta); err == nil {
					media.Play(b)
				}
			case "input_audio_buffer.speech_started":
				media.Flush() // they talk over us: stop speaking
			case "conversation.item.input_audio_transcription.completed":
				if t := strings.TrimSpace(e.Transcript); t != "" {
					res.Transcript = append(res.Transcript, Line{"them", t})
					log.Info("call: them", "len", len(t))
				}
			case "response.output_audio_transcript.done", "response.audio_transcript.done":
				if t := strings.TrimSpace(e.Transcript); t != "" {
					res.Transcript = append(res.Transcript, Line{"ziz", t})
					log.Info("call: ziz", "len", len(t))
				}
			case "response.function_call_arguments.done":
				output, hangup, speak := onTool(ctx, e.CallID, e.Name, e.Arguments)
				_ = rt.ToolResult(e.CallID, output, speak)
				if hangup {
					hangupAt = time.After(300 * time.Millisecond)
				}
			case "error":
				log.Warn("call: model error", "error", string(e.Error))
			case "session.updated":
				log.Info("call: model ready")
			}
		}
	}
}

var finishTool = map[string]any{
	"type": "function",
	"name": "finish_call",
	"description": "Завершить звонок. Вызывай ПОСЛЕ того, как попрощался. " +
		"confirmed — бронь/запись подтверждена; declined — отказали (нет мест, не работают); " +
		"needs_decision — нужен ответ клиента (другое время вне допустимого, депозит, предоплата, условия); " +
		"no_answer — автоответчик, голосовое меню без оператора, не туда попал.",
	"parameters": map[string]any{
		"type": "object",
		"properties": map[string]any{
			"status":  map[string]any{"type": "string", "enum": []string{"confirmed", "declined", "needs_decision", "no_answer"}},
			"summary": map[string]any{"type": "string", "description": "итог для клиента одной-двумя фразами: что договорились, на какое время и имя, условия"},
			"starts_at": map[string]any{"type": "string",
				"description": "только если status=confirmed и договорились о конкретном времени: «YYYY-MM-DD HH:MM» по местному времени — для записи в календарь клиента"},
			"address": map[string]any{"type": "string", "description": "адрес заведения, если прозвучал или уже известен — для записи в календарь"},
			"people":  map[string]any{"type": "integer", "description": "сколько человек, если имеет значение (столик, запись)"},
		},
		"required": []string{"status", "summary"},
	},
}

func instructions(r Request, now time.Time) string {
	who := r.OnBehalf
	if who == "" {
		who = "клиента"
	}
	allowed := r.Allowed
	if allowed == "" {
		allowed = "ничего сверх цели — любые изменения уточняй у клиента"
	}
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Ты звонишь по телефону в «%s» по поручению %s.
Сейчас %s.
Цель звонка: %s.
Можно согласиться без клиента: %s.

Как говорить:
- Ты говоришь с администратором по телефону. Коротко, вежливо, на «Вы», живым разговорным языком, по одной мысли за раз.
- Язык — русский. Если отвечают по-казахски, переходи на казахский.
- Начни так: «Здравствуйте! Это Ziz, голосовой помощник. Звоню по поручению %s — …» и сразу скажи, что нужно.
- Если спрашивают, человек ли ты, — честно скажи, что ты ИИ-помощник, который звонит за клиента.
- Отвечай на уточнения (количество людей, имя, время). Номер телефона клиента не называй — если без него никак, скажи, что клиент перезвонит или напишет сам.
- Не соглашайся на то, чего нет в цели и в «можно согласиться»: другое время, депозит, предоплату, особые условия. Скажи: «Я уточню у клиента и мы вам перезвоним или напишем», запиши, что предложили.
- Никогда не называй данных карт и не обещай оплату.
- Повтори итог перед прощанием: «Итак, столик на 4 человека сегодня в 19:00 на имя Рауан, верно?»
- Попрощайся и сразу вызови finish_call. Если подтвердили конкретное время — передай его в starts_at (YYYY-MM-DD HH:MM по местному
  времени, сегодня — %s) и адрес заведения в address, если он прозвучал или уже известен: это попадёт в календарь клиента.
  Если попал на автоответчик или голосовое меню без живого человека — вызови finish_call со статусом no_answer, ничего не наговаривая.`,
		r.Business, who, now.Format("Monday 02.01.2006 15:04"), r.Purpose, allowed, who, now.Format(time.DateOnly))
}

// callMeInstructions is for call_me: Ziz calling its own person, not a
// business — warm and informal, and able to act on whatever they say via
// ask_ziz (as opposed to instructions(), which only ever finishes the call).
func callMeInstructions(r Request, now time.Time) string {
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Сейчас ты сам звонишь своему человеку по телефону (не он тебе) — ты сам попросил о звонке.
Сейчас %s. Зачем звонишь: %s.

Как говорить:
- Тон тёплый, живой, как друг, а не как при звонке в заведение. Коротко, по одной мысли за раз.
- Язык — русский, если человек не перешёл на казахский.
- Поздоровайся и сразу скажи, зачем звонишь — по существу, без долгих вступлений.
- Если человек о чём-то просит, что-то решает или отвечает на твой вопрос («да, бронируй», «нет, не надо», «перенеси на завтра») — вызови
  ask_ziz с тем, что он сказал, своими словами, и озвучь результат разговорно, не как чтение текста. Можно уточнить детали голосом перед
  этим, если неясно. Долгие дела Ziz допишет и сделает в фоне — скажи, что напишет в Telegram/WhatsApp.
- Если человек не отвечает по существу (не слышно, не время) — не настаивай, попрощайся вежливо.
- Попрощайся и вызови end_call с коротким summary — о чём был звонок и чем закончился.`,
		now.Format("Monday 02.01.2006 15:04"), r.Purpose)
}
