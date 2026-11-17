package memory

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
	"github.com/rauan/ziz/internal/usage"
)

// OpenAIEmbedder calls OpenAI's embeddings endpoint. It is intentionally
// independent from the chat provider: an Anthropic chat deployment may still
// choose this existing OpenAI account for embeddings.
type OpenAIEmbedder struct {
	Key     string
	Model   string
	BaseURL string
	HTTP    *http.Client
	Usage   *usage.Recorder
}

func NewOpenAIEmbedder(key, model string, meters ...*usage.Recorder) *OpenAIEmbedder {
	var meter *usage.Recorder
	if len(meters) > 0 {
		meter = meters[0]
	}
	return &OpenAIEmbedder{Key: key, Model: model, BaseURL: "https://api.openai.com/v1", HTTP: &http.Client{Timeout: 30 * time.Second}, Usage: meter}
}

func (e *OpenAIEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if e == nil || strings.TrimSpace(e.Key) == "" {
		return nil, errors.New("OpenAI embeddings need OPENAI_API_KEY")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	body, err := json.Marshal(map[string]any{"model": e.Model, "input": texts, "encoding_format": "float"})
	if err != nil {
		return nil, err
	}
	url := strings.TrimRight(e.BaseURL, "/") + "/embeddings"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return nil, redact.Secret(err, e.Key)
	}
	req.Header.Set("Authorization", "Bearer "+e.Key)
	req.Header.Set("Content-Type", "application/json")
	resp, err := client(e.HTTP).Do(req)
	if err != nil {
		return nil, redact.Secret(err, e.Key)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, responseError(resp)
	}
	var decoded struct {
		Data []struct {
			Index     int       `json:"index"`
			Embedding []float32 `json:"embedding"`
		} `json:"data"`
		Usage struct {
			PromptTokens int64 `json:"prompt_tokens"`
		} `json:"usage"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&decoded); err != nil {
		return nil, err
	}
	if len(decoded.Data) != len(texts) {
		return nil, fmt.Errorf("OpenAI embeddings: got %d vectors for %d texts", len(decoded.Data), len(texts))
	}
	out := make([][]float32, len(texts))
	for _, item := range decoded.Data {
		if item.Index < 0 || item.Index >= len(out) || len(item.Embedding) == 0 {
			return nil, errors.New("OpenAI embeddings: invalid response")
		}
		out[item.Index] = item.Embedding
	}
	if e.Usage != nil {
		if _, err := e.Usage.RecordContext(ctx, usage.Event{Provider: "openai", Model: e.Model, Requests: 1, InputTokens: decoded.Usage.PromptTokens, Feature: usage.FeatureMemory}); err != nil {
			// The successful embedding remains useful even if local accounting is unavailable.
		}
	}
	return out, nil
}

// OllamaEmbedder uses Ollama's /api/embed endpoint, not its OpenAI-compatible
// chat endpoint. bge-m3 and nomic-embed-text both support this API.
type OllamaEmbedder struct {
	Model string
	URL   string
	HTTP  *http.Client
}

func NewOllamaEmbedder(url, model string) *OllamaEmbedder {
	return &OllamaEmbedder{URL: strings.TrimRight(url, "/"), Model: model, HTTP: &http.Client{Timeout: 45 * time.Second}}
}

func (e *OllamaEmbedder) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	if e == nil || strings.TrimSpace(e.URL) == "" || strings.TrimSpace(e.Model) == "" {
		return nil, errors.New("Ollama embeddings need URL and model")
	}
	if len(texts) == 0 {
		return nil, nil
	}
	body, err := json.Marshal(map[string]any{"model": e.Model, "input": texts})
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, e.URL+"/api/embed", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client(e.HTTP).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, responseError(resp)
	}
	var decoded struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 16<<20)).Decode(&decoded); err != nil {
		return nil, err
	}
	if len(decoded.Embeddings) != len(texts) {
		return nil, fmt.Errorf("Ollama embeddings: got %d vectors for %d texts", len(decoded.Embeddings), len(texts))
	}
	for _, v := range decoded.Embeddings {
		if len(v) == 0 {
			return nil, errors.New("Ollama embeddings: empty vector")
		}
	}
	return decoded.Embeddings, nil
}

func client(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return http.DefaultClient
}

func responseError(resp *http.Response) error {
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	return fmt.Errorf("embeddings HTTP %s: %s", resp.Status, strings.TrimSpace(string(b)))
}
