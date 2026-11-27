package app

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/speech"
)

func TestMobileHeroVoice(t *testing.T) {
	var gotVoice, gotFormat, gotText string
	sttCalls, ttsCalls := 0, 0
	failTTS := false
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/audio/transcriptions":
			sttCalls++
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
				http.Error(w, "bad", 400)
				return
			}
			f, _, err := r.FormFile("file")
			if err != nil {
				t.Error(err)
				http.Error(w, "bad", 400)
				return
			}
			defer f.Close()
			var audio bytes.Buffer
			_, _ = audio.ReadFrom(f)
			if audio.String() != "fake audio" {
				t.Errorf("unexpected uploaded audio %q", audio.String())
			}
			_, _ = w.Write([]byte(`{"text":"Привет герой"}`))
		case "/audio/speech":
			ttsCalls++
			var req struct {
				Voice  string `json:"voice"`
				Format string `json:"response_format"`
				Input  string `json:"input"`
			}
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
			}
			gotVoice, gotFormat, gotText = req.Voice, req.Format, req.Input
			if failTTS {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte("ID3-fake-mp3"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer provider.Close()
	llm := &scriptedMobileLLM{resps: []*claude.Response{textResponse("Ответ героя"), textResponse("Второй ответ")}}
	a, _ := newMobileChatTestApp(t, llm)
	var err error
	a.mobile.heroes, err = heroes.OpenStore(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.mobile.heroesLLM = llm
	a.speech = &speech.Client{APIKey: "test", Model: "test", TTSVoice: "alloy", BaseURL: provider.URL, HTTP: provider.Client()}
	h, err := a.mobile.heroes.Create("wa:1", heroes.Hero{Name: "Hero", Visibility: "me", CanCall: true, Voice: "Звонкий, быстрый"})
	if err != nil {
		t.Fatal(err)
	}
	mux := mobileMux(a)
	token := mobileToken(t, a, "wa:1")
	send := func() *httptest.ResponseRecorder {
		var body bytes.Buffer
		mw := multipart.NewWriter(&body)
		f, err := mw.CreateFormFile("audio", "voice.ogg")
		if err != nil {
			t.Fatal(err)
		}
		_, _ = f.Write([]byte("fake audio"))
		if err = mw.Close(); err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest("POST", "/v1/mobile/chats/hero-"+h.ID+"/messages", &body)
		req.Header.Set("Content-Type", mw.FormDataContentType())
		req.Header.Set("Authorization", "Bearer "+token)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}
	rec := send()
	if rec.Code != http.StatusOK {
		t.Fatalf("voice: %d %s", rec.Code, rec.Body.String())
	}
	var result struct {
		Sent struct {
			Text string `json:"text"`
		} `json:"sent"`
		Replies []struct {
			Type string `json:"type"`
			URI  string `json:"uri"`
		} `json:"replies"`
	}
	if err = json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if result.Sent.Text != "Привет герой" || len(result.Replies) != 1 || result.Replies[0].Type != "voice" || gotVoice != "nova" || gotFormat != "mp3" || gotText != "Ответ героя" {
		t.Fatalf("unexpected reply: %+v voice=%q format=%q text=%q", result, gotVoice, gotFormat, gotText)
	}
	u, err := url.Parse(result.Replies[0].URI)
	if err != nil || u.Path == "" {
		t.Fatalf("invalid uri %q: %v", result.Replies[0].URI, err)
	}
	file := httptest.NewRecorder()
	mux.ServeHTTP(file, httptest.NewRequest("GET", u.RequestURI(), nil))
	if file.Code != http.StatusOK || file.Header().Get("Content-Type") != "audio/mpeg" || file.Body.String() != "ID3-fake-mp3" {
		t.Fatalf("audio response: %d %s %q", file.Code, file.Header().Get("Content-Type"), file.Body.String())
	}
	failTTS = true
	rec = send()
	if rec.Code != http.StatusOK {
		t.Fatalf("TTS failure should return saved text reply: %d %s", rec.Code, rec.Body.String())
	}
	result = struct {
		Sent struct {
			Text string `json:"text"`
		} `json:"sent"`
		Replies []struct {
			Type string `json:"type"`
			URI  string `json:"uri"`
		} `json:"replies"`
	}{}
	if err = json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	if len(result.Replies) != 1 || result.Replies[0].Type != "text" || result.Replies[0].URI != "" {
		t.Fatalf("TTS fallback should be text: %+v", result.Replies)
	}
	if history, historyErr := a.mobile.heroes.History("wa:1", h.ID); historyErr != nil || len(history) != 4 {
		t.Fatalf("TTS failure should store one conversation turn: %#v, %v", history, historyErr)
	}
	rec = doMobile(t, mux, "POST", "/v1/mobile/chats/hero-"+h.ID+"/messages", token, map[string]string{"text": strings.Repeat("x", 10001)})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("message over engine limit should be rejected as bad request: %d %s", rec.Code, rec.Body.String())
	}
	h.CanCall = false
	if _, err = a.mobile.heroes.Update("wa:1", h.ID, h); err != nil {
		t.Fatal(err)
	}
	beforeSTT, beforeTTS := sttCalls, ttsCalls
	rec = send()
	if rec.Code != http.StatusForbidden || sttCalls != beforeSTT || ttsCalls != beforeTTS {
		t.Fatalf("voice disabled: %d, stt=%d tts=%d", rec.Code, sttCalls, ttsCalls)
	}
}
