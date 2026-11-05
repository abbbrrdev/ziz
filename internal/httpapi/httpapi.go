// Package httpapi is Ziz's local control panel (bound to 127.0.0.1 by default):
// health check and a way to talk to Ziz or send a message without a phone.
package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"time"
)

type Handler interface {
	Handle(ctx context.Context, handle, text string) ([]string, error)
}

type Sender interface {
	Send(ctx context.Context, to, text string) error
}

func New(agent Handler, sender Sender, started time.Time) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "uptime": time.Since(started).Round(time.Second).String()})
	})

	// POST /v1/chat {"from":"+7771...","text":"привет"} → Ziz's replies (nothing is sent to iMessage).
	mux.HandleFunc("POST /v1/chat", func(w http.ResponseWriter, r *http.Request) {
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
	mux.HandleFunc("POST /v1/send", func(w http.ResponseWriter, r *http.Request) {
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

	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
