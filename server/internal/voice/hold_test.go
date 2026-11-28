package voice

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/ws"
)

// wsFromTest/writeWSFrame are the same minimal server-side WebSocket bits
// the other fake Realtime servers inline (server frames are not masked).
func wsFromTest(conn net.Conn, brw *bufio.ReadWriter) *ws.Conn { return ws.FromConn(conn, brw.Reader) }

func writeWSFrame(conn net.Conn, v any) {
	b, _ := json.Marshal(v)
	hdr := []byte{0x81}
	if len(b) < 126 {
		hdr = append(hdr, byte(len(b)))
	} else {
		hdr = append(hdr, 126)
		hdr = binary.BigEndian.AppendUint16(hdr, uint16(len(b)))
	}
	conn.Write(append(hdr, b...))
}

func TestHoldTargetTestMode(t *testing.T) {
	s := &Service{Mode: ModeTest, TestTo: "+77713061616", HoldAllow: []string{"+7 701 222 33 44"}}
	if got := s.holdTarget("+77012223344"); got != "+77713061616" {
		t.Fatalf("allowed number bypassed test target: %q", got)
	}
	if got := s.holdTarget("+77770001122"); got != "+77713061616" {
		t.Fatalf("unknown number not redirected: %q", got)
	}
	s.Mode = ModeLive
	if got := s.holdTarget("+77770001122"); got != "+77770001122" {
		t.Fatalf("live mode must dial as asked: %q", got)
	}
}

// fakeRealtimeHold drives the IVR script: hears the menu → press "2",
// press acknowledged → a live operator answered → human_answered. After the
// bridge the service closes the socket and the handler returns.
func fakeRealtimeHold(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, brw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		brw.Flush()
		sock := wsFromTest(conn, brw)
		write := func(v any) { writeWSFrame(conn, v) }
		pressed, answered := false, false
		for {
			msg, err := sock.ReadMessage()
			if err != nil {
				return
			}
			var e struct {
				Type string
				Item struct{ Type string }
			}
			json.Unmarshal(msg, &e)
			switch {
			case e.Type == "session.update":
				write(map[string]any{"type": "session.updated"})
			case e.Type == "input_audio_buffer.append" && !pressed:
				pressed = true
				write(map[string]any{"type": "conversation.item.input_audio_transcription.completed",
					"transcript": "Для связи с оператором нажмите два"})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "press", "call_id": "c1",
					"arguments": `{"digits":"2"}`})
			case e.Type == "conversation.item.create" && e.Item.Type == "function_call_output" && pressed && !answered:
				answered = true
				write(map[string]any{"type": "response.output_audio_transcript.done", "transcript": "Секунду, соединяю с клиентом"})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "human_answered", "call_id": "c2",
					"arguments": `{}`})
			}
		}
	}))
}

// TestHoldEndToEnd walks the whole «повиси на линии» flow against the fake
// PBX: dial the allowed call-centre number, press 2 in the menu (real RFC
// 4733 packets on the wire), operator answers → the person leg is dialled
// (redirected to TestTo), the two legs get bridged, and
// audio sent into the person leg comes back out of the call-centre leg.
func TestHoldEndToEnd(t *testing.T) {
	sipSock, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer sipSock.Close()
	calleeRTP, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer calleeRTP.Close()
	pbx := &fakePBX{t: t, conn: sipSock, rtp: calleeRTP}
	go pbx.run()

	// collect everything the PBX's media socket receives
	var mu sync.Mutex
	var dtmfEvents []byte
	var audio []byte
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := calleeRTP.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if payload, pt, ok := rtpPayload(buf[:n]); ok {
				mu.Lock()
				if pt == 101 && len(payload) == 4 {
					dtmfEvents = append(dtmfEvents, payload[0])
				} else if pt == 0 {
					audio = append(audio, payload...)
				}
				mu.Unlock()
			}
		}
	}()

	rtSrv := fakeRealtimeHold(t)
	defer rtSrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Config{Direct: true, Mode: ModeTest, TestTo: "+77713061616", OpenAIKey: "sk-test", Model: "gpt-realtime-test", Voice: "marin",
		HoldAllow: []string{"+77012223344"},
		Account:   Account{Server: sipSock.LocalAddr().String(), User: "560107-100", Password: "secret"}}, log)
	s.RT.URL = "ws" + strings.TrimPrefix(rtSrv.URL, "http")

	var emu sync.Mutex
	var events []HoldEvent
	done := make(chan HoldEvent, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	target, err := s.StartHold(ctx, HoldRequest{NoCommitments: true, Owner: "tg:1", Business: "Kaspi", Phone: "+77012223344",
		Goal: "поговорить с оператором про блокировку карты", MyPhone: "+77770001122", OnBehalf: "Рауан", Ref: "d1"},
		func(_ HoldRequest, e HoldEvent) {
			emu.Lock()
			events = append(events, e)
			emu.Unlock()
			if e.Stage == "done" {
				done <- e
			}
		})
	if err != nil {
		t.Fatal(err)
	}
	if target != "+77713061616" {
		t.Fatalf("call-centre number bypassed test target: %s", target)
	}
	if _, err := s.StartHold(ctx, HoldRequest{Phone: "+7", MyPhone: "+7"}, nil); err == nil {
		t.Fatal("a second simultaneous call must be refused")
	}

	stage := func(name string) bool {
		emu.Lock()
		defer emu.Unlock()
		for _, e := range events {
			if e.Stage == name {
				return true
			}
		}
		return false
	}
	waitFor := func(name string) {
		t.Helper()
		deadline := time.Now().Add(15 * time.Second)
		for !stage(name) && time.Now().Before(deadline) {
			time.Sleep(20 * time.Millisecond)
		}
		if !stage(name) {
			emu.Lock()
			t.Fatalf("stage %q never happened; events=%+v pbx=%s", name, events, pbx.saw())
		}
	}
	waitFor("menu")
	waitFor("operator")
	waitFor("bridged")

	// the pressed digit went out as real telephone-event packets
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(dtmfEvents)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	if len(dtmfEvents) == 0 || dtmfEvents[0] != 2 {
		mu.Unlock()
		t.Fatalf("PBX saw no DTMF event 2: %v", dtmfEvents)
	}
	mu.Unlock()

	// both legs are directed to TestTo; the real numbers are never dialled
	saw := pbx.saw()
	if strings.Contains(saw, "INVITE+auth:87012223344") || !strings.Contains(saw, "INVITE+auth:87713061616") {
		t.Fatalf("pbx calls: %s", saw)
	}

	// audio pushed into the person leg comes back out of the call-centre leg
	marker := toneFrame(6000)
	pkt := make([]byte, 12+frameBytes)
	pkt[0], pkt[1] = 0x80, 0
	binary.BigEndian.PutUint16(pkt[2:], 99)
	copy(pkt[12:], marker)
	if _, err := calleeRTP.WriteToUDP(pkt, pbx.mediaAddr()); err != nil {
		t.Fatal(err)
	}
	deadline = time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		relayed := strings.Contains(string(audio), string(marker))
		mu.Unlock()
		if relayed {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	mu.Lock()
	relayed := strings.Contains(string(audio), string(marker))
	mu.Unlock()
	if !relayed {
		t.Fatal("bridged audio never crossed to the other leg")
	}

	// ending the hold (here: the overall context) closes both legs cleanly
	cancel()
	var final HoldEvent
	select {
	case final = <-done:
	case <-time.After(10 * time.Second):
		t.Fatalf("no done event; pbx=%s", pbx.saw())
	}
	if final.Status != HoldConnected {
		t.Fatalf("final = %+v, want connected", final)
	}
	time.Sleep(100 * time.Millisecond)
	if saw := pbx.saw(); !strings.Contains(saw, "BYE") {
		t.Fatalf("legs not hung up: %s", saw)
	}
}

// fakeRealtimeGiveUp hears the menu and gives up right away («перезвоните
// позже»): the final event must say gave_up with the model's reason.
func fakeRealtimeGiveUp(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, brw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		brw.Flush()
		sock := wsFromTest(conn, brw)
		gave := false
		for {
			msg, err := sock.ReadMessage()
			if err != nil {
				return
			}
			var e struct{ Type string }
			json.Unmarshal(msg, &e)
			switch {
			case e.Type == "session.update":
				writeWSFrame(conn, map[string]any{"type": "session.updated"})
			case e.Type == "input_audio_buffer.append" && !gave:
				gave = true
				writeWSFrame(conn, map[string]any{"type": "response.function_call_arguments.done", "name": "give_up", "call_id": "c1",
					"arguments": `{"reason":"автоответчик просит перезвонить в рабочие часы"}`})
			}
		}
	}))
}

func TestHoldGiveUp(t *testing.T) {
	sipSock, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer sipSock.Close()
	calleeRTP, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer calleeRTP.Close()
	pbx := &fakePBX{t: t, conn: sipSock, rtp: calleeRTP}
	go pbx.run()

	rtSrv := fakeRealtimeGiveUp(t)
	defer rtSrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Config{Direct: true, Mode: ModeTest, TestTo: "+77713061616", OpenAIKey: "sk-test", Model: "gpt-realtime-test", Voice: "marin",
		Account: Account{Server: sipSock.LocalAddr().String(), User: "560107-100", Password: "secret"}}, log)
	s.RT.URL = "ws" + strings.TrimPrefix(rtSrv.URL, "http")

	done := make(chan HoldEvent, 1)
	_, err := s.StartHold(context.Background(), HoldRequest{NoCommitments: true, Owner: "tg:1", Business: "Kaspi", Phone: "+77012223344",
		Goal: "оператор", MyPhone: "+77770001122"}, func(_ HoldRequest, e HoldEvent) {
		if e.Stage == "done" {
			done <- e
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	var final HoldEvent
	select {
	case final = <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("no done event; pbx=%s", pbx.saw())
	}
	if final.Status != HoldGaveUp || !strings.Contains(final.Detail, "перезвонить") {
		t.Fatalf("final = %+v", final)
	}
}
