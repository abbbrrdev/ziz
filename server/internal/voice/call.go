// Package voice lets Ziz phone a business on a person's behalf: it dials
// through a SIP provider (Zadarma PBX extension), streams the call audio to
// the OpenAI Realtime API, which talks to the administrator, and reports the
// result. Standard library only: SIP over UDP with digest auth, STUN for the
// office NAT, RTP with G.711, a small WebSocket client.
//
// In test mode every call goes to one test number instead of the business.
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
	"sync"
	"time"

	"github.com/rauan/ziz/internal/elder"
)

const (
	ModeOff  = "off"
	ModeTest = "test"
	ModeLive = "live"

	ringTimeout = 45 * time.Second
	maxCallTime = 4 * time.Minute
)

// Request is what Ziz wants from the call.
type Request struct {
	Owner    string // person's handle, for the result
	OnBehalf string // whose name to book under, e.g. «Рауан»
	Business string
	Phone    string // +7…
	Purpose  string // «столик на 4 сегодня в 19:00»
	Allowed  string // what may be agreed without asking, e.g. «время с 18:30 до 20:00»
	Ref      string // opaque caller-supplied correlation id (e.g. a long-running task id), round-tripped to the done callback unused

	// CallMe marks a call to the person themselves (call_me), not a
	// business: a warmer tone, no finish_call — instead ask_ziz lets them
	// act on whatever they say ("да, бронируй") by asking the real Ziz, and
	// end_call hangs up. See docs/tasks/05-calls.md.
	CallMe bool

	// Elder marks a reminder call to someone in elder mode (задача 19): a
	// slower, simpler, bilingual persona instead of callMeInstructions.
	// ElderReminder is the scheduled reminder's text, e.g. «вечерние
	// таблетки» — empty means this is not an elder reminder call.
	Elder         elder.Elder
	ElderReminder string

	// ElderConsent marks the one-off outbound call that asks an elder's own
	// explicit yes/no before her profile goes live (elder_add). ElderHelper
	// is who asked, for the model to introduce by name.
	ElderConsent bool
	ElderHelper  string
}

// Assistant bridges a voice call to the real (text) Ziz: it's how a person
// talking to Ziz on the phone (call_me, or they called in) gets anything
// done — ask_ziz passes what they said here and speaks back the reply.
// Owner is the person's chat handle; ctx is the call's own context (not
// tied to one message), matching agent.Agent.Handle.
type Assistant func(ctx context.Context, owner, request string) (string, error)

// Identify maps a caller's phone number (digits, as dialled) to a known
// person's chat handle — set_my_phone is what populates this. false means a
// stranger called: Ziz introduces itself and doesn't act on anything.
type Identify func(phone string) (handle string, ok bool)

type Line struct {
	Who  string `json:"who"` // "ziz" | "them"
	Text string `json:"text"`
}

type Result struct {
	Status     string `json:"status"` // confirmed | declined | needs_decision | no_answer | failed
	Summary    string `json:"summary"`
	StartsAt   string `json:"starts_at,omitempty"` // "YYYY-MM-DD HH:MM" local time, set when status is confirmed and a specific time was agreed
	Address    string `json:"address,omitempty"`   // the business's address, if mentioned or already known
	People     int    `json:"people,omitempty"`    // party size, if relevant
	Transcript []Line `json:"transcript,omitempty"`
	// ConsentAnswers carries elder.AreaHelp/AreaAlerts/AreaDigest answers
	// from the consent call (ElderConsent) — empty for every other call.
	ConsentAnswers map[string]bool `json:"-"`
	Duration       time.Duration   `json:"-"`
	Target         string          `json:"-"` // number actually dialled
	Recording      []byte          `json:"-"` // what the other side said, WAV (only with Service.Record)
}

type Service struct {
	Mode   string
	TestTo string // +7…, required in test mode
	Acc    Account
	RT     rtConfig
	Log    *slog.Logger
	Record bool // keep the other side's audio in Result.Recording (debugging)
	// DialFormat is how the provider wants Kazakh numbers dialled:
	// "8" → 87011234567 (default; Zadarma's KZ PBX adds a country code to 7701…),
	// "7" → 77011234567, "+" → +77011234567.
	DialFormat string
	// MaxCallTime caps how long one call may run; 0 falls back to maxCallTime.
	MaxCallTime time.Duration
	// HoldMax caps a «повиси на линии» call (ZIZ_HOLD_MAX, default 60m);
	// HoldAllow lists numbers that may really be dialled in test mode
	// (ZIZ_HOLD_ALLOW) — everything else goes to TestTo. See hold.go.
	HoldMax   time.Duration
	HoldAllow []string
	// ZadarmaKey/ZadarmaSecret, if set, are checked before placing a call —
	// an empty balance refuses the call up front instead of dialling into a
	// provider rejection. Optional (same keys `ziz doctor` uses).
	ZadarmaKey, ZadarmaSecret string

	// Assistant and Identify light up incoming calls and call_me — nil
	// means Ziz can still call out (businesses, call_me) but won't pick up
	// the phone itself. Set by internal/app once the rest of Ziz is wired up.
	Assistant Assistant
	Identify  Identify
	// IdentifyElder maps a caller's phone to an elder.Store profile — tried
	// only when Identify finds nothing (see incoming.go). nil disables
	// elder mode for incoming calls.
	IdentifyElder func(phone string) (elder.Elder, bool)
	// OnFinished observes completed outbound calls for local accounting. It
	// receives metadata/counters only; callers must not retain transcripts.
	OnFinished func(Request, Result)

	slots chan struct{} // concurrent calls
}

type Config struct {
	DialFormat                string
	Mode, TestTo              string
	Account                   Account
	OpenAIKey                 string
	Model, Voice              string
	MaxConcurrency            int
	MaxCallTime               time.Duration
	HoldMax                   time.Duration
	HoldAllow                 []string
	ZadarmaKey, ZadarmaSecret string
}

func New(c Config, log *slog.Logger) *Service {
	return &Service{
		Mode: c.Mode, TestTo: c.TestTo, Acc: c.Account, Log: log,
		RT:    rtConfig{URL: "wss://api.openai.com/v1/realtime", Key: c.OpenAIKey, Model: c.Model, Voice: c.Voice},
		slots: make(chan struct{}, max(c.MaxConcurrency, 1)), DialFormat: c.DialFormat,
		MaxCallTime: c.MaxCallTime, HoldMax: c.HoldMax, HoldAllow: c.HoldAllow,
		ZadarmaKey: c.ZadarmaKey, ZadarmaSecret: c.ZadarmaSecret,
	}
}

// callTimeout is MaxCallTime, or the 4-minute default when unset.
func (s *Service) callTimeout() time.Duration {
	if s.MaxCallTime > 0 {
		return s.MaxCallTime
	}
	return maxCallTime
}

// checkBalance refuses to place a call when the Zadarma account is visibly
// out of money — better than dialling into a provider-side rejection.
// Unconfigured keys or a transient API error don't block the call.
func (s *Service) checkBalance(ctx context.Context) error {
	if s.ZadarmaKey == "" || s.ZadarmaSecret == "" {
		return nil
	}
	bctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	bal, cur, err := ZadarmaBalanceAmount(bctx, s.ZadarmaKey, s.ZadarmaSecret)
	if err != nil {
		s.Log.Warn("call: balance check failed, calling anyway", "err", err)
		return nil
	}
	if bal <= 0 {
		return fmt.Errorf("на балансе Zadarma %.2f %s — звонок не пройдёт, нужно пополнить", bal, cur)
	}
	return nil
}

// Enabled reports why calls can't be made, or nil.
func (s *Service) Enabled() error {
	switch {
	case s == nil || s.Mode == ModeOff || s.Mode == "":
		return errors.New("звонки выключены")
	case s.Acc.User == "" || s.Acc.Password == "":
		return errors.New("звонки не настроены: нужны ZIZ_SIP_USER и ZIZ_SIP_PASSWORD")
	case s.RT.Key == "":
		return errors.New("звонки не настроены: нужен OPENAI_API_KEY (голосовая модель)")
	case s.Mode == ModeTest && s.TestTo == "":
		return errors.New("тестовый режим звонков без номера: задай ZIZ_OUTREACH_TEST_TO=+7…")
	case s.Mode != ModeTest && s.Mode != ModeLive:
		return fmt.Errorf("неизвестный ZIZ_CALLS=%q (off | test | live)", s.Mode)
	}
	return nil
}

func (s *Service) Status() string {
	if err := s.Enabled(); err != nil {
		return err.Error()
	}
	if s.Mode == ModeTest {
		return "тест: все звонки идут на " + s.TestTo
	}
	return "боевой режим: звоню заведениям напрямую"
}

// Start places the call in the background and calls done with the result.
func (s *Service) Start(ctx context.Context, req Request, done func(Request, Result)) (target string, err error) {
	if err := s.Enabled(); err != nil {
		return "", err
	}
	if digits(req.Phone) == "" && !strings.HasPrefix(req.Phone, "=") {
		return "", errors.New("нужен номер заведения в формате +7…")
	}
	target = req.Phone
	if s.Mode == ModeTest {
		target = s.TestTo
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return "", errors.New("уже идёт звонок — дождись его конца")
	}
	go func() {
		defer func() { <-s.slots }()
		res := s.call(ctx, req, target)
		if s.OnFinished != nil {
			s.OnFinished(req, res)
		}
		done(req, res)
	}()
	return target, nil
}

// DialString renders +7… the way the provider expects it (see Service.DialFormat).
func DialString(phone, format string) string {
	if lit, ok := strings.CutPrefix(phone, "="); ok { // literal, for probing the provider's dial plan
		return lit
	}
	d := digits(phone)
	if d == "" || d[0] != '7' || len(d) != 11 {
		return d // not a Kazakh/Russian number: international digits as is
	}
	switch format {
	case "7":
		return d
	case "+":
		return "+" + d
	case "10":
		return d[1:] // national, 7011234567
	default:
		return "8" + d[1:]
	}
}

func digits(phone string) string {
	var b strings.Builder
	for _, r := range phone {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	if len(d) < 11 {
		return ""
	}
	return d
}

func (s *Service) call(ctx context.Context, req Request, target string) (res Result) {
	start := time.Now()
	res.Target = target
	defer func() { res.Duration = time.Since(start).Round(time.Second) }()
	log := s.Log.With("business", req.Business, "to", target)

	if err := s.checkBalance(ctx); err != nil {
		return Result{Status: "failed", Summary: err.Error()}
	}

	ctx, cancel := context.WithTimeout(ctx, ringTimeout+s.callTimeout()+30*time.Second)
	defer cancel()

	sipc, err := openSIP(ctx, s.Acc, log)
	if err != nil {
		return Result{Status: "failed", Summary: "телефония недоступна: " + err.Error()}
	}
	defer sipc.close()

	rtpConn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		return Result{Status: "failed", Summary: err.Error()}
	}
	defer rtpConn.Close()
	media := publicAddr(rtpConn, s.Acc.STUN, sipc.server, log)

	// connect the voice model while the phone rings, so it is ready when they pick up
	cfg := s.RT
	var outcome toolOutcome
	var onTool toolHandler
	switch {
	case req.ElderConsent:
		cfg.Instructions = elderConsentInstructions(req.Elder, req.ElderHelper, time.Now())
		cfg.Tools = []map[string]any{consentAnswerTool, endConsentCallTool}
		onTool = consentAnswerToolHandler(&outcome)
	case req.ElderReminder != "":
		cfg.Instructions = elderCallInstructions(req.ElderReminder, req.Elder, time.Now())
		cfg.Tools = []map[string]any{askZizTool, endCallTool}
		onTool = s.assistToolHandler(req.Owner, &outcome)
	case req.CallMe:
		cfg.Instructions = callMeInstructions(req, time.Now())
		cfg.Tools = []map[string]any{askZizTool, endCallTool}
		onTool = s.assistToolHandler(req.Owner, &outcome)
	default:
		cfg.Instructions = instructions(req, time.Now())
		cfg.Tools = []map[string]any{finishTool}
		onTool = finishToolHandler(&outcome)
	}
	type rtDial struct {
		rt  *realtime
		err error
	}
	rtCh := make(chan rtDial, 1)
	go func() {
		rt, err := dialRealtime(ctx, cfg, 0)
		rtCh <- rtDial{rt, err}
	}()
	takeRT := func() (*realtime, error) { r := <-rtCh; return r.rt, r.err }

	log.Info("call: dialing")
	dial := DialString(target, s.DialFormat)
	log.Info("call: dial string", "dial", dial)
	d, err := sipc.invite(ctx, dial, offerSDP(media.IP.String(), media.Port, fmt.Sprint(time.Now().Unix())), ringTimeout,
		func() { log.Info("call: ringing") })
	if err != nil {
		if rt, _ := takeRT(); rt != nil {
			rt.Close()
		}
		var ce *CallError
		if errors.As(err, &ce) {
			log.Info("call: not answered", "status", ce.Status, "reason", ce.Reason)
			st := "no_answer"
			if ce.Status == 401 || ce.Status == 403 || ce.Status == 407 || ce.Status == 404 || ce.Status == 484 {
				st = "failed"
			}
			return Result{Status: st, Summary: ce.Human()}
		}
		return Result{Status: "failed", Summary: err.Error()}
	}
	log.Info("call: answered")

	rt, rtErr := takeRT()
	if rt != nil {
		defer rt.Close()
	}
	ip, port, pt, err := answerSDP(d.answer)
	if err != nil {
		d.bye()
		return Result{Status: "failed", Summary: err.Error()}
	}
	log.Info("call: media", "ours", media.String(), "theirs", net.JoinHostPort(ip, fmt.Sprint(port)), "codec", map[int]string{0: "PCMU", 8: "PCMA"}[pt])
	remote := &net.UDPAddr{IP: net.ParseIP(ip), Port: port}

	if rtErr != nil {
		log.Error("call: realtime", "err", rtErr)
		d.bye()
		return Result{Status: "failed", Summary: "голосовая модель недоступна: " + rtErr.Error()}
	}
	if pt != 0 {
		if err := rt.SetCodec(pt); err != nil {
			d.bye()
			return Result{Status: "failed", Summary: "голосовая модель: " + err.Error()}
		}
	}

	callCtx, endCall := context.WithTimeout(ctx, s.callTimeout())
	defer endCall()

	var rec *recorder
	if s.Record {
		rec = &recorder{pt: pt}
	}
	var sendErr sync.Once
	media2 := newRTP(rtpConn, remote, pt, func(b []byte) {
		rec.add(b)
		if err := rt.Audio(b); err != nil {
			sendErr.Do(func() { log.Warn("call: audio to model", "err", err) })
		}
	})
	go media2.Run(callCtx)

	res = s.converse(callCtx, d, d.s.in, rt, media2, log, onTool)
	res.Status, res.Summary, res.StartsAt, res.Address, res.People =
		outcome.Status, outcome.Summary, outcome.StartsAt, outcome.Address, outcome.People
	res.ConsentAnswers = outcome.ConsentAnswers
	log.Info("call: audio stats", "rtp_in", media2.In.Load(), "rtp_out", media2.Out.Load(), "ziz_spoke_frames", media2.Voiced.Load())
	if res.Status == "" {
		res.Status = "needs_decision"
		if res.Summary == "" {
			res.Summary = "звонок оборвался, итог неясен"
		}
	}
	res.Recording = rec.WAV()
	log.Info("call: done", "status", res.Status, "summary", res.Summary, "lines", len(res.Transcript))
	return res
}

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
					log.Info("call: them", "text", t)
				}
			case "response.output_audio_transcript.done", "response.audio_transcript.done":
				if t := strings.TrimSpace(e.Transcript); t != "" {
					res.Transcript = append(res.Transcript, Line{"ziz", t})
					log.Info("call: ziz", "text", t)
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

// CheckSIP registers with the provider and unregisters (for `ziz doctor`).
// It returns the address the provider sees us at.
func (s *Service) CheckSIP(ctx context.Context) (string, error) {
	sipc, err := openSIP(ctx, s.Acc, s.Log)
	if err != nil {
		return "", err
	}
	defer sipc.close()
	return sipc.pub.String(), sipc.register(ctx)
}

// CheckModel opens a Realtime session and waits for it to accept the setup.
func (s *Service) CheckModel(ctx context.Context) error {
	cfg := s.RT
	cfg.Instructions, cfg.Tools = "test", []map[string]any{finishTool}
	rt, err := dialRealtime(ctx, cfg, 0)
	if err != nil {
		return err
	}
	defer rt.Close()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	for e := range rt.Events(ctx) {
		switch e.Type {
		case "session.updated":
			return nil
		case "error":
			return fmt.Errorf("realtime: %s", e.Error)
		}
	}
	return errors.New("realtime: нет ответа на настройку сессии")
}
