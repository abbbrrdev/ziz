package speech

import (
	"context"
	"encoding/json"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestTranscribe(t *testing.T) {
	var gotModel, gotFilename, gotContent string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil {
			t.Fatal(err)
		}
		mr := multipart.NewReader(r.Body, params["boundary"])
		for {
			part, err := mr.NextPart()
			if err != nil {
				break
			}
			switch part.FormName() {
			case "model":
				buf := make([]byte, 64)
				n, _ := part.Read(buf)
				gotModel = string(buf[:n])
			case "file":
				gotFilename = part.FileName()
				buf := make([]byte, 64)
				n, _ := part.Read(buf)
				gotContent = string(buf[:n])
			}
		}
		w.Write([]byte(`{"text":"привет из теста  ","usage":{"total_tokens":12}}`))
	}))
	defer srv.Close()

	c := &Client{APIKey: "sk-test", Model: "gpt-4o-mini-transcribe", BaseURL: srv.URL, HTTP: srv.Client()}
	text, err := c.Transcribe(context.Background(), []byte("fake-audio-bytes"), "audio/ogg; codecs=opus")
	if err != nil {
		t.Fatal(err)
	}
	if text != "привет из теста" {
		t.Fatalf("text = %q", text)
	}
	if gotModel != "gpt-4o-mini-transcribe" {
		t.Fatalf("model = %q", gotModel)
	}
	if gotFilename != "voice.ogg" {
		t.Fatalf("filename = %q", gotFilename)
	}
	if gotContent != "fake-audio-bytes" {
		t.Fatalf("content = %q", gotContent)
	}
}

func TestSynthesizeUsesOggOpusAndCountersOnlyPayload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/audio/speech" || r.Header.Get("Authorization") != "Bearer sk-test" {
			t.Errorf("request = %s %s", r.Method, r.URL.Path)
		}
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "audio/opus")
		_, _ = w.Write([]byte("OggS-fake-opus"))
	}))
	defer srv.Close()
	c := &Client{APIKey: "sk-test", TTSVoice: "alloy", BaseURL: srv.URL, HTTP: srv.Client()}
	audio, err := c.Synthesize(context.Background(), "Сәлеметсіз бе", 0.8)
	if err != nil {
		t.Fatal(err)
	}
	if string(audio[:4]) != "OggS" || got["response_format"] != "opus" || got["speed"] != 0.8 || got["voice"] != "alloy" {
		t.Fatalf("audio=%q payload=%v", audio, got)
	}
}

func TestTranscribeHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"Unsupported file format txt"}}`))
	}))
	defer srv.Close()
	c := &Client{APIKey: "sk-test", Model: "m", BaseURL: srv.URL, HTTP: srv.Client()}
	_, err := c.Transcribe(context.Background(), []byte("x"), "text/plain")
	if err == nil || !strings.Contains(err.Error(), "Unsupported file format") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewWithoutKeyIsUnsupported(t *testing.T) {
	c := New("", "")
	if c != nil {
		t.Fatalf("expected nil client, got %+v", c)
	}
	if _, err := c.Transcribe(context.Background(), []byte("x"), "audio/ogg"); err != ErrUnsupported {
		t.Fatalf("err = %v, want ErrUnsupported", err)
	}
}

func TestNewDefaultsModel(t *testing.T) {
	c := New("sk-test", "")
	if c.Model != "gpt-4o-mini-transcribe" {
		t.Fatalf("model = %q", c.Model)
	}
}

func TestExtFromMIME(t *testing.T) {
	cases := map[string]string{
		"audio/ogg; codecs=opus": "ogg",
		"audio/ogg":              "ogg",
		"audio/mp4":              "m4a",
		"audio/mpeg":             "mp3",
		"audio/wav":              "wav",
		"audio/webm":             "webm",
		"application/weird":      "bin",
	}
	for in, want := range cases {
		if got := extFromMIME(in); got != want {
			t.Errorf("extFromMIME(%q) = %q, want %q", in, got, want)
		}
	}
}
