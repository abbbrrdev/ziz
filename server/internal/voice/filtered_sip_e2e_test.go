package voice

import (
	"context"
	"encoding/binary"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/livecalls"
)

// This exercises the actual StartFiltered SIP/RTP transport with a fake PBX,
// plus fake STT/model/TTS. The done callback stands in for the app result sink;
// app chat delivery is verified separately by app tests.
func TestFilteredSIPToResultCallback(t *testing.T) {
	sip, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer sip.Close()
	rtp, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer rtp.Close()
	pbx := &fakePBX{t: t, conn: sip, rtp: rtp}
	go pbx.run()
	svc := New(Config{Mode: ModeTest, TestTo: "+77713061616", Account: Account{Server: sip.LocalAddr().String(), User: "560107-100", Password: "secret"}}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	tts := &integrationTTS{texts: make(chan string, 8)}
	var preflight atomic.Int32
	progress := make(chan string, 4)
	req := FilteredRequest{Owner: "tg:1", Phone: "+77765998855", Booking: livecalls.Booking{Date: "2099-05-15", Time: "19:30", People: 4, Name: "Алия"}, Language: "ru", STT: &integrationSTT{}, Model: integrationModel{}, TTS: tts, BeforeDial: func() error { preflight.Add(1); return nil }, Progress: func(s string) { progress <- s }}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	done := make(chan Result, 1)
	target, err := svc.StartFiltered(ctx, req, func(r Result) { done <- r })
	if err != nil || target != "+77713061616" {
		t.Fatalf("start target=%q err=%v", target, err)
	}
	waitText := func() string {
		t.Helper()
		select {
		case s := <-tts.texts:
			return s
		case <-ctx.Done():
			t.Fatal("speech timeout")
			return ""
		}
	}
	if got := <-progress; got != "dialing" {
		t.Fatalf("progress %q", got)
	}
	if got := <-progress; got != "connected" {
		t.Fatalf("progress %q", got)
	}
	_ = waitText()
	time.Sleep(300 * time.Millisecond)
	dest := pbx.mediaAddr()
	if dest == nil {
		t.Fatal("missing RTP destination")
	}
	seq := uint16(0)
	send := func(frame []byte) {
		t.Helper()
		pkt := make([]byte, 12+len(frame))
		pkt[0] = 0x80
		binary.BigEndian.PutUint16(pkt[2:], seq)
		seq++
		copy(pkt[12:], frame)
		if _, e := rtp.WriteToUDP(pkt, dest); e != nil {
			t.Fatal(e)
		}
		time.Sleep(time.Millisecond)
	}
	phrase := func() {
		send(vadFrame(0, 3000))
		for i := 0; i < filteredSilenceFrames; i++ {
			send(vadFrame(0, 0))
		}
	}
	phrase()
	if got := waitText(); got != "Подтверждаю бронь на согласованных условиях." {
		t.Fatalf("confirmation %q", got)
	}
	select {
	case r := <-done:
		t.Fatalf("result before venue confirmed: %+v", r)
	default:
	}
	time.Sleep(80 * time.Millisecond)
	phrase()
	_ = waitText()
	select {
	case r := <-done:
		if r.Status != "confirmed" || r.Target != "+77713061616" {
			t.Fatalf("callback result %+v", r)
		}
	case <-ctx.Done():
		t.Fatal("result callback timeout")
	}
	if preflight.Load() != 1 {
		t.Fatalf("preflight calls %d", preflight.Load())
	}
	if !strings.Contains(pbx.saw(), "INVITE+auth:87713061616") || strings.Contains(pbx.saw(), "INVITE+auth:877765998855") {
		t.Fatalf("test routing %q", pbx.saw())
	}
}
