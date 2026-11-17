package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func solidPNG(t *testing.T, size int, c color.NRGBA) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, size, size))
	for y := range size {
		for x := range size {
			img.Set(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestOpenAIClientGenerate(t *testing.T) {
	want := solidPNG(t, 1024, color.NRGBA{R: 10, G: 20, B: 30, A: 255})
	var gotBody generateRequest
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Fatal(err)
		}
		_ = json.NewEncoder(w).Encode(generateResponse{Data: []struct {
			B64JSON string `json:"b64_json"`
		}{{B64JSON: base64.StdEncoding.EncodeToString(want)}}})
	}))
	defer srv.Close()

	c := NewOpenAI("test-key", "")
	c.BaseURL = srv.URL
	img, err := c.Generate(context.Background(), Request{Prompt: "кот в тымаке, привет"})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(img.PNG, want) {
		t.Error("returned PNG bytes don't match")
	}
	if img.Width != 1024 || img.Height != 1024 {
		t.Errorf("Width/Height = %d/%d, want 1024/1024", img.Width, img.Height)
	}
	if gotBody.Size != "1024x1024" || gotBody.Background != "transparent" || gotBody.OutputFormat != "png" {
		t.Errorf("unexpected request body: %+v", gotBody)
	}
}

func TestOpenAIClientGenerateEmptyPrompt(t *testing.T) {
	c := NewOpenAI("test-key", "")
	if _, err := c.Generate(context.Background(), Request{}); err == nil {
		t.Error("expected an error for an empty prompt")
	}
}

func TestOpenAIClientNilIsUnsupported(t *testing.T) {
	var c *OpenAIClient
	if _, err := c.Generate(context.Background(), Request{Prompt: "x"}); err != ErrUnsupported {
		t.Errorf("got %v, want ErrUnsupported", err)
	}
	if NewOpenAI("", "") != nil {
		t.Error("NewOpenAI with an empty key should return nil")
	}
}

func TestOpenAIClientGeneratePolicyRefusal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"Your request was rejected by our safety system."}}`))
	}))
	defer srv.Close()

	c := NewOpenAI("test-key", "")
	c.BaseURL = srv.URL
	_, err := c.Generate(context.Background(), Request{Prompt: "знаменитость X"})
	if err == nil || !strings.Contains(err.Error(), "safety") {
		t.Errorf("got %v, want an error mentioning the safety rejection", err)
	}
}
