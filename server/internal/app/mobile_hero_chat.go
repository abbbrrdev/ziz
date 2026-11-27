package app

import (
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/heroes"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/usage"
)

func heroID(r *http.Request) (string, bool) {
	id, ok := strings.CutPrefix(r.PathValue("id"), "hero-")
	return id, ok && id != ""
}
func (a *app) lookupHeroChat(w http.ResponseWriter, r *http.Request, viewer string) (heroes.Hero, bool) {
	if !a.heroesEnabled(w, viewer) {
		return heroes.Hero{}, false
	}
	id, valid := heroID(r)
	h, ok := a.mobile.heroes.Get(viewer, id)
	if !valid || !ok {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(viewer), "mobile.chat_not_found"))
		return heroes.Hero{}, false
	}
	return h, true
}
func (a *app) heroChats(viewer string) []mobileapi.Chat {
	out := []mobileapi.Chat{}
	if a.mobile == nil || a.mobile.heroes == nil {
		return out
	}
	for _, h := range a.mobile.heroes.List(viewer) {
		if h.Owner == viewer {
			out = append(out, a.heroChat(h, viewer))
			continue
		}
		if entries, err := a.mobile.heroes.History(viewer, h.ID); err == nil && len(entries) > 0 {
			out = append(out, a.heroChat(h, viewer))
		}
	}
	return out
}
func (a *app) heroMessages(w http.ResponseWriter, r *http.Request, viewer string) {
	h, ok := a.lookupHeroChat(w, r, viewer)
	if !ok {
		return
	}
	entries, err := a.mobile.heroes.History(viewer, h.ID)
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(a.userLang(viewer), "mobile.history_load_failed"))
		return
	}
	if before, err := time.Parse(time.RFC3339, r.URL.Query().Get("before")); err == nil {
		filtered := entries[:0:0]
		for _, e := range entries {
			if e.CreatedAt.Before(before) {
				filtered = append(filtered, e)
			}
		}
		entries = filtered
	}
	if len(entries) > 100 {
		entries = entries[len(entries)-100:]
	}
	out := make([]mobileapi.Message, 0, len(entries))
	for _, e := range entries {
		out = append(out, heroMessage(h, viewer, a.userLang(viewer), e))
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"messages": out})
}
func heroMessage(h heroes.Hero, viewer, lang string, m heroes.Message) mobileapi.Message {
	sum := sha256.Sum256([]byte(m.Role + "\x00" + m.Text + "\x00" + m.CreatedAt.Format(time.RFC3339Nano)))
	author := mobileapi.Author{ID: "hero-" + h.ID, Name: h.Name, IsAI: true}
	if m.Role == "user" {
		author = meAuthor(lang)
	}
	return mobileapi.Message{ID: fmt.Sprintf("m%x", sum[:8]), ChatID: "hero-" + h.ID, Author: author, CreatedAt: iso(m.CreatedAt), Type: "text", Text: m.Text}
}
func (a *app) heroSend(w http.ResponseWriter, r *http.Request, viewer string) {
	h, ok := a.lookupHeroChat(w, r, viewer)
	if !ok {
		return
	}
	var text string
	voice := false
	if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
		if !h.CanCall {
			writeMobileError(w, http.StatusForbidden, i18n.T(a.userLang(viewer), "heroes.voice_disabled"))
			return
		}
		if err := r.ParseMultipartForm(8 << 20); err != nil {
			writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(viewer), "heroes.voice_read_failed"))
			return
		}
		if r.MultipartForm != nil {
			defer r.MultipartForm.RemoveAll()
		}
		file, header, err := r.FormFile("audio")
		if err != nil {
			writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(viewer), "heroes.voice_required"))
			return
		}
		defer file.Close()
		audio, err := io.ReadAll(io.LimitReader(file, 8<<20+1))
		if err != nil || len(audio) == 0 || len(audio) > 8<<20 {
			writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(viewer), "heroes.voice_too_large"))
			return
		}
		text, err = a.speech.Transcribe(r.Context(), audio, header.Header.Get("Content-Type"))
		if err != nil {
			writeMobileError(w, http.StatusBadGateway, i18n.T(a.userLang(viewer), "heroes.transcribe_failed"))
			return
		}
		voice = true
	} else {
		var err error
		text, _, _, err = readMobileSend(r)
		if err != nil {
			writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(viewer), "mobile.message_read_failed"))
			return
		}
	}
	text = strings.TrimSpace(text)
	if text == "" || len(text) > 16000 {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(viewer), "heroes.invalid_text"))
		return
	}
	engine := heroes.NewEngine(a.mobile.heroes, a.mobile.heroesLLM)
	reply, err := engine.Chat(usage.With(r.Context(), viewer, usage.FeatureChat), viewer, h.ID, text)
	if err != nil {
		writeMobileError(w, http.StatusBadGateway, i18n.T(a.userLang(viewer), "heroes.reply_failed"))
		return
	}
	sent := mobileapi.Message{ID: newMessageID(), ChatID: "hero-" + h.ID, Author: meAuthor(a.userLang(viewer)), CreatedAt: iso(time.Now()), Type: "text", Text: text}
	replyMsg := mobileapi.Message{ID: newMessageID(), ChatID: sent.ChatID, Author: mobileapi.Author{ID: "hero-" + h.ID, Name: h.Name, IsAI: true}, CreatedAt: iso(time.Now()), Type: "text", Text: reply}
	if voice {
		if a.speech == nil {
			writeMobileError(w, http.StatusBadGateway, i18n.T(a.userLang(viewer), "heroes.tts_unavailable"))
			return
		}
		spoken := []rune(reply)
		if len(spoken) > 600 {
			spoken = spoken[:600]
		}
		audio, err := a.speech.SynthesizeVoice(r.Context(), string(spoken), 1, heroVoice(h.Voice))
		if err != nil {
			writeMobileError(w, http.StatusBadGateway, i18n.T(a.userLang(viewer), "heroes.tts_failed"))
			return
		}
		url, err := a.mobile.router.captureFile(audio, "audio/mpeg", "voice.mp3")
		if err != nil {
			writeMobileError(w, http.StatusInternalServerError, i18n.T(a.userLang(viewer), "heroes.voice_save_failed"))
			return
		}
		replyMsg.Seconds = 1
		replyMsg.Type = "voice"
		replyMsg.URI = url
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"sent": sent, "replies": []mobileapi.Message{replyMsg}})
}
func heroVoice(name string) string {
	switch name {
	case "Звонкий, быстрый":
		return "nova"
	case "Бодрый, громкий":
		return "echo"
	case "Низкий, спокойный":
		return "onyx"
	case "Тёплый":
		return "shimmer"
	case "Неторопливый":
		return "fable"
	default:
		return "alloy"
	}
}
