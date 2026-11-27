package app

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/usage"
)

// zizAuthor/meAuthor are the only two participants the mobile app's "ziz"
// chat ever has — there is no group chat and heroes aren't live yet.
func zizAuthor() mobileapi.Author { return mobileapi.Author{ID: "ziz", Name: "Ziz", IsAI: true} }
func meAuthor(lang string) mobileapi.Author {
	return mobileapi.Author{ID: "me", Name: i18n.T(lang, "mobile.author_me"), IsMe: true}
}

func newMessageID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return "m" + hex.EncodeToString(b)
}

// mobileZizChat summarizes handle's one chat from its journal, falling back
// to the ordinary (unencrypted, 40-turn) agent history only for a person who
// has never had a journal at all (talked to Ziz before it existed) — an
// intentionally cleared (but present) journal must NOT fall back, or
// "Очистить" would resurrect old cross-channel history as the preview.
func (a *app) mobileZizChat(handle string) mobileapi.Chat {
	chat := mobileapi.Chat{ID: "ziz", Kind: "ziz", Title: "Ziz", Avatar: mobileapi.Avatar{Kind: "ziz"}, IsAI: true, LastMessage: i18n.T(a.userLang(handle), "mobile.chat_placeholder"), UpdatedAt: iso(time.Now())}
	entries, err := a.mobile.journal.List(handle)
	if err == nil && len(entries) > 0 {
		last := entries[len(entries)-1]
		chat.LastMessage, chat.UpdatedAt = last.Text, iso(last.At)
		return chat
	}
	if err == nil && a.mobile.journal.Exists(handle) {
		return chat
	}
	u := a.store.User(handle, 0)
	if n := len(u.History); n > 0 {
		last := u.History[n-1]
		chat.LastMessage, chat.UpdatedAt = last.Text, iso(last.At)
	}
	return chat
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func (a *app) handleMobileChats(w http.ResponseWriter, _ *http.Request, handle string) {
	writeMobileJSON(w, http.StatusOK, map[string]any{"chats": append([]mobileapi.Chat{a.mobileZizChat(handle)}, a.heroChats(handle)...)})
}

func (a *app) handleMobileChat(w http.ResponseWriter, r *http.Request, handle string) {
	if strings.HasPrefix(r.PathValue("id"), "hero-") {
		h, ok := a.lookupHeroChat(w, r, handle)
		if ok {
			writeMobileJSON(w, http.StatusOK, a.heroChat(h, handle))
		}
		return
	}
	if r.PathValue("id") != "ziz" {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(handle), "mobile.chat_not_found"))
		return
	}
	writeMobileJSON(w, http.StatusOK, a.mobileZizChat(handle))
}

// stableJournalID gives a legacy entry (written before JournalEntry.ID
// existed) a deterministic id derived from its own content, so a poll never
// mints a fresh random one and makes the app treat every bubble as brand new
// (replaying its entrance animation on each refetch).
func stableJournalID(e mobileapi.JournalEntry) string {
	sum := sha256.Sum256([]byte(e.Role + "|" + e.Channel + "|" + e.Text + "|" + e.At.Format(time.RFC3339Nano)))
	return "m" + hex.EncodeToString(sum[:8])
}

// journalMessages turns a page of entries into mobile Message values. The id
// must stay the same across repeated calls for the same entry — see
// JournalEntry.ID — and Rich, when present, is what makes a photo or an
// invitation link survive a reload instead of degrading to its plain-text
// line forever.
func journalMessages(entries []mobileapi.JournalEntry, lang string) []mobileapi.Message {
	out := make([]mobileapi.Message, len(entries))
	for i, e := range entries {
		author := zizAuthor()
		if e.Role == "user" {
			author = meAuthor(lang)
		}
		id := e.ID
		if id == "" {
			id = stableJournalID(e)
		}
		m := mobileapi.Message{ID: id, ChatID: "ziz", Author: author, CreatedAt: iso(e.At), Type: "text", Text: e.Text}
		if e.Rich != nil {
			m.Type = e.Rich.Type
			m.Text = e.Rich.Text
			m.Options = e.Rich.Options
			m.Title = e.Rich.Title
			m.Host = e.Rich.Host
			m.URL = e.Rich.URL
			m.Cover = e.Rich.Cover
			m.URI = e.Rich.URI
			m.Rows = e.Rich.Rows
		}
		out[i] = m
	}
	return out
}

// richFromMessage captures what Text alone can't: nil for plain text (Text
// already covers it completely), the non-text fields otherwise.
func richFromMessage(m mobileapi.Message) *mobileapi.RichPayload {
	if m.Type == "" || m.Type == "text" {
		return nil
	}
	return &mobileapi.RichPayload{Type: m.Type, Text: m.Text, Options: m.Options, Title: m.Title, Host: m.Host, URL: m.URL, Cover: m.Cover, URI: m.URI, Rows: m.Rows}
}

func (a *app) handleMobileMessages(w http.ResponseWriter, r *http.Request, handle string) {
	if strings.HasPrefix(r.PathValue("id"), "hero-") {
		a.heroMessages(w, r, handle)
		return
	}
	lang := a.userLang(handle)
	if r.PathValue("id") != "ziz" {
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.chat_not_found"))
		return
	}
	entries, err := a.mobile.journal.List(handle)
	if err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.history_load_failed"))
		return
	}
	if before := strings.TrimSpace(r.URL.Query().Get("before")); before != "" {
		if cursor, err := time.Parse(time.RFC3339, before); err == nil {
			trimmed := entries[:0:0]
			for _, e := range entries {
				if e.At.Before(cursor) {
					trimmed = append(trimmed, e)
				}
			}
			entries = trimmed
		}
	}
	const page = 100
	if n := len(entries); n > page {
		entries = entries[n-page:]
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"messages": journalMessages(entries, lang)})
}

func (a *app) handleMobileRead(w http.ResponseWriter, r *http.Request, handle string) {
	if strings.HasPrefix(r.PathValue("id"), "hero-") {
		if _, ok := a.lookupHeroChat(w, r, handle); ok {
			w.WriteHeader(http.StatusNoContent)
		}
		return
	}
	if r.PathValue("id") != "ziz" {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(handle), "mobile.chat_not_found"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleMobileClearMessages erases handle's journal (the mobile app's chat
// history with Ziz) and the agent's own conversation history
// (store.User.History, what Handle actually sends the model as context) —
// "очистить чат" means a genuinely fresh conversation, not just an emptied
// screen. Memory, sites, tokens and anything else "мои данные" (task 41)
// would touch are untouched.
func (a *app) handleMobileClearMessages(w http.ResponseWriter, r *http.Request, handle string) {
	if strings.HasPrefix(r.PathValue("id"), "hero-") {
		h, ok := a.lookupHeroChat(w, r, handle)
		if !ok {
			return
		}
		if err := a.mobile.heroes.ClearHistory(handle, h.ID); err != nil {
			writeMobileError(w, http.StatusInternalServerError, i18n.T(a.userLang(handle), "mobile.clear_chat_failed"))
			return
		}
		w.WriteHeader(http.StatusNoContent)
		return
	}
	lang := a.userLang(handle)
	if r.PathValue("id") != "ziz" {
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.chat_not_found"))
		return
	}
	if err := a.mobile.journal.Clear(handle); err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.clear_chat_failed"))
		return
	}
	if err := a.store.ClearHistory(handle); err != nil {
		writeMobileError(w, http.StatusInternalServerError, i18n.T(lang, "mobile.clear_chat_failed"))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// readMobileSend extracts the outgoing text and optional photo from either a
// plain JSON body ({"text":"..."}) or the multipart form the app sends for a
// photo (field "image" + "text") — see mobile/src/api/http.ts sendMessage.
func readMobileSend(r *http.Request) (text string, image []byte, mime string, err error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(ct, "multipart/form-data") {
		if err = r.ParseMultipartForm(8 << 20); err != nil {
			return "", nil, "", err
		}
		text = r.FormValue("text")
		file, header, ferr := r.FormFile("image")
		if ferr == nil {
			defer file.Close()
			if image, err = io.ReadAll(file); err != nil {
				return "", nil, "", err
			}
			mime = header.Header.Get("Content-Type")
			if mime == "" {
				mime = http.DetectContentType(image)
			}
		}
		return text, image, mime, nil
	}
	var in struct {
		Text string `json:"text"`
	}
	if err = json.NewDecoder(r.Body).Decode(&in); err != nil {
		return "", nil, "", err
	}
	return in.Text, nil, "", nil
}

func (a *app) handleMobileSendMessage(w http.ResponseWriter, r *http.Request, handle string) {
	if strings.HasPrefix(r.PathValue("id"), "hero-") {
		a.heroSend(w, r, handle)
		return
	}
	lang := a.userLang(handle)
	if r.PathValue("id") != "ziz" {
		writeMobileError(w, http.StatusNotFound, i18n.T(lang, "mobile.chat_not_found"))
		return
	}
	text, image, mime, err := readMobileSend(r)
	if err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.message_read_failed"))
		return
	}
	text = strings.TrimSpace(text)
	if text == "" && len(image) == 0 {
		writeMobileError(w, http.StatusBadRequest, i18n.T(lang, "mobile.empty_message"))
		return
	}

	// A tapped "choices" button sends back its Value, which for a
	// confirm-kind card (docs/security-audit-2026-11.md #9) is now the
	// real opaque action id, not literal да/nет text (see showOptions) —
	// resolve it the same way a Telegram button press would, and show the
	// tapped label (not the opaque id) in the journal. A literal typed
	// да/нет also resolves, same as WhatsApp/iMessage text replies.
	displayText := text
	var resolved *action.Action
	if act, err := a.actions.Resolve(text, handle, "", ""); err == nil {
		resolved, displayText = &act, act.Payload
	} else if act, err := a.actions.ResolveWord(handle, "", "", text); err == nil {
		resolved, displayText = &act, act.Payload
	}

	now := time.Now()
	sent := mobileapi.Message{ID: newMessageID(), ChatID: "ziz", Author: meAuthor(lang), CreatedAt: iso(now), Type: "text", Text: displayText}
	journalUserText := displayText
	if len(image) > 0 {
		if url, ferr := a.mobile.router.captureFile(image, mime, "photo.jpg"); ferr == nil {
			sent.Type, sent.URI, sent.Text = "image", url, text
		}
		journalUserText = strings.TrimSpace(i18n.T(lang, "mobile.photo_prefix") + " " + text)
	}
	_ = a.mobile.journal.Append(handle, mobileapi.JournalEntry{ID: sent.ID, Role: "user", Channel: "app", Text: journalUserText, At: now, Rich: richFromMessage(sent)})

	// The mobile app has no "this was forwarded" signal of its own (unlike
	// Telegram/WhatsApp's protocol flag) — a person types the same "Fwd:"
	// marker they would anywhere else, see explicitForwardText. The
	// original text (not the wrapped note) is what gets journaled above, so
	// the app still shows what the person actually typed.
	agentText := text
	if resolved != nil {
		agentText = a.resolveAction(r.Context(), *resolved)
	} else if content, ok := explicitForwardText(text); ok {
		agentText = agent.ForwardedNote(content)
	}

	capture := mobileapi.NewCapture(handle, lang)
	ctx := mobileapi.WithCapture(r.Context(), capture)
	if len(image) > 0 && a.photos != nil {
		a.photos.Incoming(ctx, handle, image, mime, text)
	} else {
		chatCtx := usage.With(ctx, handle, usage.FeatureChat)
		replies, herr := a.agent.Handle(chatCtx, handle, agentText)
		if herr != nil {
			a.log.Error("mobile: agent", "from", handle, "err", herr)
			writeMobileError(w, http.StatusBadGateway, i18n.T(lang, "mobile.agent_reply_failed"))
			return
		}
		// The preview-link captioning below (router.captureSend) uses a
		// fresh per-message detection, not the stored lang: it only
		// decides a caption's language, same as internal/sites' own
		// site_create turns, and is cheap enough to just always redetect.
		msgLang := i18n.DetectLang(text)
		for _, line := range replies {
			a.mobile.router.captureSend(msgLang, capture, line)
		}
	}

	replyMsgs := capture.Messages("ziz", zizAuthor(), newMessageID, time.Now())
	// capture.Messages and capture.PlainText walk the same captured items in
	// the same order, one output per item — zip them so a photo or an
	// invitation link's Rich form rides along with its plain-text fallback.
	replyAt := time.Now()
	for i, line := range capture.PlainText() {
		entry := mobileapi.JournalEntry{Role: "assistant", Channel: "app", Text: line, At: replyAt}
		if i < len(replyMsgs) {
			entry.ID = replyMsgs[i].ID
			entry.Rich = richFromMessage(replyMsgs[i])
		}
		_ = a.mobile.journal.Append(handle, entry)
	}
	writeMobileJSON(w, http.StatusOK, map[string]any{"sent": sent, "replies": replyMsgs})
}

// handleMobileDebugSiteRedirect is a one-off hook for a single promo-video
// recording (2026-11-20): point an already-created site's public page at an
// external mockup instead of its real template, without changing site_create
// for anyone else. Remove this handler, its route and Site.RedirectURL once
// that recording is done.
func (a *app) handleMobileDebugSiteRedirect(w http.ResponseWriter, r *http.Request, handle string) {
	if a.sites == nil {
		writeMobileError(w, http.StatusNotFound, i18n.T(a.userLang(handle), "mobile.sites_disabled"))
		return
	}
	var in struct {
		Slug string `json:"slug"`
		URL  string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeMobileError(w, http.StatusBadRequest, i18n.T(a.userLang(handle), "mobile.body_read_failed"))
		return
	}
	if _, err := a.sites.SetRedirect(handle, in.Slug, in.URL); err != nil {
		writeMobileError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
