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

// SendDocument delivers an arbitrary file (задача 30's generated
// .xlsx/.docx/.pptx) with its real, human-chosen filename — unlike
// SendPhoto this is never a fixed name like "browser.png", so Telegram
// shows and re-downloads it under the name a person actually recognizes.
func (c *Client) SendDocument(ctx context.Context, chatID int64, filename string, data []byte) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	f, err := w.CreateFormFile("document", filename)
	if err != nil {
		return err
	}
	if _, err = f.Write(data); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendDocument", c.BaseURL, c.Token), &body)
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
