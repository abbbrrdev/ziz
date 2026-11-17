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

// InputSticker is one entry of createNewStickerSet/addStickerToSet's
// "stickers" array. Sticker is always a file_id here — Ziz uploads the PNG
// bytes once via UploadStickerFile and reuses that id, so the set-creation
// calls stay plain JSON instead of multipart.
type InputSticker struct {
	Sticker   string   `json:"sticker"`
	Format    string   `json:"format"` // "static" — the only format задача 37 produces
	EmojiList []string `json:"emoji_list"`
}

// UploadStickerFile uploads one static sticker (PNG, must already be
// 512×512 with one side exactly 512px per Telegram's rules) and returns its
// file_id for CreateNewStickerSet/AddStickerToSet.
func (c *Client) UploadStickerFile(ctx context.Context, userID int64, png []byte) (string, error) {
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	if err := w.WriteField("user_id", strconv.FormatInt(userID, 10)); err != nil {
		return "", err
	}
	if err := w.WriteField("sticker_format", "static"); err != nil {
		return "", err
	}
	f, err := w.CreateFormFile("sticker", "sticker.png")
	if err != nil {
		return "", err
	}
	if _, err = f.Write(png); err != nil {
		return "", err
	}
	if err = w.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, fmt.Sprintf("%s/bot%s/uploadStickerFile", c.BaseURL, c.Token), &body)
	if err != nil {
		return "", redact.Secret(err, c.Token)
	}
	req.Header.Set("Content-Type", w.FormDataContentType())
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return "", redact.Secret(err, c.Token)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return "", err
	}
	var env struct {
		OK          bool   `json:"ok"`
		ErrorCode   int    `json:"error_code"`
		Description string `json:"description"`
		Result      struct {
			FileID string `json:"file_id"`
		} `json:"result"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("telegram: HTTP %d: decode: %w", resp.StatusCode, err)
	}
	if !env.OK {
		return "", &apiError{Code: env.ErrorCode, Desc: env.Description}
	}
	return env.Result.FileID, nil
}

// CreateNewStickerSet starts a sticker set owned by userID with its first
// sticker(s) already in it. name must already carry the required
// "_by_<botname>" suffix (see StickerSetName).
func (c *Client) CreateNewStickerSet(ctx context.Context, userID int64, name, title string, stickers []InputSticker) error {
	return c.call(ctx, "createNewStickerSet", map[string]any{
		"user_id": userID, "name": name, "title": title, "stickers": stickers,
	}, nil)
}

// AddStickerToSet appends one more sticker to an already-created set.
func (c *Client) AddStickerToSet(ctx context.Context, userID int64, name string, sticker InputSticker) error {
	return c.call(ctx, "addStickerToSet", map[string]any{
		"user_id": userID, "name": name, "sticker": sticker,
	}, nil)
}
