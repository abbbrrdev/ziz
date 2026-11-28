package voice

import (
	"context"
	"encoding/binary"
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/livecalls"
)

type integrationSTT struct{ n atomic.Int32 }

func (s *integrationSTT) Transcribe(_ context.Context, _ []byte, _ string) (string, error) {
	if s.n.Add(1) == 1 {
		return "да, свободно", nil
	}
	return "бронь оформлена", nil
}

type integrationTTS struct{ texts chan string }

func (t *integrationTTS) SynthesizePhone(_ context.Context, text string) ([]byte, error) {
	t.texts <- text
	return []byte{0, 0, 0, 0, 0, 0}, nil
}

type integrationModel struct{}

func (integrationModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: `{"say":"подтверждаю","intent":"confirm_booking","details":{"date":"2099-05-15","time":"19:30","people":4,"name":"Алия"}}`}}}, nil
}

func TestFilteredRTPSessionRequiresExplicitFinalConfirmation(t *testing.T) {
	server, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	peer, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	media := newRTP(server, peer.LocalAddr().(*net.UDPAddr), 0, nil)
	media.expectedIP = net.ParseIP("127.0.0.1")
	tts := &integrationTTS{texts: make(chan string, 8)}
	stt := &integrationSTT{}
	req := FilteredRequest{Booking: livecalls.Booking{Date: "2099-05-15", Time: "19:30", People: 4, Name: "Алия"}, Language: "ru", STT: stt, Model: integrationModel{}, TTS: tts}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result := make(chan Result, 1)
	go func() { result <- runFilteredSession(ctx, req, media, nil, nil) }()
	waitTTS := func() string {
		t.Helper()
		select {
		case s := <-tts.texts:
			return s
		case <-ctx.Done():
			t.Fatal("timed out waiting for speech")
			return ""
		}
	}
	if got := waitTTS(); got == "" {
		t.Fatal("missing greeting")
	}
	time.Sleep(80 * time.Millisecond)
	seq := uint16(0)
	sendFrame := func(f []byte) {
		t.Helper()
		for off := 0; off < len(f); off += 80 {
			p := make([]byte, 12+80)
			p[0] = 0x80
			binary.BigEndian.PutUint16(p[2:], seq)
			seq++
			copy(p[12:], f[off:off+80])
			if _, e := peer.WriteToUDP(p, server.LocalAddr().(*net.UDPAddr)); e != nil {
				t.Fatal(e)
			}
			time.Sleep(time.Millisecond)
		}
	}
	sendPhrase := func() {
		sendFrame(vadFrame(0, 3000))
		for i := 0; i < filteredSilenceFrames; i++ {
			sendFrame(vadFrame(0, 0))
		}
	}
	sendPhrase()
	if got := waitTTS(); got != "Подтверждаю бронь на согласованных условиях." {
		t.Fatalf("got %q", got)
	}
	select {
	case r := <-result:
		t.Fatalf("availability was reported as booked: %+v", r)
	default:
	}
	time.Sleep(80 * time.Millisecond)
	sendPhrase()
	_ = waitTTS()
	select {
	case r := <-result:
		if r.Status != "confirmed" {
			t.Fatalf("unexpected result %+v", r)
		}
	case <-ctx.Done():
		t.Fatal("call did not finish")
	}
}
