package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"

	"github.com/rauan/ziz/internal/redact"
)

// SendVoice sends Ogg/Opus as a native Telegram voice note.
func (c *Client) SendVoice(ctx context.Context, chatID int64, data []byte) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	f, err := w.CreateFormFile("voice", "voice.ogg")
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendVoice", c.BaseURL, c.Token), &body)
	if err != nil {
		return redact.Secret(err, c.Token)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return redact.Secret(err, c.Token)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	var env struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
	}
	if err = json.Unmarshal(raw, &env); err != nil {
		return fmt.Errorf("telegram: HTTP %d: decode: %w", resp.StatusCode, err)
	}
	if !env.OK {
		return &apiError{Code: env.ErrorCode, Desc: env.Description}
	}
	return nil
}
