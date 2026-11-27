package speech

import (
	"context"
	"strings"
)

// SynthesizeVoice returns MP3 bytes suitable for mobile playback. An empty
// voice uses the client's default; Synthesize continues to return Ogg/Opus.
func (c *Client) SynthesizeVoice(ctx context.Context, text string, speed float64, voice string) ([]byte, error) {
	if c == nil {
		return nil, ErrUnsupported
	}
	if strings.TrimSpace(voice) == "" {
		voice = c.TTSVoice
	}
	return c.synthesize(ctx, text, speed, voice, "mp3")
}

func validAudioFormat(data []byte, format string) bool {
	if format == "opus" {
		return len(data) >= 4 && string(data[:4]) == "OggS"
	}
	if format == "mp3" {
		return len(data) >= 4 && (string(data[:3]) == "ID3" || (data[0] == 0xff && data[1]&0xe0 == 0xe0))
	}
	return false
}
