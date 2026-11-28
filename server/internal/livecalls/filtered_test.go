package livecalls

import (
	"context"
	"testing"
)

type testPhoneTTS struct{ texts []string }

func (s *testPhoneTTS) SynthesizePhone(_ context.Context, text string) ([]byte, error) {
	s.texts = append(s.texts, text)
	return []byte{0, 0, 0, 0, 0, 0}, nil
}
func TestFilteredTurnSynthesizesOnlyGuardedSpeech(t *testing.T) {
	booking := Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия"}
	model := &testTextModel{text: `{"say":"соглашаюсь на депозит 15000","intent":"confirm_booking","details":{"date":"2027-05-15","time":"19:30","people":4,"name":"Алия"}}`}
	tts := &testPhoneTTS{}
	got, err := FilteredTurn(context.Background(), model, tts, booking, "Столик доступен", "ru")
	if err != nil || got.Decision.Intent != NeedOwner {
		t.Fatalf("result=%+v err=%v", got, err)
	}
	if len(tts.texts) != 1 || tts.texts[0] != Hold("ru") {
		t.Fatalf("unapproved speech: %v", tts.texts)
	}
}
func TestFilteredTurnNoAudioAfterCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	tts := &testPhoneTTS{}
	_, err := FilteredTurn(ctx, &testTextModel{}, tts, Booking{Date: "2027-05-15", Time: "19:30", People: 4, Name: "Алия"}, "тест", "ru")
	if err == nil || len(tts.texts) != 0 {
		t.Fatalf("err=%v texts=%v", err, tts.texts)
	}
}
