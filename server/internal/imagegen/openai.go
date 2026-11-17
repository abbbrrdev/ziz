package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/redact"
)

// OpenAIClient talks to OpenAI's image generation endpoint. It always asks
// for a 1024×1024 PNG — the only square size gpt-image-1-mini accepts — and
// lets ToSticker downscale it to the 512×512 messengers require.
type OpenAIClient struct {
	APIKey  string
	Model   string // default "gpt-image-1-mini"
	Quality string // low|medium|high, default "medium"
	BaseURL string
	HTTP    *http.Client
}

// NewOpenAI returns nil when apiKey is empty, so callers can hold a
// *OpenAIClient that's always safe to call Generate on — it just reports
// ErrUnsupported (same convention as internal/speech.New).
func NewOpenAI(apiKey, model string) *OpenAIClient {
	if apiKey == "" {
		return nil
	}
	if model == "" {
		model = "gpt-image-1-mini"
	}
	return &OpenAIClient{
		APIKey: apiKey, Model: model, Quality: "medium", BaseURL: "https://api.openai.com/v1",
		HTTP: &http.Client{Timeout: 90 * time.Second},
	}
}

type generateRequest struct {
	Model        string `json:"model"`
	Prompt       string `json:"prompt"`
	Size         string `json:"size"`
	Quality      string `json:"quality"`
	Background   string `json:"background"`
	OutputFormat string `json:"output_format"`
	N            int    `json:"n"`
}

type generateResponse struct {
	Data []struct {
		B64JSON string `json:"b64_json"`
	} `json:"data"`
}

func (c *OpenAIClient) Generate(ctx context.Context, req Request) (Image, error) {
	if c == nil {
		return Image{}, ErrUnsupported
	}
	if strings.TrimSpace(req.Prompt) == "" {
		return Image{}, fmt.Errorf("imagegen: prompt is required")
	}
	background := req.Background
	if background == "" {
		background = "transparent"
	}
	body := generateRequest{
		Model: c.Model, Prompt: req.Prompt, Size: "1024x1024", Quality: c.Quality,
		Background: background, OutputFormat: "png", N: 1,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return Image{}, err
	}
	resp, err := c.send(ctx, raw)
	if err != nil {
		return Image{}, err
	}
	if len(resp.Data) == 0 || resp.Data[0].B64JSON == "" {
		return Image{}, fmt.Errorf("imagegen: openai returned no image")
	}
	pngBytes, err := base64.StdEncoding.DecodeString(resp.Data[0].B64JSON)
	if err != nil {
		return Image{}, fmt.Errorf("imagegen: decode base64: %w", err)
	}
	return Image{PNG: pngBytes, Width: 1024, Height: 1024}, nil
}

func (c *OpenAIClient) send(ctx context.Context, body []byte) (*generateResponse, error) {
	var lastErr error
	for attempt := range 4 {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(time.Duration(1<<attempt) * time.Second):
			}
		}
		resp, retriable, err := c.do(ctx, body)
		if err == nil {
			return resp, nil
		}
		lastErr = err
		if !retriable {
			return nil, err
		}
	}
	return nil, lastErr
}

func (c *OpenAIClient) do(ctx context.Context, body []byte) (*generateResponse, bool, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/images/generations", bytes.NewReader(body))
	if err != nil {
		return nil, false, redact.Secret(err, c.APIKey)
	}
	httpReq.Header.Set("Authorization", "Bearer "+c.APIKey)
	httpReq.Header.Set("Content-Type", "application/json")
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
	var out generateResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, false, fmt.Errorf("imagegen: decode response: %w", err)
	}
	return &out, false, nil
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
