package speech

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSynthesizePhonePCM(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/audio/speech" || r.Header.Get("Authorization") != "Bearer secret" {
			t.Error("unexpected request")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["response_format"] != "pcm" || body["input"] != "Здравствуйте" || body["voice"] != "alloy" || body["model"] != "tts-1" {
			t.Errorf("unexpected body: %v", body)
		}
		_, _ = w.Write([]byte{1, 2, 3, 4})
	}))
	defer srv.Close()
	c := &Client{APIKey: "secret", TTSVoice: "alloy", BaseURL: srv.URL, HTTP: srv.Client()}
	got, err := c.SynthesizePhone(context.Background(), "Здравствуйте")
	if err != nil || string(got) != string([]byte{1, 2, 3, 4}) {
		t.Fatalf("audio=%v err=%v", got, err)
	}
}

func TestSynthesizePhoneValidationAndErrors(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.SynthesizePhone(context.Background(), "x"); err != ErrUnsupported {
		t.Fatal(err)
	}
	for _, text := range []string{" ", strings.Repeat("я", 601)} {
		if _, err := (&Client{}).SynthesizePhone(context.Background(), text); err == nil {
			t.Fatal("accepted invalid text")
		}
	}
	for _, tc := range []struct {
		status int
		body   string
	}{
		{http.StatusBadRequest, "secret"}, {http.StatusOK, ""}, {http.StatusOK, "x"},
		{http.StatusOK, strings.Repeat("x", maxPhonePCMBytes+1)},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(tc.status)
			_, _ = w.Write([]byte(tc.body))
		}))
		c := &Client{APIKey: "secret", BaseURL: srv.URL, HTTP: srv.Client()}
		_, err := c.SynthesizePhone(context.Background(), "hello")
		srv.Close()
		if err == nil || strings.Contains(err.Error(), "secret") {
			t.Fatalf("status=%d err=%v", tc.status, err)
		}
	}
}

func TestSynthesizePhoneCancelled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	c := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.SynthesizePhone(ctx, "hello"); err == nil {
		t.Fatal("accepted cancelled context")
	}
}
