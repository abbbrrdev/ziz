package voice

import (
	"context"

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
