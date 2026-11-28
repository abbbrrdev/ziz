package voice

import (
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
	"testing"
	"time"

	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/ws"
)

func TestElderInstructionsAreSimpleAndNameTheElder(t *testing.T) {
	e := elder.Elder{Name: "Роза апа", Language: "ru", Helpers: []elder.Helper{{Handle: "tg:1", Name: "Рауан"}}}
	now := time.Date(2026, 11, 14, 20, 0, 0, 0, time.UTC)

	in := elderIncomingInstructions(e, now)
	if !strings.Contains(in, "Роза апа") || !strings.Contains(in, "медленно") {
		t.Fatalf("incoming instructions missing elder name or slow-speech rule: %q", in)
	}

	rem := elderCallInstructions("вечерние таблетки", e, now)
	if !strings.Contains(rem, "вечерние таблетки") || !strings.Contains(rem, "Роза апа") {
		t.Fatalf("reminder instructions missing the reminder text or the elder's name: %q", rem)
	}

	consent := elderConsentInstructions(e, "Рауан", now)
	if !strings.Contains(consent, "Рауан") || !strings.Contains(consent, "соглас") {
		t.Fatalf("consent instructions missing the helper's name or the consent ask: %q", consent)
	}
	for _, area := range []string{elder.AreaHelp, elder.AreaAlerts, elder.AreaDigest} {
		if !strings.Contains(consent, `area="`+area+`"`) {
			t.Fatalf("consent instructions must ask about area %q separately: %q", area, consent)
		}
	}
}

func TestElderLanguageLineSwitchesToKazakh(t *testing.T) {
	ru := elderLanguageLine(elder.Elder{Language: "ru"})
	kk := elderLanguageLine(elder.Elder{Language: "kk"})
	if !strings.Contains(ru, "по-русски") || kk != "- Говори по-казахски." {
		t.Fatalf("language lines: ru=%q kk=%q", ru, kk)
	}
}

func TestConsentAnswerToolHandlerRecordsAnswersAndEnds(t *testing.T) {
	var outcome toolOutcome
	h := consentAnswerToolHandler(&outcome)
	out, hangup, speak := h(context.Background(), "", "set_consent_answer", `{"area":"help","consent":true}`)
	if outcome.ConsentAnswers[elder.AreaHelp] != true || hangup || speak || out == "" {
		t.Fatalf("help=true: answers=%v hangup=%v speak=%v out=%q", outcome.ConsentAnswers, hangup, speak, out)
	}
	h(context.Background(), "", "set_consent_answer", `{"area":"alerts","consent":false}`)
	h(context.Background(), "", "set_consent_answer", `{"area":"digest","consent":true}`)
	if outcome.ConsentAnswers[elder.AreaAlerts] != false || outcome.ConsentAnswers[elder.AreaDigest] != true {
		t.Fatalf("answers = %v", outcome.ConsentAnswers)
	}
	if _, _, _ = h(context.Background(), "", "set_consent_answer", `{"area":"money","consent":true}`); len(outcome.ConsentAnswers) != 3 {
		t.Fatal("an unknown area must not be recorded")
	}
	out, hangup, _ = h(context.Background(), "", "end_consent_call", `{}`)
	if outcome.Status != "done" || !hangup || out == "" {
		t.Fatalf("end_consent_call: status=%q hangup=%v out=%q", outcome.Status, hangup, out)
	}
}

func TestElderIdentifyFromCallerRequiresConsent(t *testing.T) {
	identify := func(phone string) (elder.Elder, bool) {
		switch phone {
		case "77011111111":
			return elder.Elder{Phone: "+77011111111", ConsentHelp: true}, true
		case "77022222222":
			return elder.Elder{Phone: "+77022222222", ConsentHelp: false}, true
		}
		return elder.Elder{}, false
	}
	if _, ok := elderIdentifyFromCaller(identify, "77011111111"); !ok {
		t.Fatal("a consented elder must be identified")
	}
	if _, ok := elderIdentifyFromCaller(identify, "77022222222"); ok {
		t.Fatal("an unconsented profile must be treated as a stranger")
	}
	if _, ok := elderIdentifyFromCaller(identify, "77099999999"); ok {
		t.Fatal("an unknown number must not match")
	}
	if _, ok := elderIdentifyFromCaller(nil, "77011111111"); ok {
		t.Fatal("a nil IdentifyElder must never match")
	}
}

// TestIncomingCallElder exercises the real incoming-call branch selection in
// handleIncoming: Identify finds nothing, IdentifyElder does, and the call
// goes through ask_ziz exactly like a known caller — see
// internal/agent/elder.go for where the anti-fraud/emergency guard lives.
func TestIncomingCallElder(t *testing.T) {
	pbxConn, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer pbxConn.Close()
	callerRTP, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer callerRTP.Close()
	f := &fakeTelco{t: t, conn: pbxConn, callerRTP: callerRTP}
	go f.run()

	rtSrv := fakeRealtimeAskZiz(t)
	defer rtSrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Config{Direct: true, Mode: ModeTest, TestTo: "+77713061616", OpenAIKey: "sk-test", Model: "gpt-realtime-test", Voice: "marin",
		Account: Account{Server: pbxConn.LocalAddr().String(), User: "560107-100", Password: "secret"}}, log)
	s.RT.URL = "ws" + strings.TrimPrefix(rtSrv.URL, "http")

	var gotOwner string
	s.Assistant = func(_ context.Context, owner, request string) (string, error) {
		gotOwner = owner
		return "сделал, всё хорошо", nil
	}
	s.Identify = func(string) (string, bool) { return "", false } // not a registered chat user
	s.IdentifyElder = func(phone string) (elder.Elder, bool) {
		if phone == "77011234567" {
			return elder.Elder{Phone: "+77011234567", Name: "Роза апа", ConsentHelp: true,
				Helpers: []elder.Helper{{Handle: "tg:1", Name: "Рауан"}}}, true
		}
		return elder.Elder{}, false
	}

	results := make(chan IncomingResult, 1)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		if err := s.Listen(ctx, func(r IncomingResult) { results <- r }); err != nil && ctx.Err() == nil {
			t.Errorf("listen: %v", err)
		}
	}()

	deadline := time.Now().Add(3 * time.Second)
	for !strings.Contains(f.saw(), "REGISTER") && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	f.sendInvite(callerRTP.LocalAddr().(*net.UDPAddr).Port)

	var res IncomingResult
	select {
	case res = <-results:
	case <-time.After(15 * time.Second):
		t.Fatalf("call did not finish; telco saw: %s", f.saw())
	}
	if !res.Known || res.Handle != "+77011234567" {
		t.Fatalf("result = %+v", res)
	}
	if gotOwner != "+77011234567" {
		t.Fatalf("assistant called with owner=%q, want the elder's phone as her handle", gotOwner)
	}
}

// fakeRealtimeConsent answers a consent call: yes to help and digest, no to
// alerts, then ends the call — exercising all three set_consent_answer
// calls before end_consent_call.
func fakeRealtimeConsent(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sum := sha1.Sum([]byte(r.Header.Get("Sec-WebSocket-Key") + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
		conn, brw, _ := w.(http.Hijacker).Hijack()
		defer conn.Close()
		fmt.Fprintf(brw, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
			base64.StdEncoding.EncodeToString(sum[:]))
		brw.Flush()
		ws := ws.FromConn(conn, brw.Reader)
		write := func(v any) {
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
		done := false
		for {
			msg, err := ws.ReadMessage()
			if err != nil {
				return
			}
			var e struct{ Type string }
			json.Unmarshal(msg, &e)
			switch e.Type {
			case "session.update":
				write(map[string]any{"type": "session.updated"})
			case "input_audio_buffer.append":
				if done {
					continue
				}
				done = true
				write(map[string]any{"type": "response.output_audio_transcript.done", "transcript": "Да, конечно, спасибо!"})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "set_consent_answer", "call_id": "c1",
					"arguments": `{"area":"help","consent":true}`})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "set_consent_answer", "call_id": "c2",
					"arguments": `{"area":"alerts","consent":false}`})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "set_consent_answer", "call_id": "c3",
					"arguments": `{"area":"digest","consent":true}`})
				write(map[string]any{"type": "response.function_call_arguments.done", "name": "end_consent_call", "call_id": "c4",
					"arguments": `{}`})
			}
		}
	}))
}

// TestOutboundElderConsentCall exercises the ElderConsent branch of call():
// Ziz dials the elder, she answers all three questions, and
// Result.ConsentAnswers carries them back — app.onElderConsentDone reads
// exactly this.
func TestOutboundElderConsentCall(t *testing.T) {
	sipConn, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer sipConn.Close()
	calleeRTP, _ := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	defer calleeRTP.Close()
	pbx := &fakePBX{t: t, conn: sipConn, rtp: calleeRTP}
	go pbx.run()

	rtSrv := fakeRealtimeConsent(t)
	defer rtSrv.Close()

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := New(Config{Direct: true, Mode: ModeTest, TestTo: "+77713061616", OpenAIKey: "sk-test", Model: "gpt-realtime-test", Voice: "marin",
		Account: Account{Server: sipConn.LocalAddr().String(), User: "560107-100", Password: "secret"}}, log)
	s.RT.URL = "ws" + strings.TrimPrefix(rtSrv.URL, "http")

	done := make(chan Result, 1)
	_, err := s.Start(context.Background(), Request{
		Phone: "+77011234567", ElderConsent: true, ElderHelper: "Рауан",
		Elder: elder.Elder{Name: "Роза апа", Phone: "+77011234567"},
	}, func(_ Request, r Result) { done <- r })
	if err != nil {
		t.Fatal(err)
	}

	var res Result
	select {
	case res = <-done:
	case <-time.After(15 * time.Second):
		t.Fatalf("call did not finish; pbx saw: %s", pbx.saw())
	}
	if res.Status != "done" {
		t.Fatalf("result = %+v, want status=done", res)
	}
	want := map[string]bool{elder.AreaHelp: true, elder.AreaAlerts: false, elder.AreaDigest: true}
	if len(res.ConsentAnswers) != 3 {
		t.Fatalf("ConsentAnswers = %v, want %v", res.ConsentAnswers, want)
	}
	for area, v := range want {
		if res.ConsentAnswers[area] != v {
			t.Errorf("ConsentAnswers[%q] = %v, want %v", area, res.ConsentAnswers[area], v)
		}
	}
}
