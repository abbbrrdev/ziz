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
	"github.com/rauan/ziz/internal/render"
)

// SendPhoto delivers a PNG screenshot with an optional caption.
func (c *Client) SendPhoto(ctx context.Context, chatID int64, png []byte, caption string) error {
	err := c.sendPhoto(ctx, chatID, png, render.Telegram(caption), true)
	if isParseError(err) {
		return c.sendPhoto(ctx, chatID, png, render.Plain(caption), false)
	}
	return err
}

func (c *Client) sendPhoto(ctx context.Context, chatID int64, png []byte, caption string, html bool) error {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	_ = w.WriteField("chat_id", strconv.FormatInt(chatID, 10))
	if caption != "" {
		_ = w.WriteField("caption", caption)
	}
	if html {
		_ = w.WriteField("parse_mode", "HTML")
	}
	f, err := w.CreateFormFile("photo", "browser.png")
	if err != nil {
		return err
	}
	if _, err = f.Write(png); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/sendPhoto", c.BaseURL, c.Token), &body)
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
