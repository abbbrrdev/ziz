package voice

import (
	"context"
	"errors"

	"github.com/rauan/ziz/internal/livecalls"
)

// filteredTurnAudio is the only planned path from model output to the phone:
// text-only model -> deterministic guard -> TTS -> G.711. It is intentionally
// not wired into the SIP loop until confirmation, cancellation and provenance
// are all integrated.
func filteredTurnAudio(ctx context.Context, model livecalls.TextModel, tts livecalls.PhoneTTS, booking livecalls.Booking, heard, lang string, pt int) (livecalls.Decision, []byte, error) {
	result, err := livecalls.FilteredTurn(ctx, model, tts, booking, heard, lang)
	if err != nil {
		return livecalls.Decision{}, nil, err
	}
	audio, err := phonePCM(result.PCM, pt)
	if err != nil {
		return livecalls.Decision{}, nil, err
	}
	return result.Decision, audio, nil
}

// phoneTranscriber accepts bounded complete speech segments, not model audio.
type phoneTranscriber interface {
	Transcribe(context.Context, []byte, string) (string, error)
}

// filteredAudioTurn composes a WAV segment into STT, text-only model, guard,
// TTS and phone codec. It has no access to an RTP sink.
func filteredAudioTurn(ctx context.Context, stt phoneTranscriber, model livecalls.TextModel, tts livecalls.PhoneTTS, booking livecalls.Booking, wav []byte, lang string, pt int) (livecalls.Decision, []byte, error) {
	if stt == nil || len(wav) < 44 || len(wav) > 300_044 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" {
		return livecalls.Decision{}, nil, errors.New("invalid phone audio segment")
	}
	if err := ctx.Err(); err != nil {
		return livecalls.Decision{}, nil, err
	}
	heard, err := stt.Transcribe(ctx, wav, "audio/wav")
	if err != nil {
		return livecalls.Decision{}, nil, err
	}
	if err = ctx.Err(); err != nil {
		return livecalls.Decision{}, nil, err
	}
	return filteredTurnAudio(ctx, model, tts, booking, heard, lang, pt)
}
