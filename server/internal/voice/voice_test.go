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
)

func TestDialString(t *testing.T) {
	for _, c := range []struct{ phone, format, want string }{
		{"+77077287356", "", "87077287356"},
		{"+7 707 728 73 56", "8", "87077287356"},
		{"87077287356", "7", "77077287356"},
		{"+77077287356", "+", "+77077287356"},
		{"+998901234567", "8", "998901234567"},
		{"+77077287356", "10", "7077287356"},
		{"=007077287356", "8", "007077287356"},
	} {
		if got := DialString(c.phone, c.format); got != c.want {
			t.Errorf("DialString(%q, %q) = %q, want %q", c.phone, c.format, got, c.want)
		}
	}
}

func TestDigestRFC2617(t *testing.T) {
	c := challenge{realm: "testrealm@host.com", nonce: "dcd98b7102dd2f0e8b11d0f600bfb0c093", qop: "auth", opaque: "5ccc069c403ebaf9f0171e9517f40e41"}
	got := c.authorization("Mufasa", "Circle Of Life", "GET", "/dir/index.html", "0a4f113b", 1)
	if !strings.Contains(got, `response="6629fae49393a05397450978507c4ef1"`) {
		t.Fatalf("digest = %s", got)
	}
}

func TestParseSIP(t *testing.T) {
	raw := "SIP/2.0 200 OK\r\n" +
		"v: SIP/2.0/UDP 1.2.3.4:5060;branch=z9hG4bKa;rport=5060, SIP/2.0/UDP 5.6.7.8;branch=z9hG4bKb\r\n" +
		"Record-Route: <sip:10.0.0.1;lr>, <sip:10.0.0.2;lr>\r\n" +
		"f: <sip:100@pbx>;tag=abc\r\nt: \"Nana\" <sip:777@pbx>;tag=xyz\r\ni: call1\r\nCSeq: 2 INVITE\r\n" +
		"m: <sip:777@9.9.9.9:5070;transport=udp>\r\nl: 4\r\n\r\nv=0\r\ngarbage"
	m, err := parseSIP([]byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != 200 || len(m.All("Via")) != 2 || len(m.All("Record-Route")) != 2 || tagOf(m.Get("To")) != "xyz" ||
		uriOf(m.Get("Contact")) != "sip:777@9.9.9.9:5070;transport=udp" || string(m.Body) != "v=0\r" || m.Get("Call-ID") != "call1" {
		t.Fatalf("parsed = %+v body=%q", m, m.Body)
	}
	if n, method := m.CSeq(); n != 2 || method != "INVITE" {
		t.Fatal("cseq")
	}
	ip, port, pt, err := answerSDP([]byte("v=0\r\nc=IN IP4 10.1.1.1\r\nm=audio 40000 RTP/AVP 8 101\r\n"))
	if err != nil || ip != "10.1.1.1" || port != 40000 || pt != 8 {
		t.Fatalf("sdp: %s %d %d %v", ip, port, pt, err)
	}
}

func TestRTPPayload(t *testing.T) {
	p := make([]byte, 12+4+3)
	p[0] = 0x80 | 0x01 // one CSRC
	p[1] = 0
	copy(p[16:], "abc")
	if pl, pt, ok := rtpPayload(p); !ok || pt != 0 || string(pl) != "abc" {
		t.Fatalf("payload = %q %d %v", pl, pt, ok)
	}
}

func TestStunParse(t *testing.T) {
	msg := make([]byte, 20+12)
	binary.BigEndian.PutUint32(msg[4:], 0x2112A442)
	binary.BigEndian.PutUint16(msg[20:], 0x0020)
	binary.BigEndian.PutUint16(msg[22:], 8)
	msg[25] = 0x01
	binary.BigEndian.PutUint16(msg[26:], 5060^0x2112)
	ip := []byte{203, 0, 113, 7}
	for i := range 4 {
		msg[28+i] = ip[i] ^ msg[4+i]
	}
	a := parseStunAddr(msg)
	if a == nil || a.String() != "203.0.113.7:5060" {
		t.Fatalf("addr = %v", a)
	}
}

// ---------- end to end: fake PBX + fake callee + fake OpenAI ----------

type fakePBX struct {
	t      *testing.T
	conn   *net.UDPConn
	rtp    *net.UDPConn // the callee's media socket
	mu     sync.Mutex
	seen   []string
	ourRTP *net.UDPAddr
}

func (p *fakePBX) log(s string) { p.mu.Lock(); p.seen = append(p.seen, s); p.mu.Unlock() }

func (p *fakePBX) saw() string { p.mu.Lock(); defer p.mu.Unlock(); return strings.Join(p.seen, " ") }

func (p *fakePBX) run() {
	buf := make([]byte, 65535)
	for {
		n, from, err := p.conn.ReadFromUDP(buf)
		if err != nil {
			return
		}
		m, err := parseSIP(append([]byte(nil), buf[:n]...))
		if err != nil || !m.IsRequest() {
			continue
		}
		reply := func(status int, reason string, extra func(*sipMsg)) {
			r := &sipMsg{Status: status, Reason: reason}
			for _, v := range m.All("Via") {
				r.Add("Via", v)
			}
			r.Add("From", m.Get("From"))
			to := m.Get("To")
			if tagOf(to) == "" && status > 100 {
				to += ";tag=pbx1"
			}
			r.Add("To", to)
			r.Add("Call-ID", m.Get("Call-ID"))
			r.Add("CSeq", m.Get("CSeq"))
			if extra != nil {
				extra(r)
			}
			p.conn.WriteToUDP(r.Bytes(), from)
		}
		switch m.Method {
		case "INVITE":
			auth := m.Get("Proxy-Authorization")
			if auth == "" {
				p.log("INVITE")
				reply(407, "Proxy Authentication Required", func(r *sipMsg) {
					r.Add("Proxy-Authenticate", `Digest realm="zadarma", nonce="n1", qop="auth", algorithm=MD5`)
				})
				continue
			}
			c := challenge{realm: "zadarma", nonce: "n1", qop: "auth"}
			want := c.authorization("560107-100", "secret", "INVITE", m.URI, param(strings.ReplaceAll(auth, ", ", ";"), "cnonce"), 1)
			if param(strings.ReplaceAll(auth, ", ", ";"), "response") != param(strings.ReplaceAll(want, ", ", ";"), "response") {
				p.log("BADAUTH")
				reply(403, "Forbidden", nil)
				continue
			}
			p.log("INVITE+auth:" + strings.TrimPrefix(strings.Split(m.URI, "@")[0], "sip:"))
			ip, port, _, _ := answerSDP(m.Body)
			p.ourRTP = &net.UDPAddr{IP: net.ParseIP(ip), Port: port}
			reply(100, "Trying", nil)
			reply(180, "Ringing", nil)
			rtpPort := p.rtp.LocalAddr().(*net.UDPAddr).Port
			reply(200, "OK", func(r *sipMsg) {
				r.Add("Record-Route", "<sip:127.0.0.1;lr>")
				r.Add("Contact", "<sip:callee@127.0.0.1:5999>")
				r.Add("Content-Type", "application/sdp")
				r.Body = []byte(fmt.Sprintf("v=0\r\no=- 1 1 IN IP4 127.0.0.1\r\ns=-\r\nc=IN IP4 127.0.0.1\r\nt=0 0\r\nm=audio %d RTP/AVP 0\r\n", rtpPort))
			})
			// the callee says something: a few μ-law frames
			go func() {
				time.Sleep(100 * time.Millisecond)
				pkt := make([]byte, 12+160)
				pkt[0], pkt[1] = 0x80, 0
				for i := range 5 {
					binary.BigEndian.PutUint16(pkt[2:], uint16(i))
					p.rtp.WriteToUDP(pkt, p.ourRTP)
					time.Sleep(20 * time.Millisecond)
				}
			}()
		case "ACK":
			if m.Get("Proxy-Authorization") == "" {
				p.log("ACK407")
			} else {
				p.log("ACK")
			}
			if len(m.All("Route")) == 0 && strings.Contains(p.saw(), "INVITE+auth") {
				p.log("NOROUTE")
			}
		case "BYE":
			p.log("BYE")
			reply(200, "OK", nil)
		}
	}
}

// fakeRealtime is a WebSocket server speaking just enough of the Realtime API.
func fakeRealtime(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer sk-test" || r.URL.Query().Get("model") != "gpt-realtime-test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, brw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		brw.Flush()
		ws := &wsConn{conn: conn, r: brw.Reader}
		write := func(v any) { // server frames are not masked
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
		sawSetup, replied := false, false
		for {
			msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var e struct {
				Type    string
				Session struct {
					Audio struct {
						Input struct{ Format struct{ Type string } }
					}
				}
			}
			json.Unmarshal(msg, &e)
			switch e.Type {
			case "session.update":
				sawSetup = e.Session.Audio.Input.Format.Type == "audio/pcmu"
				write(map[string]any{"type": "session.updated"})
			case "input_audio_buffer.append":
				if !sawSetup || replied {
					continue
				}
				replied = true
				write(map[string]any{"type": "input_audio_buffer.speech_started"})
				write(map[string]any{"type": "conversation.item.input_audio_transcription.completed", "transcript": "Ресторан Нана, слушаю"})
				write(map[string]any{"type": "response.output_audio.delta", "delta": base64.StdEncoding.EncodeToString([]byte(strings.Repeat("Z", 480)))})
				write(map[string]any{"type": "response.output_audio_transcript.done", "transcript": "Здравствуйте! Это Ziz…"})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "finish_call", "call_id": "c1",
					"arguments": `{"status":"confirmed","summary":"Столик на 4 сегодня в 19:00 на имя Рауан",` +
						`"starts_at":"2026-11-13 19:00","address":"ул. Кунаева, 10","people":4}`})
			}
		}
	}))
}

func TestCallEndToEnd(t *testing.T) {
	sipConn, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer sipConn.Close()
	calleeRTP, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer calleeRTP.Close()
	pbx := &fakePBX{t: t, conn: sipConn, rtp: calleeRTP}
	go pbx.run()

	// what the callee hears
	var heard []byte
	var hmu sync.Mutex
	go func() {
		buf := make([]byte, 2048)
		for {
			n, _, err := calleeRTP.ReadFromUDP(buf)
			if err != nil {
				return
			}
			if pl, _, ok := rtpPayload(buf[:n]); ok {
				hmu.Lock()
				heard = append(heard, pl...)
				hmu.Unlock()
			}
		}
	}()

	rtSrv := fakeRealtime(t)
	defer rtSrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Config{Mode: ModeTest, TestTo: "+77713061616", OpenAIKey: "sk-test", Model: "gpt-realtime-test", Voice: "marin",
		Account: Account{Server: sipConn.LocalAddr().String(), User: "560107-100", Password: "secret"}}, log)
	s.RT.URL = "ws" + strings.TrimPrefix(rtSrv.URL, "http")

	done := make(chan Result, 1)
	target, err := s.Start(context.Background(), Request{Owner: "tg:1", OnBehalf: "Рауан", Business: "Nana", Phone: "+77765998855",
		Purpose: "столик на 4 сегодня в 19:00"}, func(_ Request, r Result) { done <- r })
	if err != nil || target != "+77713061616" {
		t.Fatalf("start: %v %s", err, target)
	}
	if _, err := s.Start(context.Background(), Request{Phone: "+77011112233"}, nil); err == nil {
		t.Fatal("a second call at the same time must be refused")
	}

	var res Result
	select {
	case res = <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("call did not finish; pbx saw: %s", pbx.saw())
	}
	if res.Status != "confirmed" || !strings.Contains(res.Summary, "19:00") || len(res.Transcript) != 2 ||
		res.Transcript[0].Who != "them" || res.Transcript[1].Who != "ziz" {
		t.Fatalf("result = %+v", res)
	}
	if res.StartsAt != "2026-11-13 19:00" || res.Address != "ул. Кунаева, 10" || res.People != 4 {
		t.Fatalf("structured booking fields = %+v", res)
	}
	time.Sleep(100 * time.Millisecond)
	saw := pbx.saw()
	for _, want := range []string{"INVITE", "ACK407", "INVITE+auth:87713061616", "ACK", "BYE"} {
		if !strings.Contains(saw, want) {
			t.Errorf("pbx did not see %s: %s", want, saw)
		}
	}
	if strings.Contains(saw, "BADAUTH") || strings.Contains(saw, "NOROUTE") {
		t.Errorf("pbx: %s", saw)
	}
	hmu.Lock()
	gotZ := strings.Count(string(heard), "Z")
	hmu.Unlock()
	if gotZ != 480 {
		t.Errorf("callee heard %d bytes of Ziz's voice, want 480", gotZ)
	}
}

func TestCallRejected(t *testing.T) {
	sipConn, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer sipConn.Close()
	go func() {
		buf := make([]byte, 65535)
		for {
			n, from, err := sipConn.ReadFromUDP(buf)
			if err != nil {
				return
			}
			m, _ := parseSIP(append([]byte(nil), buf[:n]...))
			if m == nil || m.Method != "INVITE" {
				continue
			}
			r := &sipMsg{Status: 486, Reason: "Busy Here"}
			r.Add("Via", m.Get("Via"))
			r.Add("From", m.Get("From"))
			r.Add("To", m.Get("To")+";tag=x")
			r.Add("Call-ID", m.Get("Call-ID"))
			r.Add("CSeq", m.Get("CSeq"))
			sipConn.WriteToUDP(r.Bytes(), from)
		}
	}()
	s := New(Config{Mode: ModeLive, OpenAIKey: "k", Model: "m", Account: Account{Server: sipConn.LocalAddr().String(), User: "u", Password: "p"}},
		slog.New(slog.NewTextHandler(io.Discard, nil)))
	res := s.call(context.Background(), Request{Phone: "+77011112233"}, "+77011112233")
	if res.Status != "no_answer" || res.Summary != "занято" {
		t.Fatalf("res = %+v", res)
	}
}

var _ = bufio.NewReader

func TestZadarmaBalance(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// known-good signature for key "k", secret "s", method /v1/info/balance/, no params
		if r.URL.Path != "/v1/info/balance/" || !strings.HasPrefix(r.Header.Get("Authorization"), "k:") {
			http.Error(w, `{"status":"error","message":"bad"}`, 401)
			return
		}
		w.Write([]byte(`{"status":"success","balance":6964.66,"currency":"KZT"}`))
	}))
	defer srv.Close()
	b, err := zadarmaBalance(context.Background(), srv.URL, "k", "s")
	if err != nil || b != "6964.66 KZT" {
		t.Fatalf("%q %v", b, err)
	}
}

func TestG711Decode(t *testing.T) {
	// silence decodes to ~0, full-scale codes to large magnitudes with the right sign
	if v := ulaw(0xFF); v != 0 {
		t.Errorf("ulaw silence = %d", v)
	}
	if v := alaw(0xD5); v < -16 || v > 16 {
		t.Errorf("alaw silence = %d", v)
	}
	if ulaw(0x00) != -32124 || ulaw(0x80) != 32124 {
		t.Errorf("ulaw extremes = %d %d", ulaw(0x00), ulaw(0x80))
	}
	if alaw(0xAA) != 32256 || alaw(0x2A) != -32256 {
		t.Errorf("alaw extremes = %d %d", alaw(0xAA), alaw(0x2A))
	}
	r := &recorder{pt: 0}
	r.add([]byte{0xFF, 0xFF})
	if w := r.WAV(); len(w) != 44+4 || string(w[:4]) != "RIFF" {
		t.Fatalf("wav len %d", len(w))
	}
}
