package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

const maxPhonePCMBytes = 24_000 * 2 * 30 // at most 30 seconds of mono PCM

// SynthesizePhone synthesizes server-selected text as raw signed 16-bit
// little-endian PCM at 24 kHz, mono. The caller is responsible for choosing
// approved text and converting the samples to the telephone codec.
func (c *Client) SynthesizePhone(ctx context.Context, text string) ([]byte, error) {
	if c == nil {
		return nil, ErrUnsupported
	}
	if strings.TrimSpace(text) == "" || len([]rune(text)) > 600 {
		return nil, errors.New("tts text must contain 1–600 characters")
	}
	payload, err := json.Marshal(map[string]any{
		"model": "tts-1", "voice": c.TTSVoice, "input": text,
		"response_format": "pcm", "speed": 1,
	})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/audio/speech", bytes.NewReader(payload))
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// Do not include provider response bodies: they may contain secrets or text.
		return nil, fmt.Errorf("openai phone tts: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPhonePCMBytes+1))
	if err != nil {
		return nil, redact.Secret(err, c.APIKey)
	}
	if len(data) == 0 || len(data)%2 != 0 || len(data) > maxPhonePCMBytes {
		return nil, errors.New("openai phone tts returned invalid PCM length")
	}
	return data, nil
}
