package speech

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSynthesizeVoiceMP3(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Error(err)
		}
		_, _ = w.Write([]byte("ID3-fake-mp3"))
	}))
	defer srv.Close()
	c := &Client{APIKey: "test", TTSVoice: "alloy", BaseURL: srv.URL, HTTP: srv.Client()}
	audio, err := c.SynthesizeVoice(context.Background(), "Привет", 0.8, "nova")
	if err != nil {
		t.Fatal(err)
	}
	if string(audio) != "ID3-fake-mp3" || got["response_format"] != "mp3" || got["voice"] != "nova" || got["speed"] != 0.8 {
		t.Fatalf("unexpected audio or request: %q %v", audio, got)
	}
	if _, err = c.SynthesizeVoice(context.Background(), "Привет", 1, ""); err != nil || got["voice"] != "alloy" {
		t.Fatalf("default voice: %v, %v", got, err)
	}
}
func TestSynthesizeVoiceRejectsWrongFormat(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("OggS-not-mp3")) }))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	if _, err := c.SynthesizeVoice(context.Background(), "hello", 1, "nova"); err == nil {
		t.Fatal("accepted Ogg as MP3")
	}
	var nilClient *Client
	if _, err := nilClient.SynthesizeVoice(context.Background(), "hello", 1, "nova"); err != ErrUnsupported {
		t.Fatal(err)
	}
}
