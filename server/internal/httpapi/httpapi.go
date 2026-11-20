// Package httpapi is Ziz's local control panel (bound to 127.0.0.1 by default):
// health check and a way to talk to Ziz or send a message without a phone.
package httpapi

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/httpx"
)

type Handler interface {
	Handle(ctx context.Context, handle, text string) ([]string, error)
}

type Sender interface {
	Send(ctx context.Context, to, text string) error
}

func New(agent Handler, sender Sender, started time.Time, token string) http.Handler {
	engine := httpx.NewEngine()

	httpx.Handle(engine, "GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uptime": time.Since(started).Round(time.Second).String()})
	})

	if token == "" {
		// A local listener is still reachable from a browser process. Do not
		// expose actions unless an operator explicitly configured a token.
		return engine
	}

	// POST /v1/chat {"from":"+7771...","text":"привет"} → Ziz's replies (nothing is sent to iMessage).
	httpx.Handle(engine, "POST /v1/chat", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ From, Text string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.From == "" || in.Text == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"from","text"}`})
			return
		}
		replies, err := agent.Handle(r.Context(), in.From, in.Text)
		if err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"replies": replies})
	})

	// POST /v1/send {"to":"+7771...","text":"..."} → sends an iMessage as Ziz.
	httpx.Handle(engine, "POST /v1/send", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ To, Text string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || in.To == "" || in.Text == "" {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"to","text"}`})
			return
		}
		if err := sender.Send(r.Context(), in.To, in.Text); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"sent": true})
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			engine.ServeHTTP(w, r)
			return
		}
		if !bearerToken(r, token) {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "Bearer token required"})
			return
		}
		mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if err != nil || mediaType != "application/json" {
			writeJSON(w, http.StatusUnsupportedMediaType, map[string]string{"error": "Content-Type must be application/json"})
			return
		}
		engine.ServeHTTP(w, r)
	})
}

func bearerToken(r *http.Request, token string) bool {
	const prefix = "Bearer "
	provided := r.Header.Get("Authorization")
	if !strings.HasPrefix(provided, prefix) {
		return false
	}
	provided = strings.TrimPrefix(provided, prefix)
	return len(provided) == len(token) && subtle.ConstantTimeCompare([]byte(provided), []byte(token)) == 1
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
