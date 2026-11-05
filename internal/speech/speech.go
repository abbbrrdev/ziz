// Package speech transcribes voice messages via OpenAI's audio transcription
// endpoint (POST /v1/audio/transcriptions, multipart). The language is never
// fixed — Ziz's users mix Russian, Kazakh and English, so the model detects
// it itself.
package speech

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// ErrUnsupported is what Transcribe returns on a nil *Client — e.g. Ziz runs
// on ZIZ_PROVIDER=anthropic and there's no OPENAI_API_KEY to transcribe with.
var ErrUnsupported = errors.New("голосовые сообщения сейчас не поддерживаются")

type Client struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

// New returns nil when apiKey is empty, so callers can hold a *Client that's
// always safe to call Transcribe on — it just reports ErrUnsupported.
func New(apiKey, model string) *Client {
	if apiKey == "" {
		return nil
	}
	if model == "" {
		model = "gpt-4o-mini-transcribe"
	}
	return &Client{
		APIKey: apiKey, Model: model, BaseURL: "https://api.openai.com/v1",
		HTTP: &http.Client{Timeout: 60 * time.Second},
	}
}

// Transcribe sends audio bytes to OpenAI and returns the recognized text.
func (c *Client) Transcribe(ctx context.Context, audio []byte, mimeType string) (string, error) {
	if c == nil {
		return "", ErrUnsupported
	}
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "voice."+extFromMIME(mimeType))
	if err != nil {
		return "", err
	}
	if _, err := part.Write(audio); err != nil {
		return "", err
	}
	if err := w.WriteField("model", c.Model); err != nil {
		return "", err
	}
	if err := w.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/audio/transcriptions", &body)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	req.Header.Set("Content-Type", w.FormDataContentType())

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("openai: HTTP %d: %s", resp.StatusCode, truncate(string(raw), 300))
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("openai: decode: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

// extFromMIME picks a filename extension OpenAI recognizes from the
// messenger's MIME type (Telegram voice: audio/ogg; WhatsApp: audio/ogg;
// codecs=opus; regular audio uploads: audio/mpeg, audio/mp4, ...).
func extFromMIME(mime string) string {
	mime = strings.ToLower(mime)
	switch {
	case strings.Contains(mime, "ogg"):
		return "ogg"
	case strings.Contains(mime, "mp4"), strings.Contains(mime, "m4a"), strings.Contains(mime, "aac"):
		return "m4a"
	case strings.Contains(mime, "mpeg"), strings.Contains(mime, "mp3"):
		return "mp3"
	case strings.Contains(mime, "wav"):
		return "wav"
	case strings.Contains(mime, "webm"):
		return "webm"
	default:
		return "bin"
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
