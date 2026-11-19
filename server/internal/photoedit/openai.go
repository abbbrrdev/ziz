package photoedit

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// OpenAIEditor talks to OpenAI's images.edit endpoint — the same
// ZIZ_IMAGE_PROVIDER=openai/ZIZ_IMAGE_MODEL as internal/imagegen's stickers
// (задача 37), but images/edits takes an input photo instead of a bare
// text prompt.
type OpenAIEditor struct {
	APIKey  string
	Model   string
	BaseURL string
	HTTP    *http.Client
}

// NewOpenAIEditor returns nil when apiKey is empty, so callers can hold a
// *OpenAIEditor that's always safe to call Edit on — same convention as
// imagegen.NewOpenAI.
func NewOpenAIEditor(apiKey, model string) *OpenAIEditor {
	if apiKey == "" {
		return nil
	}
	if model == "" {
		model = "gpt-image-1-mini"
	}
	return &OpenAIEditor{APIKey: apiKey, Model: model, BaseURL: "https://api.openai.com/v1", HTTP: &http.Client{Timeout: 90 * time.Second}}
}

func (c *OpenAIEditor) Edit(ctx context.Context, req Request) (Result, error) {
	if c == nil {
		return Result{}, ErrUnsupported
	}
	prompt := ActionPrompt(req.Action)
	if prompt == "" {
		return Result{}, fmt.Errorf("imagegen: unsupported action %q", req.Action)
	}
	if len(req.Image) == 0 {
		return Result{}, fmt.Errorf("imagegen: image is required")
	}
	body, contentType, err := editForm(c.Model, prompt, ProviderBackground(req.Action), req.Image, req.MIME)
	if err != nil {
		return Result{}, err
	}
	raw, err := c.send(ctx, body, contentType)
	if err != nil {
		return Result{}, err
	}
	var out struct {
		Data []struct {
			B64JSON string `json:"b64_json"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return Result{}, fmt.Errorf("imagegen: decode response: %w", err)
	}
	if len(out.Data) == 0 || out.Data[0].B64JSON == "" {
		return Result{}, fmt.Errorf("imagegen: openai returned no image")
	}
	png, err := base64.StdEncoding.DecodeString(out.Data[0].B64JSON)
	if err != nil {
		return Result{}, fmt.Errorf("imagegen: decode base64: %w", err)
	}
	return Result{Image: png, MIME: "image/png"}, nil
}

// editForm builds the multipart/form-data body images/edits requires —
// unlike images/generations (plain JSON), an edit call must upload the
// source photo itself.
func editForm(model, prompt, background string, image []byte, mime string) ([]byte, string, error) {
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	fields := map[string]string{
		"model": model, "prompt": prompt, "background": background,
		"output_format": "png", "size": "auto", "n": "1",
	}
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			return nil, "", err
		}
	}
	part, err := w.CreatePart(imagePartHeader(mime))
	if err != nil {
		return nil, "", err
	}
	if _, err := part.Write(image); err != nil {
		return nil, "", err
	}
	if err := w.Close(); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), w.FormDataContentType(), nil
}

func imagePartHeader(mime string) textproto.MIMEHeader {
	ext := "png"
	if strings.Contains(mime, "jpeg") || strings.Contains(mime, "jpg") {
		ext, mime = "jpg", "image/jpeg"
	} else {
		mime = "image/png"
	}
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image"; filename="photo.%s"`, ext))
	h.Set("Content-Type", mime)
	return h
}

func (c *OpenAIEditor) send(ctx context.Context, body []byte, contentType string) (json.RawMessage, error) {
	var lastErr error
	for attempt := range 4 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1<<attempt) * time.Second):
			}
		}
		raw, retriable, err := c.do(ctx, body, contentType)
		if err == nil {
			return raw, nil
		}
		lastErr = err
		if !retriable {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *OpenAIEditor) do(ctx context.Context, body []byte, contentType string) (json.RawMessage, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/images/edits", bytes.NewReader(body))
	if err != nil {
		return nil, false, redact.Secret(err, c.APIKey)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Content-Type", contentType)
	httpResp, err := c.HTTP.Do(httpReq)
	if err != nil {
		return nil, true, redact.Secret(err, c.APIKey)
	}
	defer httpResp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(httpResp.Body, 24<<20))
	if err != nil {
		return nil, true, err
	}
	if httpResp.StatusCode != http.StatusOK {
		msg := parseErrorMessage(raw)
		retriable := httpResp.StatusCode == http.StatusTooManyRequests || httpResp.StatusCode >= 500
		return nil, retriable, fmt.Errorf("imagegen: openai HTTP %d: %s", httpResp.StatusCode, msg)
	}
	return raw, false, nil
}

func parseErrorMessage(raw []byte) string {
	var env struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &env) == nil && env.Error.Message != "" {
		return env.Error.Message
	}
	if len(raw) > 300 {
		raw = raw[:300]
	}
	return string(raw)
}
