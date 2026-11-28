package voice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/outreach"
)

// «Повиси на линии за меня» (задача 15): Ziz dials a call centre, walks the
// IVR menu with DTMF, waits out the queue in silence, and the moment a live
// operator answers it phones the person and bridges the two legs together.
// The Realtime model is the ears (menu prompts, operator speech) and the
// finger (press); holdGate keeps it cheap through an hour of hold music;
// bridge.go takes over once two humans are on the line.

const (
	defaultHoldMax    = 60 * time.Minute
	holdPersonRing    = 30 * time.Second // how long the person's phone rings before we apologise to the operator
	holdQueueProgress = 5 * time.Minute  // how often to report «всё ещё в очереди»
	holdBalanceEvery  = 10 * time.Minute // re-check the Zadarma balance while waiting
)

// Hold outcome statuses (HoldEvent.Status of the final "done" event).
const (
	HoldConnected      = "connected"        // bridged; the conversation happened
	HoldPersonNoAnswer = "person_no_answer" // operator answered, the person didn't pick up
	HoldGaveUp         = "gave_up"          // the model gave up (dead-end menu, «перезвоните позже»)
	HoldNoAnswer       = "no_answer"        // the call centre didn't answer at all
	HoldDropped        = "dropped"          // the call centre hung up before an operator
	HoldTimeout        = "timeout"          // ZIZ_HOLD_MAX ran out
	HoldFailed         = "failed"           // technical failure (SIP, model, balance)
)

// HoldRequest is one «дозвонись и соедини» job.
type HoldRequest struct {
	NoCommitments bool   // server-asserted nonbinding direct call
	Owner         string // person's handle, for the result
	Business      string // «Kaspi»
	Phone         string // call centre number, +7…
	Goal          string // «поговорить с оператором про блокировку карты»
	MyPhone       string // the person's own number — dialled when an operator answers
	OnBehalf      string // the person's name, the only personal detail the model may say
	Ref           string // opaque correlation id (the hold task's id), round-tripped in events
}

// HoldEvent is one progress step. Stage is one of: dialing, answered, menu,
// waiting, operator, connecting, bridged, done. The final event always has
// Stage == "done" with Status set.
type HoldEvent struct {
	Stage      string
	Detail     string        // pressed digits for menu; the summary for done
	Status     string        // done only: Hold* constant
	Waited     time.Duration // elapsed since dialing
	Transcript []Line        // done only: what was heard/said before the bridge
}

// StartHold places the hold call in the background; onEvent receives
// progress and, last, the "done" event. In test mode the call centre number
// is redirected to TestTo.
func (s *Service) StartHold(ctx context.Context, req HoldRequest, onEvent func(HoldRequest, HoldEvent)) (target string, err error) {
	if s == nil || !s.Direct {
		return "", errors.New("[internal note — do not quote, reply in the user's language] direct voice calls are disabled")
	}
	if !req.NoCommitments {
		return "", errors.New("[internal note — do not quote, reply in the user's language] this call requires filtered mode")
	}
	if err := s.Enabled(); err != nil {
		return "", err
	}
	if digits(req.Phone) == "" {
		return "", errors.New("нужен номер колл-центра в формате +7…")
	}
	if digits(req.MyPhone) == "" {
		return "", errors.New("нужен номер человека (set_my_phone), чтобы соединить его с оператором")
	}
	target = s.holdTarget(req.Phone)
	select {
	case s.slots <- struct{}{}:
	default:
		return "", errors.New("уже идёт звонок — дождись его конца")
	}
	go func() {
		defer func() { <-s.slots }()
		s.holdCall(ctx, req, target, func(e HoldEvent) { onEvent(req, e) })
	}()
	return target, nil
}

// holdTarget never permits an exception to the test destination.
func (s *Service) holdTarget(phone string) string {
	if s.Mode == ModeLive {
		return phone
	}
	if s.Mode == ModeTest {
		return outreach.NormalizePhone(s.TestTo)
	}
	return ""
}

func (s *Service) holdCall(ctx context.Context, req HoldRequest, target string, emit func(HoldEvent)) {
	start := time.Now()
	log := s.Log.With("component", "hold_call")
	done := func(status, summary string, transcript []Line) {
		log.Info("hold: done", "status", status, "waited", time.Since(start).Round(time.Second))
		emit(HoldEvent{Stage: "done", Status: status, Detail: summary, Waited: time.Since(start).Round(time.Second), Transcript: transcript})
	}
	if err := s.checkBalance(ctx); err != nil {
		done(HoldFailed, err.Error(), nil)
		return
	}
	holdMax := s.HoldMax
	if holdMax <= 0 {
		holdMax = defaultHoldMax
	}
	ctx, cancel := context.WithTimeout(ctx, holdMax)
	defer cancel()

	// the SIP socket outlives ctx a little: cancelling the hold must still
	// let the goodbyes (BYE) out before the socket closes
	sockCtx, sockCancel := context.WithCancel(context.Background())
	defer sockCancel()
	sipc, err := openSIP(sockCtx, s.Acc, log)
	if err != nil {
		done(HoldFailed, "телефония недоступна: "+err.Error(), nil)
		return
	}
	defer sipc.close()
	rtpConn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		done(HoldFailed, err.Error(), nil)
		return
	}
	defer rtpConn.Close()
	media := publicAddr(rtpConn, s.Acc.STUN, sipc.server, log)

	// the model first (it just waits), so not a second of the menu is missed
	cfg := s.RT
	cfg.Instructions = holdInstructions(req, time.Now())
	cfg.Tools = []map[string]any{pressTool, humanAnsweredTool, giveUpTool}
	rt, err := dialRealtime(ctx, cfg, 0)
	if err != nil {
		done(HoldFailed, "голосовая модель недоступна: "+err.Error(), nil)
		return
	}
	defer rt.Close()

	emit(HoldEvent{Stage: "dialing"})
	log.Info("hold: dialing")
	d, err := sipc.invite(ctx, DialString(target, s.DialFormat), offerSDP(media.IP.String(), media.Port, fmt.Sprint(time.Now().Unix())),
		ringTimeout, func() { log.Info("hold: ringing") })
	if err != nil {
		var ce *CallError
		if errors.As(err, &ce) {
			done(HoldNoAnswer, ce.Human(), nil)
			return
		}
		done(HoldFailed, err.Error(), nil)
		return
	}
	log.Info("hold: answered")

	ip, port, pt, err := answerSDP(d.answer)
	if err != nil {
		d.bye()
		done(HoldFailed, err.Error(), nil)
		return
	}
	if pt != 0 {
		if err := rt.SetCodec(pt); err != nil {
			d.bye()
			done(HoldFailed, "голосовая модель: "+err.Error(), nil)
			return
		}
	}
	emit(HoldEvent{Stage: "answered", Waited: time.Since(start).Round(time.Second)})

	line := newRTP(rtpConn, &net.UDPAddr{IP: net.ParseIP(ip), Port: port}, pt, nil)
	line.dtmfPT = dtmfPayloadType(d.answer)
	gate := &holdGate{}
	line.SetSink(func(b []byte) {
		if gate.feed(b, pt) {
			_ = rt.Audio(b)
		}
	})
	go line.Run(ctx)

	s.holdLoop(ctx, req, d, rt, line, log, emit, done, start)
}

// personLeg is the second call — to the person themselves — dialled once an
// operator answers. It has its own SIP socket, so its dialog's messages
// never interleave with the call-centre leg's.
type personLeg struct {
	d          *dialog
	sipc       *sipConn
	conn       *net.UDPConn
	media      *rtpSession
	sockCancel context.CancelFunc
	err        error
}

func (s *Service) dialPerson(ctx context.Context, target string, log *slog.Logger) *personLeg {
	if target == "" {
		return &personLeg{err: errors.New("звонки выключены или тестовый номер неверен")}
	}
	// own socket lifetime (see holdCall): BYE must still go out after the
	// hold's context is cancelled
	sockCtx, sockCancel := context.WithCancel(context.Background())
	fail := func(err error) *personLeg {
		sockCancel()
		return &personLeg{err: err}
	}
	sipc, err := openSIP(sockCtx, s.Acc, log)
	if err != nil {
		return fail(err)
	}
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		sipc.close()
		return fail(err)
	}
	media := publicAddr(conn, s.Acc.STUN, sipc.server, log)
	d, err := sipc.invite(ctx, DialString(target, s.DialFormat), offerSDP(media.IP.String(), media.Port, fmt.Sprint(time.Now().Unix())),
		holdPersonRing, nil)
	if err != nil {
		conn.Close()
		sipc.close()
		return fail(err)
	}
	ip, port, pt, err := answerSDP(d.answer)
	if err != nil {
		d.bye()
		conn.Close()
		sipc.close()
		return fail(err)
	}
	return &personLeg{d: d, sipc: sipc, conn: conn, sockCancel: sockCancel,
		media: newRTP(conn, &net.UDPAddr{IP: net.ParseIP(ip), Port: port}, pt, nil)}
}

func (p *personLeg) close() {
	if p.conn != nil {
		p.conn.Close()
	}
	if p.sipc != nil {
		p.sipc.close()
	}
	if p.sockCancel != nil {
		p.sockCancel()
	}
}

// holdLoop drives the call until it resolves: menu presses and give-ups come
// from the model, the queue is waited out behind holdGate, a live operator
// triggers the person leg and the bridge, and either side hanging up ends it.
func (s *Service) holdLoop(ctx context.Context, req HoldRequest, d *dialog, rt *realtime, line *rtpSession,
	log *slog.Logger, emit func(HoldEvent), done func(string, string, []Line), start time.Time) {

	events := rt.Events(ctx)
	progress := time.NewTicker(holdQueueProgress)
	defer progress.Stop()
	balance := time.NewTicker(holdBalanceEvery)
	defer balance.Stop()

	var transcript []Line
	var person *personLeg
	personCh := make(chan *personLeg, 1)
	var personIn <-chan *sipMsg // nil until the person leg exists
	var hangupAt <-chan time.Time
	connecting, bridged, personFailed := false, false, false
	giveUpStatus, giveUpSummary := HoldGaveUp, ""

	cleanup := func() {
		if person != nil {
			person.d.bye()
			person.close()
		}
		d.bye()
	}

	for {
		select {
		case <-ctx.Done():
			cleanup()
			if bridged {
				done(HoldConnected, "соединил с оператором; разговор дошёл до лимита времени", transcript)
			} else {
				done(HoldTimeout, "оператор так и не ответил за отведённое время", transcript)
			}
			return

		case <-hangupAt: // the model said its goodbye; let the audio drain
			if line.Pending() > 0 {
				hangupAt = time.After(200 * time.Millisecond)
				continue
			}
			time.Sleep(600 * time.Millisecond)
			cleanup()
			done(giveUpStatus, giveUpSummary, transcript)
			return

		case <-progress.C:
			if !bridged && !connecting {
				emit(HoldEvent{Stage: "waiting", Waited: time.Since(start).Round(time.Minute)})
			}

		case <-balance.C:
			if bridged {
				continue
			}
			if err := s.checkBalance(ctx); err != nil {
				cleanup()
				done(HoldFailed, err.Error(), transcript)
				return
			}

		case m, ok := <-d.s.in:
			if !ok {
				cleanup()
				done(HoldFailed, "телефония оборвалась", transcript)
				return
			}
			if m.IsRequest() && d.handleRequest(m) {
				log.Info("hold: call centre hung up")
				if bridged {
					if person != nil {
						person.d.bye()
						person.close()
					}
					done(HoldConnected, "соединил с оператором; разговор завершён", transcript)
				} else {
					done(HoldDropped, "на той стороне повесили трубку до оператора", transcript)
				}
				return
			}

		case m, ok := <-personIn:
			if !ok {
				continue
			}
			if m.IsRequest() && person != nil && person.d.handleRequest(m) {
				log.Info("hold: person hung up")
				d.bye()
				person.close()
				done(HoldConnected, "соединил с оператором; разговор завершён", transcript)
				return
			}

		case p := <-personCh:
			connecting = false
			if p.err != nil {
				log.Info("hold: person did not answer", "err", p.err)
				personFailed = true
				_ = rt.UserText("[Клиент не взял трубку за 30 секунд. Извинись перед оператором, спроси, можно ли перезвонить "+
					"на этот же номер, попрощайся и вызови give_up.]", true)
				continue
			}
			person = p
			personIn = p.sipc.in
			bridgeAudio(line, p.media)
			go p.media.Run(ctx)
			bridged = true
			rt.Close() // the model is out: two humans are talking, Ziz doesn't listen in
			events = nil
			emit(HoldEvent{Stage: "bridged", Waited: time.Since(start).Round(time.Second)})
			log.Info("hold: bridged")

		case e, ok := <-events:
			if !ok {
				if bridged {
					events = nil
					continue
				}
				cleanup()
				done(HoldFailed, "голосовая модель отключилась", transcript)
				return
			}
			switch e.Type {
			case "response.output_audio.delta", "response.audio.delta":
				if b, err := base64.StdEncoding.DecodeString(e.Delta); err == nil {
					line.Play(b)
				}
			case "input_audio_buffer.speech_started":
				line.Flush()
			case "conversation.item.input_audio_transcription.completed":
				if t := strings.TrimSpace(e.Transcript); t != "" {
					transcript = append(transcript, Line{"them", t})
					log.Info("hold: them", "len", len(t))
				}
			case "response.output_audio_transcript.done", "response.audio_transcript.done":
				if t := strings.TrimSpace(e.Transcript); t != "" {
					transcript = append(transcript, Line{"ziz", t})
					log.Info("hold: ziz", "len", len(t))
				}
			case "response.function_call_arguments.done":
				switch e.Name {
				case "press":
					var p struct{ Digits string }
					_ = json.Unmarshal([]byte(e.Arguments), &p)
					digits := cleanDigits(p.Digits)
					log.Info("hold: press")
					line.SendDigits(digits)
					emit(HoldEvent{Stage: "menu", Detail: digits, Waited: time.Since(start).Round(time.Second)})
					_ = rt.ToolResult(e.CallID, `{"ok":true}`, false)
				case "human_answered":
					_ = rt.ToolResult(e.CallID, `{"ok":true,"note":"набираю клиента; если оператор что-то спросит — попроси секунду подождать"}`, false)
					if connecting || bridged {
						continue
					}
					connecting = true
					emit(HoldEvent{Stage: "operator", Waited: time.Since(start).Round(time.Second)})
					emit(HoldEvent{Stage: "connecting", Waited: time.Since(start).Round(time.Second)})
					log.Info("hold: operator answered, dialing person")
					go func() { personCh <- s.dialPerson(ctx, s.holdTarget(req.MyPhone), log) }()
				case "give_up":
					var p struct{ Reason string }
					_ = json.Unmarshal([]byte(e.Arguments), &p)
					giveUpSummary = strings.TrimSpace(p.Reason)
					if personFailed {
						giveUpStatus = HoldPersonNoAnswer
						if giveUpSummary == "" {
							giveUpSummary = "оператор ответил, но ты не взял трубку"
						}
					}
					_ = rt.ToolResult(e.CallID, `{"ok":true}`, false)
					hangupAt = time.After(300 * time.Millisecond)
				default:
					_ = rt.ToolResult(e.CallID, `{"error":"unknown tool"}`, false)
				}
			case "error":
				log.Warn("hold: model error")
			}
		}
	}
}

var pressTool = map[string]any{
	"type": "function", "name": "press",
	"description": "Нажать цифры в тональном режиме (DTMF) — выбрать пункт голосового меню. Нажимай один выбор за раз и жди реакции меню.",
	"parameters": map[string]any{
		"type": "object", "required": []string{"digits"},
		"properties": map[string]any{"digits": map[string]any{"type": "string", "description": "цифры/*/# подряд, без пробелов, например \"2\" или \"21#\""}},
	},
}

var humanAnsweredTool = map[string]any{
	"type": "function", "name": "human_answered",
	"description": "Ответил живой человек (оператор), а не запись — СНАЧАЛА скажи «Секунду, соединяю с клиентом», потом вызови. " +
		"Также вызывай, если меню требует ИИН, номер карты, счёта или кодовое слово — их вводит только сам клиент.",
	"parameters": map[string]any{"type": "object", "properties": map[string]any{}},
}

var giveUpTool = map[string]any{
	"type": "function", "name": "give_up",
	"description": "Дозвониться до оператора невозможно (меню зациклилось, «перезвоните позже», автоответчик без очереди) или звонок пора " +
		"завершить. Попрощайся, если тебя слышат, и вызови с причиной.",
	"parameters": map[string]any{
		"type": "object", "required": []string{"reason"},
		"properties": map[string]any{"reason": map[string]any{"type": "string", "description": "что произошло, одной фразой"}},
	},
}

func holdInstructions(r HoldRequest, now time.Time) string {
	who := r.OnBehalf
	if who == "" {
		who = "клиента"
	}
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Ты позвонил в колл-центр «%s» по поручению %s и слушаешь линию за него.
Сейчас %s. Цель: %s — дождаться живого оператора и соединить его с клиентом.

Правила:
- Сначала молча слушай. Голосовое меню — выбери пункт, ведущий к цели (обычно «соединить с оператором»), и вызови press с цифрами.
  Один выбор за раз, потом жди реакции меню.
- Музыка или записанные объявления («ваш звонок очень важен») — это очередь: молчи и ничего не вызывай, просто жди.
- Если меню или робот просит ввести ИИН, номер карты, счёта или кодовое слово — НИКОГДА не вводи: вызови human_answered,
  дальше решает сам клиент.
- Ответил живой человек — скажи: «Здравствуйте! Секунду, соединяю с клиентом» и сразу вызови human_answered.
- Спросят, клиент ли ты, — честно: ты голосовой помощник клиента и сейчас соединишь с ним самим.
- Никаких данных клиента не называй: ни ИИН, ни карт, ни адресов. Можно только имя (%s).
- Тупик (меню зациклилось, «перезвоните позже», автоответчик без очереди) — попрощайся, если тебя слышат, и вызови give_up с причиной.
- После сообщения, что клиент не взял трубку: извинись перед оператором, спроси, можно ли перезвонить на этот же номер,
  попрощайся и вызови give_up.`,
		r.Business, who, now.Format("Monday 02.01.2006 15:04"), r.Goal, who)
}
