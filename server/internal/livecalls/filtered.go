package livecalls

import (
	"context"
	"errors"
)

// PhoneTTS accepts only server-selected text and returns 24 kHz PCM.
type PhoneTTS interface {
	SynthesizePhone(context.Context, string) ([]byte, error)
}

type FilteredResult struct {
	Decision Decision
	PCM      []byte
}

// FilteredTurn invokes a text-only model, then the deterministic guard, then
// TTS. Raw model text is never passed to the synthesizer or an audio sink.
// The caller must suppress returned audio if the call is no longer active.
func FilteredTurn(ctx context.Context, model TextModel, tts PhoneTTS, booking Booking, heard, lang string) (FilteredResult, error) {
	if tts == nil {
		return FilteredResult{}, errors.New("phone synthesis unavailable")
	}
	decision := Process(ctx, model, booking, heard, lang)
	if err := ctx.Err(); err != nil {
		return FilteredResult{}, err
	}
	pcm, err := tts.SynthesizePhone(ctx, decision.Say)
	if err != nil {
		return FilteredResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return FilteredResult{}, err
	}
	if len(pcm) == 0 || len(pcm)%2 != 0 {
		return FilteredResult{}, errors.New("phone synthesis returned invalid audio")
	}
	return FilteredResult{Decision: decision, PCM: pcm}, nil
}
