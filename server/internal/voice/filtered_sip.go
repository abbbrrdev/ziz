package voice

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/outreach"
)

// PhoneTranscriber converts a complete WAV segment to text.
type PhoneTranscriber interface {
	Transcribe(context.Context, []byte, string) (string, error)
}

type FilteredRequest struct {
	Owner, Phone  string
	Booking       livecalls.Booking
	Language      string
	STT           PhoneTranscriber
	Model         livecalls.TextModel
	TTS           livecalls.PhoneTTS
	Progress      func(string)
	OwnerDecision func(context.Context, string) <-chan OwnerDecision
	BeforeDial    func() error
}

// StartFiltered accepts only an already approved request. It never opens the
// realtime voice model: the only path to RTP is guarded text and phone TTS.
func (s *Service) StartFiltered(ctx context.Context, req FilteredRequest, done func(Result)) (string, error) {
	if s == nil || (s.Mode != ModeLive && s.Mode != ModeTest) || s.Acc.User == "" || s.Acc.Password == "" || req.STT == nil || req.Model == nil || req.TTS == nil || req.BeforeDial == nil || done == nil || req.Owner == "" || digits(req.Phone) == "" || livecalls.Greeting(req.Language, req.Booking.Name) == "" || livecalls.BookingRequest(req.Language, req.Booking) == "" {
		return "", errors.New("filtered calling is unavailable or the request is invalid")
	}
	if s.Mode == ModeTest && outreach.NormalizePhone(s.TestTo) == "" {
		return "", errors.New("test call destination is missing")
	}
	target := s.holdTarget(req.Phone)
	if target == "" {
		return "", errors.New("call destination is unavailable")
	}
	select {
	case s.slots <- struct{}{}:
	default:
		return "", errors.New("call capacity reached")
	}
	go func() { defer func() { <-s.slots }(); done(s.callFiltered(ctx, req, target)) }()
	return target, nil
}

func (s *Service) callFiltered(ctx context.Context, req FilteredRequest, target string) (result Result) {
	start := time.Now()
	result.Target = target
	defer func() { result.Duration = time.Since(start).Round(time.Second) }()
	emit := func(state string) {
		if req.Progress != nil {
			req.Progress(state)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, ringTimeout+s.callTimeout()+30*time.Second)
	defer cancel()
	if err := s.checkBalance(ctx); err != nil {
		result.Status = "failed"
		result.Summary = "телефония недоступна"
		return
	}
	sipc, err := openSIP(ctx, s.Acc, s.Log)
	if err != nil {
		result.Status = "failed"
		result.Summary = "телефония недоступна"
		return
	}
	defer sipc.close()
	conn, err := net.ListenUDP("udp4", &net.UDPAddr{})
	if err != nil {
		result.Status = "failed"
		result.Summary = "медиа недоступны"
		return
	}
	defer conn.Close()
	addr := publicAddr(conn, s.Acc.STUN, sipc.server, s.Log)
	emit("dialing")
	if ctx.Err() != nil || req.BeforeDial == nil {
		result.Status, result.Summary = "failed", "предварительная проверка недоступна"
		return
	}
	if err := req.BeforeDial(); err != nil {
		result.Status, result.Summary = "failed", err.Error()
		return
	}
	if ctx.Err() != nil {
		result.Status, result.Summary = "failed", "звонок отменён"
		return
	}
	d, err := sipc.invite(ctx, DialString(target, s.DialFormat), offerSDP(addr.IP.String(), addr.Port, fmt.Sprint(time.Now().Unix())), ringTimeout, nil)
	if err != nil {
		result.Status = "failed"
		result.Summary = "не удалось дозвониться"
		var ce *CallError
		if errors.As(err, &ce) && (ce.Status == 408 || ce.Status == 480 || ce.Status == 486 || ce.Status == 600) {
			result.Status = "no_answer"
			result.Summary = ce.Human()
		}
		return
	}
	defer d.bye()
	ip, port, pt, err := answerSDP(d.answer)
	peer := net.ParseIP(ip)
	if err != nil || peer == nil || (pt != 0 && pt != 8) {
		result.Status = "failed"
		result.Summary = "неподдерживаемый формат аудио"
		return
	}
	callCtx, end := context.WithTimeout(ctx, s.callTimeout())
	defer end()
	emit("connected")
	media := newRTP(conn, &net.UDPAddr{IP: peer, Port: port}, pt, nil)
	media.expectedIP = peer
	result = runFilteredSession(callCtx, req, media, d.s.in, func(m *sipMsg) bool {
		if m.IsRequest() {
			return d.handleRequest(m)
		}
		if m.Status >= 200 && m.Status < 300 {
			if _, method := m.CSeq(); method == "INVITE" {
				_ = d.s.send(d.ack(m))
			}
		}
		return false
	})
	result.Target = target
	return
}
