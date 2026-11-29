package app

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/livecalls"
	"github.com/rauan/ziz/internal/telegram"
	"github.com/rauan/ziz/internal/voice"
)

type e2eSpeech struct {
	mu     sync.Mutex
	heard  []string
	spoken chan string
}

func (s *e2eSpeech) Transcribe(context.Context, []byte, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.heard) == 0 {
		return "", fmt.Errorf("unexpected speech")
	}
	v := s.heard[0]
	s.heard = s.heard[1:]
	return v, nil
}
func (s *e2eSpeech) SynthesizePhone(_ context.Context, text string) ([]byte, error) {
	s.spoken <- text
	return []byte{0, 0, 0, 0, 0, 0}, nil
}

type e2eModel struct{ booking livecalls.Booking }

func (m e2eModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	b, _ := json.Marshal(m.booking)
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: `{"say":"подтверждаю","intent":"confirm_booking","details":` + string(b) + `}`}}}, nil
}

type e2eStarter struct {
	svc     *voice.Service
	speech  *e2eSpeech
	booking livecalls.Booking
}

func (s e2eStarter) StartFiltered(ctx context.Context, req voice.FilteredRequest, done func(voice.Result)) (string, error) {
	req.STT = s.speech
	req.TTS = s.speech
	req.Model = e2eModel{s.booking}
	return s.svc.StartFiltered(ctx, req, done)
}

type e2ePBX struct {
	sip, rtp  *net.UDPConn
	media     chan *net.UDPAddr
	bye       chan struct{}
	once      sync.Once
	busyFirst bool
	invites   int
}

func newE2EPBX(t *testing.T, busyFirst ...bool) *e2ePBX {
	t.Helper()
	open := func() *net.UDPConn {
		c, e := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if e != nil {
			t.Fatal(e)
		}
		t.Cleanup(func() { c.Close() })
		return c
	}
	p := &e2ePBX{sip: open(), rtp: open(), media: make(chan *net.UDPAddr, 2), bye: make(chan struct{})}
	if len(busyFirst) > 0 {
		p.busyFirst = busyFirst[0]
	}
	go p.run()
	return p
}
func (p *e2ePBX) run() {
	buf := make([]byte, 65535)
	for {
		n, from, err := p.sip.ReadFromUDP(buf)
		if err != nil {
			return
		}
		msg := string(buf[:n])
		lines := strings.Split(msg, "\r\n")
		if len(lines) == 0 {
			continue
		}
		header := func(name string) string {
			for _, line := range lines {
				if strings.HasPrefix(strings.ToLower(line), strings.ToLower(name)+":") {
					return strings.TrimSpace(strings.SplitN(line, ":", 2)[1])
				}
			}
			return ""
		}
		reply := func(code string, body string) {
			to := header("To")
			if !strings.Contains(to, ";tag=") {
				to += ";tag=test"
			}
			resp := fmt.Sprintf("SIP/2.0 %s\r\nVia: %s\r\nFrom: %s\r\nTo: %s\r\nCall-ID: %s\r\nCSeq: %s\r\nContact: <sip:callee@%s>\r\nContent-Type: application/sdp\r\nContent-Length: %d\r\n\r\n%s", code, header("Via"), header("From"), to, header("Call-ID"), header("CSeq"), p.sip.LocalAddr(), len(body), body)
			_, _ = p.sip.WriteToUDP([]byte(resp), from)
		}
		if strings.HasPrefix(lines[0], "INVITE ") {
			p.invites++
			if p.busyFirst && p.invites == 1 {
				reply("408 Request Timeout", "")
				continue
			}
			var ip string
			var port int
			for _, l := range lines {
				if strings.HasPrefix(l, "c=IN IP4 ") {
					ip = strings.TrimPrefix(l, "c=IN IP4 ")
				}
				if strings.HasPrefix(l, "m=audio ") {
					fmt.Sscanf(l, "m=audio %d", &port)
				}
			}
			p.media <- &net.UDPAddr{IP: net.ParseIP(ip), Port: port}
			body := fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\na=rtpmap:0 PCMU/8000\r\n", p.rtp.LocalAddr().(*net.UDPAddr).Port)
			reply("200 OK", body)
		} else if strings.HasPrefix(lines[0], "BYE ") {
			p.once.Do(func() { close(p.bye) })
			reply("200 OK", "")
		}
	}
}
func (p *e2ePBX) phrase(t *testing.T, dest *net.UDPAddr) {
	t.Helper()
	for i := 0; i < 31; i++ {
		pkt := make([]byte, 172)
		pkt[0] = 0x80
		binary.BigEndian.PutUint16(pkt[2:], uint16(i))
		for j := 12; j < len(pkt); j++ {
			pkt[j] = 0xff
			if i == 0 {
				if j%2 == 0 {
					pkt[j] = 0x80
				} else {
					pkt[j] = 0x00
				}
			}
		}
		if _, err := p.rtp.WriteToUDP(pkt, dest); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Millisecond)
	}
}
func e2eWait[T any](t *testing.T, ctx context.Context, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctx.Done():
		t.Fatal("timed out")
		var zero T
		return zero
	}
}

func TestFilteredCallSIPThroughChat(t *testing.T) {
	for _, kind := range []string{"", "court"} {
		for _, deposit := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/deposit=%v", kind, deposit), func(t *testing.T) {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				pbx := newE2EPBX(t)
				a, _, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
				a.cfg.LiveCalls = true
				a.cfg.Calls = "test"
				a.cfg.Outreach = "test"
				a.cfg.OutreachTestTo = "+77001234567"
				a.cfg.CallsUserMaxDay = 3
				loc, _ := time.LoadLocation("Asia/Almaty")
				a.clock = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, loc) }
				a.agent.EnableLiveCalls()
				b := livecalls.Booking{Kind: kind, Date: "2027-01-02", Time: "19:30", People: 4, Name: "Алия"}
				if kind != "" {
					b.DurationMinutes = 60
				}
				spoken := &e2eSpeech{heard: []string{"да, свободно", "бронь оформлена"}, spoken: make(chan string, 8)}
				if deposit {
					spoken.heard = []string{"нужен депозит 5000 тенге"}
				}
				svc := voice.New(voice.Config{Mode: voice.ModeTest, TestTo: a.cfg.OutreachTestTo, Account: voice.Account{Server: pbx.sip.LocalAddr().String(), User: "user", Password: "secret"}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
				status := &fakeLiveCallStatus{}
				cards := &holdSenderFake{card: make(chan [][]telegram.InlineButton, 1)}
				a.liveCallHold = newLiveCallHold(cards)
				a.wireFilteredCalls(ctx, e2eStarter{svc, spoken, b}, newLiveCallProgress(status))
				args, _ := json.Marshal(livecalls.CallRequest{Business: "Арай", BusinessPhone: "+77001112233", Booking: b})
				if _, err := a.agent.RunConfirmedTool(ctx, "live_call_business", "tg:42", "", args); err != nil {
					t.Fatal(err)
				}
				dest := e2eWait(t, ctx, pbx.media)
				greeting := e2eWait(t, ctx, spoken.spoken)
				if kind == "court" && !strings.Contains(greeting, "площадку") {
					t.Fatalf("greeting %q", greeting)
				}
				time.Sleep(100 * time.Millisecond)
				pbx.phrase(t, dest)
				_ = e2eWait(t, ctx, spoken.spoken)
				if deposit {
					rows := e2eWait(t, ctx, cards.card)
					a.liveCallHold.callback(ctx, telegram.Message{ChatID: 42, UserID: 42, CallbackData: rows[0][1].Data})
					_ = e2eWait(t, ctx, spoken.spoken)
				} else {
					time.Sleep(100 * time.Millisecond)
					pbx.phrase(t, dest)
					_ = e2eWait(t, ctx, spoken.spoken)
				}
				e2eWait(t, ctx, pbx.bye)
				for {
					status.mu.Lock()
					edits := append([]string(nil), status.edits...)
					status.mu.Unlock()
					if len(edits) >= 2 && ((!deposit && strings.Contains(edits[len(edits)-1], "Забронировано")) || (deposit && strings.Contains(edits[len(edits)-1], "не подтверж"))) {
						break
					}
					select {
					case <-ctx.Done():
						t.Fatalf("chat result %q", edits)
					case <-time.After(10 * time.Millisecond):
					}
				}
			})
		}
	}
}

func TestFilteredCallSIPRetryThroughChat(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	pbx := newE2EPBX(t, true)
	a, _, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
	a.cfg.LiveCalls = true
	a.cfg.Calls = "test"
	a.cfg.Outreach = "test"
	a.cfg.OutreachTestTo = "+77001234567"
	a.cfg.CallsUserMaxDay = 3
	loc, _ := time.LoadLocation("Asia/Almaty")
	a.clock = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, loc) }
	a.agent.EnableLiveCalls()
	b := livecalls.Booking{Date: "2027-01-02", Time: "19:30", People: 4, Name: "Алия"}
	spoken := &e2eSpeech{heard: []string{"да, свободно", "бронь оформлена"}, spoken: make(chan string, 8)}
	svc := voice.New(voice.Config{Mode: voice.ModeTest, TestTo: a.cfg.OutreachTestTo, Account: voice.Account{Server: pbx.sip.LocalAddr().String(), User: "user", Password: "secret"}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	status := &fakeLiveCallStatus{}
	a.wireFilteredCallsWithRetryDelay(ctx, e2eStarter{svc, spoken, b}, newLiveCallProgress(status), 10*time.Millisecond)
	args, _ := json.Marshal(livecalls.CallRequest{Business: "Арай", BusinessPhone: "+77001112233", Booking: b})
	if _, err := a.agent.RunConfirmedTool(ctx, "live_call_business", "tg:42", "", args); err != nil {
		t.Fatal(err)
	}
	dest := e2eWait(t, ctx, pbx.media)
	_ = e2eWait(t, ctx, spoken.spoken)
	time.Sleep(100 * time.Millisecond)
	pbx.phrase(t, dest)
	_ = e2eWait(t, ctx, spoken.spoken)
	time.Sleep(100 * time.Millisecond)
	pbx.phrase(t, dest)
	_ = e2eWait(t, ctx, spoken.spoken)
	e2eWait(t, ctx, pbx.bye)
	for {
		status.mu.Lock()
		edits := append([]string(nil), status.edits...)
		status.mu.Unlock()
		if len(edits) >= 3 && strings.Contains(edits[len(edits)-1], "Забронировано") {
			if !strings.Contains(strings.Join(edits, " "), "Повторю") {
				t.Fatalf("retry missing from chat: %q", edits)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("chat result %q", edits)
		case <-time.After(10 * time.Millisecond):
		}
	}
}
