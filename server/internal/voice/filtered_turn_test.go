package voice

import (
	"context"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/livecalls"
)

type filteredFakeModel struct{ text string }

func (f filteredFakeModel) Create(context.Context, claude.Request) (*claude.Response, error) {
	return &claude.Response{Content: []claude.Block{{Type: "text", Text: f.text}}}, nil
}

type filteredFakeTTS struct{ got string }

func (f *filteredFakeTTS) SynthesizePhone(_ context.Context, text string) ([]byte, error) {
	f.got = text
	return []byte{0, 0, 0, 0, 0, 0}, nil
}
func TestFilteredTurnAudioNeverSynthesizesModelWords(t *testing.T) {
	model := filteredFakeModel{text: `{"say":"Соглашаюсь на депозит 15000","intent":"confirm_booking","details":{"date":"2027-05-15","time":"19:30","people":4,"name":"Алия"}}`}
	tts := &filteredFakeTTS{}
	b := livecalls.Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия"}
	decision, audio, err := filteredTurnAudio(context.Background(), model, tts, b, "Столик доступен", "ru", 0)
	if err != nil || decision.Intent != livecalls.NeedOwner || len(audio) != 1 || tts.got != livecalls.Hold("ru") {
		t.Fatalf("decision=%+v audio=%d spoken=%q err=%v", decision, len(audio), tts.got, err)
	}
}

type filteredFakeSTT struct {
	text  string
	calls int
}

func (f *filteredFakeSTT) Transcribe(_ context.Context, _ []byte, mime string) (string, error) {
	f.calls++
	if mime != "audio/wav" {
		panic("wrong MIME")
	}
	return f.text, nil
}
func TestFilteredAudioTurnUsesFixedHoldForDeposit(t *testing.T) {
	wav := make([]byte, 44)
	copy(wav, []byte("RIFF"))
	copy(wav[8:], []byte("WAVE"))
	stt := &filteredFakeSTT{text: "Нужен депозит"}
	tts := &filteredFakeTTS{}
	b := livecalls.Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия"}
	d, a, err := filteredAudioTurn(context.Background(), stt, filteredFakeModel{}, tts, b, wav, "ru", 0)
	if err != nil || stt.calls != 1 || d.Intent != livecalls.NeedOwner || tts.got != livecalls.Hold("ru") || len(a) != 1 {
		t.Fatalf("decision=%+v err=%v", d, err)
	}
	if _, _, err = filteredAudioTurn(context.Background(), stt, filteredFakeModel{}, tts, b, []byte("bad"), "ru", 0); err == nil {
		t.Fatal("invalid audio accepted")
	}
}
