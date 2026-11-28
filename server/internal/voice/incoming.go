package voice

import (
	"context"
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

// Incoming calls: Ziz REGISTERs with the provider (keeping the registration
// refreshed) so Zadarma knows where to send calls to the extension, then
// answers whatever INVITE arrives on that same connection — a voice
// interface to the same Ziz as chat (see Service.Assistant) for a known
// caller, or a polite "write to Telegram/WhatsApp instead" for a stranger.

const (
	registerExpires = 120 // seconds; refreshed at half that
	// inviteRetransmitWindow is how long handleIncoming keeps resending its
	// 200 OK if the caller's ACK doesn't show up (lost on a lossy link) —
	// after this it gives up waiting and bridges the media anyway.
	inviteRetransmitWindow = 4 * time.Second
)

// IncomingResult is what Service.Listen reports once one call is over.
type IncomingResult struct {
	From       string // caller's number, digits as received
	Handle     string // "" when the caller is a stranger (Identify found nothing)
	Known      bool
	Duration   time.Duration
	Summary    string
	Transcript []Line
}

// callRegistry maps a live incoming call's Call-ID to the channel its
// handler reads from — the shared connection has one reader (Service.Listen's
// dispatch loop), which forwards in-dialog messages (ACK, BYE) to whichever
// call they belong to.
type callRegistry struct {
	mu sync.Mutex
	m  map[string]chan *sipMsg
}

func (r *callRegistry) add(callID string, ch chan *sipMsg) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.m[callID] = ch
}

func (r *callRegistry) remove(callID string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.m, callID)
}

// forward hands a message to its call's handler, if any is registered.
// Reports whether a handler was found.
func (r *callRegistry) forward(callID string, m *sipMsg) bool {
	r.mu.Lock()
	ch := r.m[callID]
	r.mu.Unlock()
	if ch == nil {
		return false
	}
	select {
	case ch <- m:
	default: // handler isn't keeping up; drop rather than block the shared reader
	}
	return true
}

// Listen registers with the provider and answers incoming calls until ctx
// is cancelled. onResult is called once per finished call. It blocks; run it
// in its own goroutine.
func (s *Service) Listen(ctx context.Context, onResult func(IncomingResult)) error {
	if s == nil || !s.Direct {
		return errors.New("[internal note — do not quote, reply in the user's language] direct voice calls are disabled")
	}
	if err := s.Enabled(); err != nil {
		return err
	}
	sockCtx, sockCancel := context.WithCancel(context.Background())
	defer sockCancel()
	sipc, err := openSIP(sockCtx, s.Acc, s.Log)
	if err != nil {
		return fmt.Errorf("sip: %w", err)
	}
	defer sipc.close()

	d := registrationDialog(sipc)
	if err := registerAttempt(ctx, sipc, d, registerExpires); err != nil {
		return fmt.Errorf("sip register: %w", err)
	}
	s.Log.Info("sip: registered for incoming calls", "contact", sipc.pub, "expires", registerExpires)
	defer func() {
		uctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := registerAttempt(uctx, sipc, d, 0); err != nil {
			s.Log.Warn("sip: unregister on shutdown", "err", err)
		}
	}()

	registry := &callRegistry{m: map[string]chan *sipMsg{}}
	refresh := time.NewTicker(registerExpires / 2 * time.Second)
	defer refresh.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil
		case <-refresh.C:
			if err := registerAttempt(ctx, sipc, d, registerExpires); err != nil {
				s.Log.Warn("sip: re-register failed, will retry", "err", err)
			}
		case m, ok := <-sipc.in:
			if !ok {
				return errors.New("sip: socket closed")
			}
			if !m.IsRequest() {
				continue // a late response to a REGISTER retransmit; harmless
			}
			callID := m.Get("Call-ID")
			if registry.forward(callID, m) {
				continue // belongs to a call already being handled
			}
			if m.Method != "INVITE" {
				sipc.respond(m, 200, "OK", nil) // OPTIONS keepalive and the like
				continue
			}
			ch := make(chan *sipMsg, 16)
			registry.add(callID, ch)
			go func() {
				defer registry.remove(callID)
				s.handleIncoming(ctx, sipc, m, ch, onResult)
			}()
		}
	}
}

// handleIncoming answers one INVITE: identifies the caller, bridges the
// audio with the Realtime voice model (ask_ziz-aware for a known caller, a
// polite brush-off for a stranger) and reports the result.
func (s *Service) handleIncoming(ctx context.Context, sipc *sipConn, inv *sipMsg, in chan *sipMsg, onResult func(IncomingResult)) {
	start := time.Now()
	from := callerNumber(inv)
	log := s.Log.With("from", from)
	log.Info("call: incoming")

	handle, known := "", false
	if s.Identify != nil {
		handle, known = s.Identify(from)
	}
	var asElder *elder.Elder
	if !known {
		if e, ok := elderIdentifyFromCaller(s.IdentifyElder, from); ok {
			asElder, handle, known = &e, e.Phone, true
		}
	}

	toTag := randHex(6)
	_ = sipc.send(inviteResponse(sipc, inv, 180, "Ringing", toTag, nil))

	_, _, _, err := answerSDP(inv.Body)
	if err != nil {
		log.Warn("call: bad offer", "err", err)
		_ = sipc.send(inviteResponse(sipc, inv, 488, "Not Acceptable Here", toTag, nil))
		return
	}

	rtpConn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		_ = sipc.send(inviteResponse(sipc, inv, 500, "Server Internal Error", toTag, nil))
		return
	}
	defer rtpConn.Close()
	media := publicAddr(rtpConn, s.Acc.STUN, sipc.server, log)
	answer := offerSDP(media.IP.String(), media.Port, fmt.Sprint(time.Now().Unix()))

	d := acceptDialog(sipc, inv, toTag)
	d.answer = inv.Body // the caller's offer — answerSDP reads it the same way for either role

	if !sendInviteResponseUntilACK(sipc, inv, toTag, answer, in, log) {
		log.Warn("call: no ACK, bridging anyway")
	}

	cfg := s.RT
	var outcome toolOutcome
	var tools []map[string]any
	switch {
	case asElder != nil:
		cfg.Instructions = elderIncomingInstructions(*asElder, time.Now())
		tools = []map[string]any{askZizTool, endCallTool}
	case known:
		cfg.Instructions = incomingKnownInstructions(time.Now())
		tools = []map[string]any{askZizTool, endCallTool}
	default:
		cfg.Instructions = incomingStrangerInstructions(time.Now())
		tools = []map[string]any{endCallTool}
	}
	cfg.Tools = tools
	rt, err := dialRealtime(ctx, cfg, 0)
	if err != nil {
		log.Error("call: realtime", "err", err)
		d.bye()
		return
	}
	defer rt.Close()

	ip, port, pt, err := answerSDP(d.answer)
	if err != nil {
		d.bye()
		return
	}
	if pt != 0 {
		if err := rt.SetCodec(pt); err != nil {
			d.bye()
			return
		}
	}
	remote := &net.UDPAddr{IP: net.ParseIP(ip), Port: port}

	callCtx, endCall := context.WithTimeout(ctx, s.callTimeout())
	defer endCall()
	var onTool toolHandler
	switch {
	case asElder != nil, known:
		onTool = s.assistToolHandler(handle, &outcome)
	default:
		onTool = strangerToolHandler(&outcome)
	}
	media2 := newRTP(rtpConn, remote, pt, func(b []byte) { _ = rt.Audio(b) })
	go media2.Run(callCtx)

	res := s.converse(callCtx, d, in, rt, media2, log, onTool)
	log.Info("call: incoming done", "duration", time.Since(start).Round(time.Second), "known", known)
	onResult(IncomingResult{From: from, Handle: handle, Known: known, Duration: time.Since(start).Round(time.Second),
		Summary: outcome.Summary, Transcript: res.Transcript})
}

// strangerToolHandler only knows end_call — a stranger gets no ask_ziz.
func strangerToolHandler(outcome *toolOutcome) toolHandler {
	return func(_ context.Context, _, name, args string) (string, bool, bool) {
		if name != "end_call" {
			return `{"error":"unknown tool"}`, false, false
		}
		var p struct{ Summary string }
		_ = json.Unmarshal([]byte(args), &p)
		outcome.Summary = strings.TrimSpace(p.Summary)
		return `{"ok":true}`, true, false
	}
}

// acceptDialog builds the dialog object for a call Ziz received (UAS) —
// the mirror image of invite()'s UAC dialog: our side (freshly tagged) is
// "From" on requests we go on to originate (bye), the caller (already
// tagged, from inv) is "To", and target is where those requests go.
func acceptDialog(s *sipConn, inv *sipMsg, toTag string) *dialog {
	to := inv.Get("To")
	if !strings.Contains(to, "tag=") {
		to += ";tag=" + toTag
	}
	target := uriOf(inv.Get("Contact"))
	if target == "" {
		target = uriOf(inv.Get("From"))
	}
	d := &dialog{
		s:      s,
		callID: inv.Get("Call-ID"),
		from:   to,
		to:     inv.Get("From"),
		target: target,
	}
	// UAS in-dialog requests use Record-Route in the order received (RFC
	// 3261 12.1.1) — the opposite of invite()'s UAC, which reverses it.
	d.routes = inv.All("Record-Route")
	return d
}

// inviteResponse builds a response to an INVITE we received, copying what a
// UAS must echo back (Via, Record-Route, From, Call-ID, CSeq) and tagging
// our side of To.
func inviteResponse(sipc *sipConn, inv *sipMsg, status int, reason, toTag string, body []byte) *sipMsg {
	r := &sipMsg{Status: status, Reason: reason}
	for _, v := range inv.All("Via") {
		r.Add("Via", v)
	}
	for _, v := range inv.All("Record-Route") {
		r.Add("Record-Route", v)
	}
	r.Add("From", inv.Get("From"))
	to := inv.Get("To")
	if !strings.Contains(to, "tag=") {
		to += ";tag=" + toTag
	}
	r.Add("To", to)
	r.Add("Call-ID", inv.Get("Call-ID"))
	r.Add("CSeq", inv.Get("CSeq"))
	if body != nil {
		r.Add("Contact", sipc.contact())
		r.Add("Content-Type", "application/sdp")
		r.Body = body
	}
	return r
}

// sendInviteResponseUntilACK sends the 200 OK and resends it if the caller
// retransmits the INVITE (meaning our 200 OK was lost), until ACK arrives or
// inviteRetransmitWindow passes. Reports whether ACK was actually seen.
func sendInviteResponseUntilACK(sipc *sipConn, inv *sipMsg, toTag string, body []byte, in <-chan *sipMsg, log *slog.Logger) bool {
	ok := inviteResponse(sipc, inv, 200, "OK", toTag, body)
	_ = sipc.send(ok)
	deadline := time.After(inviteRetransmitWindow)
	for {
		select {
		case <-deadline:
			return false
		case m, more := <-in:
			if !more {
				return false
			}
			switch m.Method {
			case "ACK":
				return true
			case "INVITE": // retransmit: our 200 OK didn't make it
				_ = sipc.send(ok)
			case "CANCEL", "BYE":
				sipc.respond(m, 200, "OK", nil)
				return false
			}
		}
	}
}

// callerNumber pulls the caller's number out of the INVITE: prefer
// P-Asserted-Identity (what a trunk like Zadarma's sets to the real caller
// ID), fall back to From.
func callerNumber(inv *sipMsg) string {
	for _, h := range []string{"P-Asserted-Identity", "From"} {
		if d := digitsOf(uriOf(inv.Get(h))); d != "" {
			return d
		}
	}
	return ""
}

// digitsOf extracts the user part of a sip: URI as digits, e.g.
// "sip:77011234567@pbx.zadarma.com" → "77011234567".
func digitsOf(uri string) string {
	uri = strings.TrimPrefix(uri, "sip:")
	uri = strings.TrimPrefix(uri, "sips:")
	if i := strings.IndexAny(uri, "@;"); i >= 0 {
		uri = uri[:i]
	}
	var b strings.Builder
	for _, r := range uri {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func incomingKnownInstructions(now time.Time) string {
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Тебе только что позвонил твой человек на номер Ziz (а не написал в чат) — это тот же
Ziz, что в Telegram и WhatsApp, просто сейчас голосом. Сейчас %s.

Как говорить:
- Поздоровайся коротко, по-дружески, без формальностей.
- Если человек о чём-то просит (вопрос, бронь, напоминание, что угодно, что умеет Ziz) — вызови ask_ziz с тем, что он сказал, своими
  словами, и озвучь ответ разговорно, а не как чтение текста. Можно уточнить детали голосом перед этим.
- Долгие дела Ziz допишет в фоне и напишет в чат сам — скажи, что увидит в Telegram/WhatsApp.
- Попрощайся и вызови end_call с коротким summary о звонке.`, now.Format("Monday 02.01.2006 15:04"))
}

func incomingStrangerInstructions(now time.Time) string {
	return fmt.Sprintf(`Ты — Ziz, голосовой помощник. Тебе позвонил незнакомый номер на номер Ziz. Сейчас %s.

Как говорить:
- Вежливо представься: «Здравствуйте! Это Ziz, голосовой помощник.»
- Спроси, чем можешь помочь, но НЕ выполняй никаких действий и не вызывай никаких инструментов для дел — у тебя их и нет, кроме
  завершения звонка.
- Объясни, что для дел нужно написать в Telegram или WhatsApp (не называй номер — просто скажи «в Telegram» или «в WhatsApp»).
- Попрощайся вежливо и вызови end_call.`, now.Format("Monday 02.01.2006 15:04"))
}
