package desktop

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/httpx"
)

// Handler serves the Ziz Desktop apps.
func (h *Hub) Handler() http.Handler {
	engine := httpx.NewEngine()
	httpx.Handle(engine, "POST /desktop/poll", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		h.mu.Lock()
		c := h.conn(d.ID)
		c.lastSeen = time.Now()
		if v := r.URL.Query().Get("os"); v != "" {
			c.os = v
		}
		if v := r.URL.Query().Get("device"); v != "" {
			c.host = v
		}
		// agent_desktop (задача 44): the client's own agent-desktop version,
		// e.g. "2.6.0" — its presence is what lets DispatchRunner prefer the
		// new engine for this device without breaking an unupdated one.
		c.agentDesktop = r.URL.Query().Get("agent_desktop")
		jobs := c.jobs
		h.mu.Unlock()
		select {
		case j := <-jobs:
			httpx.WriteJSON(w, http.StatusOK, j)
		case <-time.After(h.PollWait):
			w.WriteHeader(http.StatusNoContent)
		case <-r.Context().Done():
		}
	}))
	httpx.Handle(engine, "POST /desktop/result", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		var res Result
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 32<<20)).Decode(&res); err != nil {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		h.mu.Lock()
		c := h.conn(d.ID)
		c.lastSeen = time.Now()
		ch := c.results[res.ID]
		h.mu.Unlock()
		if ch != nil {
			select {
			case ch <- res:
			default:
			}
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"ok": true})
	}))
	// a typed request from the person at the computer
	httpx.Handle(engine, "POST /desktop/task", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		var in struct{ Text string }
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil || strings.TrimSpace(in.Text) == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"text"}`})
			return
		}
		h.touch(d)
		if err := h.request(r.Context(), d, strings.TrimSpace(in.Text)); err != nil {
			httpx.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"started": true, "text": strings.TrimSpace(in.Text)})
	}))
	// a spoken request: audio in the body (audio/wav, audio/mp4…)
	httpx.Handle(engine, "POST /desktop/voice", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Speech == nil {
			httpx.WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "распознавание речи не настроено на сервере"})
			return
		}
		audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
		if err != nil || len(audio) < 1000 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "пустая запись"})
			return
		}
		h.touch(d)
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		text, err := h.Speech.Transcribe(ctx, audio, r.Header.Get("Content-Type"))
		cancel()
		text = strings.TrimSpace(text)
		if err != nil || text == "" {
			httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "не расслышал, скажите ещё раз"})
			return
		}
		if err := h.request(r.Context(), d, text); err != nil {
			httpx.WriteJSON(w, http.StatusConflict, map[string]string{"error": err.Error(), "text": text})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"started": true, "text": text})
	}))
	// the hotkey: a request plus a screenshot — show / write / do / whole Ziz
	httpx.Handle(engine, "POST /desktop/ask", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Ask == nil {
			httpx.WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "на сервере не настроен ИИ для экрана"})
			return
		}
		var req AskRequest
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<20)).Decode(&req); err != nil || strings.TrimSpace(req.Text) == "" {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": `need {"text", "screenshot"}`})
			return
		}
		h.touch(d)
		go h.handleAsk(r.Context(), d, req)
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"started": true})
	}))
	// speech to text only (when the computer can't recognise speech itself)
	httpx.Handle(engine, "POST /desktop/transcribe", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if h.Speech == nil {
			httpx.WriteJSON(w, http.StatusNotImplemented, map[string]string{"error": "распознавание речи не настроено на сервере"})
			return
		}
		audio, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 25<<20))
		if err != nil || len(audio) < 1000 {
			httpx.WriteJSON(w, http.StatusBadRequest, map[string]string{"error": "пустая запись"})
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		text, err := h.Speech.Transcribe(ctx, audio, r.Header.Get("Content-Type"))
		cancel()
		if err != nil || strings.TrimSpace(text) == "" {
			httpx.WriteJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "не расслышал, скажите ещё раз"})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"text": strings.TrimSpace(text)})
	}))
	httpx.Handle(engine, "POST /desktop/register", func(w http.ResponseWriter, r *http.Request) {
		if !h.OpenRegistration {
			httpx.WriteJSON(w, http.StatusForbidden, map[string]string{"error": "сервер не принимает новые компьютеры"})
			return
		}
		var in struct{ Name, OS string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&in)
		d, token, err := h.Reg.Register(trimName(in.Name), in.OS)
		if err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		h.Log.Info("desktop: registered", "device", d.Name, "os", in.OS, "from", r.RemoteAddr)
		httpx.WriteJSON(w, http.StatusOK, map[string]string{"token": token, "id": d.ID, "name": d.Name})
	})
	httpx.Handle(engine, "POST /desktop/me", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"name": d.Name, "linked": d.Linked(), "helpers": len(d.Helpers)})
	}))
	httpx.Handle(engine, "POST /desktop/link-code", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		httpx.WriteJSON(w, http.StatusOK, map[string]any{"code": h.LinkCode(d), "expires_in": 600})
	}))
	httpx.Handle(engine, "POST /desktop/unlink", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		if err := h.Reg.Unlink(d.ID); err != nil {
			httpx.WriteJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"unlinked": true})
	}))
	httpx.Handle(engine, "POST /desktop/stop", h.auth(func(w http.ResponseWriter, r *http.Request, d Device) {
		// Source (задача "desktop ux round 2" п.5): optional — an older
		// client posts an empty body and Stop() falls back to "unknown".
		var in struct{ Source string }
		_ = json.NewDecoder(io.LimitReader(r.Body, 256)).Decode(&in)
		httpx.WriteJSON(w, http.StatusOK, map[string]bool{"stopped": h.Stop(d, in.Source)})
	}))
	return engine
}

func trimName(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > 40 {
		s = string(r[:40])
	}
	return s
}

func (h *Hub) touch(d Device) {
	h.mu.Lock()
	h.conn(d.ID).lastSeen = time.Now()
	h.mu.Unlock()
}

func (h *Hub) auth(next func(http.ResponseWriter, *http.Request, Device)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d, ok := h.Reg.ByToken(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
		if !ok {
			httpx.WriteJSON(w, http.StatusUnauthorized, map[string]string{"error": "неизвестный компьютер: проверь код подключения"})
			return
		}
		next(w, r, d)
	}
}
