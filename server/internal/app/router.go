package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/i18n"
	"github.com/rauan/ziz/internal/imessage"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/sites"
	"github.com/rauan/ziz/internal/telegram"
)


// documentMIME guesses a download's Content-Type from its extension — the
// handful of formats internal/docgen actually produces, plus PDF.
func documentMIME(filename string) string {
	switch {
	case strings.HasSuffix(filename, ".docx"):
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document"
	case strings.HasSuffix(filename, ".xlsx"):
		return "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	case strings.HasSuffix(filename, ".pptx"):
		return "application/vnd.openxmlformats-officedocument.presentationml.presentation"
	case strings.HasSuffix(filename, ".pdf"):
		return "application/pdf"
	default:
		return "application/octet-stream"
	}
}

// ---------- outgoing messages: one Sender for every channel ----------

// router delivers a message to the right channel by the recipient's handle:
// "tg:<id>" → Telegram, plugin prefixes (e.g. "wa:") → plugin, anything else → iMessage.
type router struct {
	publicURL   string
	tg          *telegram.Client
	im          iMessageSender
	relay       *imessage.RelayHub
	plugins     []Channel
	groups      *groupManager
	mobileFiles *mobileapi.FileStore // nil unless ZIZ_MOBILE=on
	push        *pushHook            // nil unless ZIZ_PUSH=on
}

// captureFile uploads data to the mobile file store and returns its signed,
// time-limited public URL — see mobileapi.FileTTL.
func (r router) captureFile(data []byte, mime, filename string) (string, error) {
	if r.mobileFiles == nil {
		return "", errors.New("mobile file store is not configured")
	}
	token, err := r.mobileFiles.Put(data, mime, filename)
	if err != nil {
		return "", err
	}
	return r.publicURL + "/v1/mobile/files/" + token, nil
}

// captureSend splits text the same way sendSplittingPreviewLinks does for a
// real messenger — a line that is only an OG-preview link (an invitation,
// a document download, …) becomes its own mobile "link" card; everything
// else stays a plain-text bubble, in order.
func (r router) captureSend(lang string, cap *mobileapi.Capture, text string) {
	text = r.expandSitePaths(text)
	pattern := r.previewLinkPattern()
	for _, part := range splitPreviewMessages(text, pattern) {
		trimmed := strings.TrimSpace(part)
		if pattern != nil && pattern.MatchString(trimmed) {
			title, kicker := previewLinkMeta(trimmed, lang)
			cap.AddLink(trimmed, title, kicker)
			continue
		}
		cap.AddText(part)
	}
}

// previewLinkMeta picks a plausible title/kicker for an OG-preview link from
// its path alone — the real title (an invitation's event name, a document's
// filename) lives in whatever store issued the link, not in the URL itself.
// Translated by lang (internal/i18n) — the model never writes these cards
// itself, so without this a card stayed Russian even in an English chat.
func previewLinkMeta(url, lang string) (title, kicker string) {
	switch {
	case strings.Contains(url, "/i/"):
		return i18n.T(lang, "sites.invite_title"), i18n.T(lang, "sites.invite_kicker")
	case strings.Contains(url, "/d/"):
		return i18n.T(lang, "router.preview_document"), i18n.T(lang, "router.preview_document_kicker")
	case strings.Contains(url, "/h/"):
		return i18n.T(lang, "router.preview_progress"), i18n.T(lang, "router.preview_progress_kicker")
	case strings.Contains(url, "/oauth/"):
		return i18n.T(lang, "router.preview_connect"), i18n.T(lang, "router.preview_connect_kicker")
	case strings.Contains(url, "/s/"):
		return i18n.T(lang, "router.preview_browser"), i18n.T(lang, "router.preview_browser_kicker")
	default:
		return i18n.T(lang, "router.preview_link"), i18n.T(lang, "router.preview_link_kicker")
	}
}

// iMessageSender is implemented by the local AppleScript bridge on the Mac
// and by RelayHub on the Linux server. The router therefore never needs to
// know where Messages itself is running.
type iMessageSender interface {
	Send(context.Context, string, string) error
	SendGroup(context.Context, string, string) error
	SendPhoto(context.Context, string, []byte, string) error
	SendDocument(ctx context.Context, to, filename string, data []byte) error
	SendAudio(ctx context.Context, to, filename string, data []byte) error
}

func (r router) plugin(to string) Channel {
	for _, p := range r.plugins {
		if strings.HasPrefix(to, p.Prefix()) {
			return p
		}
	}
	return nil
}

// SendPhoto delivers an image on channels that support it. It is deliberately
// separate from Send because the ordinary Sender interface remains text-only.
func (r router) SendPhoto(ctx context.Context, to string, image []byte, caption string) error {
	if cap, ok := mobileapi.CaptureFrom(ctx); ok && to == cap.Owner {
		url, err := r.captureFile(image, http.DetectContentType(image), "photo.jpg")
		if err != nil {
			return err
		}
		cap.AddImage(url, caption)
		return nil
	}
	if p := r.plugin(to); p != nil {
		photo, ok := p.(PhotoChannel)
		if !ok {
			return fmt.Errorf("%s cannot deliver photos", p.Name())
		}
		err := photo.SendPhoto(ctx, to, image, caption)
		if err == nil {
			r.push.notify(ctx, to, "")
		}
		return err
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if err := r.tg.SendPhoto(ctx, chatID, image, caption); err != nil {
			return err
		}
		r.push.notify(ctx, to, "")
		return nil
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver a photo to %q", to)
	}
	if err := r.im.SendPhoto(ctx, to, image, caption); err != nil {
		return err
	}
	r.push.notify(ctx, to, "")
	return nil
}

// SendDocument delivers an arbitrary file (задача 30's generated
// .xlsx/.docx/.pptx) with its real filename on channels that support it.
func (r router) SendDocument(ctx context.Context, to, filename string, data []byte) error {
	if cap, ok := mobileapi.CaptureFrom(ctx); ok && to == cap.Owner {
		url, err := r.captureFile(data, documentMIME(filename), filename)
		if err != nil {
			return err
		}
		cap.AddDocument(url, filename)
		return nil
	}
	if p := r.plugin(to); p != nil {
		doc, ok := p.(DocumentChannel)
		if !ok {
			return fmt.Errorf("%s cannot deliver documents", p.Name())
		}
		err := doc.SendDocument(ctx, to, filename, data)
		if err == nil {
			r.push.notify(ctx, to, "")
		}
		return err
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if err := r.tg.SendDocument(ctx, chatID, filename, data); err != nil {
			return err
		}
		r.push.notify(ctx, to, "")
		return nil
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver a document to %q", to)
	}
	if err := r.im.SendDocument(ctx, to, filename, data); err != nil {
		return err
	}
	r.push.notify(ctx, to, "")
	return nil
}

// SendAudio routes Ogg/Opus voice notes to the selected direct-message channel.
func (r router) SendAudio(ctx context.Context, to string, data []byte) error {
	if cap, ok := mobileapi.CaptureFrom(ctx); ok && to == cap.Owner {
		cap.AddText("[Голосовое сообщение]")
		return nil
	}
	if p := r.plugin(to); p != nil {
		audio, ok := p.(AudioChannel)
		if !ok {
			return fmt.Errorf("%s cannot deliver voice notes", p.Name())
		}
		err := audio.SendAudio(ctx, to, data)
		if err == nil {
			r.push.notify(ctx, to, "")
		}
		return err
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if err := r.tg.SendVoice(ctx, chatID, data); err != nil {
			return err
		}
		r.push.notify(ctx, to, "")
		return nil
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver audio to %q", to)
	}
	if err := r.im.SendAudio(ctx, to, "voice.ogg", data); err != nil {
		return err
	}
	r.push.notify(ctx, to, "")
	return nil
}

func (r router) Send(ctx context.Context, to, text string) error {
	text = r.expandSitePaths(text)
	if cap, ok := mobileapi.CaptureFrom(ctx); ok && to == cap.Owner {
		r.captureSend(sites.LangFrom(ctx), cap, text)
		return nil
	}
	if r.groups != nil && isGroupHandle(to) {
		return r.groups.Send(ctx, to, text)
	}
	if p := r.plugin(to); p != nil {
		if err := r.sendSplittingPreviewLinks(ctx, to, text, p.Send); err != nil {
			return err
		}
		r.push.notify(ctx, to, text)
		return nil
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok {
		chatID, err := strconv.ParseInt(id, 10, 64)
		if err != nil {
			return fmt.Errorf("bad telegram handle %q", to)
		}
		if r.tg == nil {
			return errors.New("telegram channel is not enabled")
		}
		if err := r.tg.Send(ctx, chatID, text); err != nil {
			return err
		}
		r.push.notify(ctx, to, text)
		return nil
	}
	if r.im == nil {
		return fmt.Errorf("no channel can deliver to %q", to)
	}
	if err := r.sendSplittingPreviewLinks(ctx, to, text, r.im.Send); err != nil {
		return err
	}
	r.push.notify(ctx, to, text)
	return nil
}

// previewLinkPattern matches a trimmed line that is nothing but one of
// Ziz's own OG-preview pages: an OAuth connect/start link (internal/google,
// internal/connector — see internal/web.Preview), a mini-site /i/<slug>
// link (internal/sites), a mini-helper progress /h/<slug> link, a document
// download /d/<token> (internal/helpers), or a one-time browser live-view
// link /s/<token> (internal/web.OneTimeLink — web_task's CAPTCHA/SMS handoff
// and kino booking's login link both issue these; the token is two
// base64url parts joined by a dot, not the single-segment slug the others use).
// iMessage and WhatsApp only build a link-preview card when a message is the
// bare URL — sharing the line, or even just the message, with any other text
// makes both show a plain link instead.
func (r router) previewLinkPattern() *regexp.Regexp {
	host := strings.TrimRight(r.publicURL, "/")
	if host == "" {
		return nil // no public host configured — nothing to match, never split
	}
	return regexp.MustCompile(`^` + regexp.QuoteMeta(host) + `/(?:oauth/[a-z0-9]+/start/[A-Za-z0-9_-]+|i/[A-Za-z0-9_-]{8,64}|h/[A-Za-z0-9_-]{8,64}|d/[A-Za-z0-9_-]{8,64}|s/[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+)$`)
}

// sendSplittingPreviewLinks delivers text as one message per
// splitPreviewMessages part, in order, so a line that is only a preview
// link always goes out alone.
func (r router) sendSplittingPreviewLinks(ctx context.Context, to, text string, send func(context.Context, string, string) error) error {
	for _, part := range splitPreviewMessages(text, r.previewLinkPattern()) {
		if err := send(ctx, to, part); err != nil {
			return err
		}
	}
	return nil
}

// splitPreviewMessages breaks text into an ordered sequence of messages:
// any line matching previewLink becomes its own message, and the text
// before/after it (if any) stays grouped, in order, around it.
func splitPreviewMessages(text string, previewLink *regexp.Regexp) []string {
	if previewLink == nil {
		return []string{text}
	}
	lines := strings.Split(text, "\n")
	var out []string
	var buf []string
	flush := func() {
		if joined := strings.TrimSpace(strings.Join(buf, "\n")); joined != "" {
			out = append(out, joined)
		}
		buf = buf[:0]
	}
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if previewLink.MatchString(trimmed) {
			flush()
			out = append(out, trimmed)
			continue
		}
		buf = append(buf, line)
	}
	flush()
	if len(out) == 0 {
		return []string{text}
	}
	return out
}

var sitePath = regexp.MustCompile(`/i/[A-Za-z0-9_-]{8,64}`)

// Site tools give the model an opaque relative path. Expand it immediately
// before channel rendering, the same server-side pattern used for OAuth start
// links, so the model never has to reproduce a public hostname.
func (r router) expandSitePaths(text string) string {
	if r.publicURL == "" {
		return text
	}
	indices := sitePath.FindAllStringIndex(text, -1)
	if len(indices) == 0 {
		return text
	}
	var out strings.Builder
	last := 0
	for _, index := range indices {
		// Do not expand an already absolute URL (the byte before its path is
		// part of its host). Relative Markdown/text paths have punctuation,
		// whitespace or start-of-string before them.
		if index[0] > 0 && isURLHostByte(text[index[0]-1]) {
			continue
		}
		out.WriteString(text[last:index[0]])
		out.WriteString(r.publicURL)
		out.WriteString(text[index[0]:index[1]])
		last = index[1]
	}
	if last == 0 {
		return text
	}
	out.WriteString(text[last:])
	return out.String()
}

func isURLHostByte(b byte) bool {
	return b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z' || b >= '0' && b <= '9' || b == '.' || b == '-'
}

func isGroupHandle(handle string) bool {
	return strings.HasPrefix(handle, "tgg:") || strings.HasPrefix(handle, "wag:") || strings.HasPrefix(handle, "img:")
}

func (r router) Typing(ctx context.Context, to string) {
	if cap, ok := mobileapi.CaptureFrom(ctx); ok && to == cap.Owner {
		return // the mobile app's request is already in flight — no indicator to show
	}
	if p := r.plugin(to); p != nil {
		p.Typing(ctx, to)
		return
	}
	if id, ok := strings.CutPrefix(to, "tg:"); ok && r.tg != nil {
		if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
			r.tg.Typing(ctx, chatID)
		}
	}
}

// OfferLocation shows a one-tap "share location" button where the channel
// supports it (Telegram). Elsewhere it does nothing. text/button are
// already resolved to the person's language by the caller (dispatcher.go)
// — router has no access to store.User.Lang itself.
func (r router) OfferLocation(ctx context.Context, to, text, button string) {
	id, ok := strings.CutPrefix(to, "tg:")
	if !ok || r.tg == nil {
		return
	}
	if chatID, err := strconv.ParseInt(id, 10, 64); err == nil {
		_ = r.tg.AskLocation(ctx, chatID, text, button)
	}
}

// host implements Host for plugins.
type host struct {
	a *app
	d *dispatcher
	r router
}

func (h *host) Config() *config.Config { return h.a.cfg }
func (h *host) Log() *slog.Logger      { return h.a.log }

func (h *host) Incoming(handle, text string, identities ...string) {
	h.a.detectLang(handle, text)
	h.a.incoming(h.d, h.r, handle, text, identities...)
}

func (h *host) IncomingLocation(handle string, lat, lon float64, identities ...string) {
	h.a.incomingLocation(h.d, h.r, handle, lat, lon, identities...)
}

func (h *host) IncomingVoice(handle string, audio []byte, mime string, identities ...string) {
	h.a.incomingVoice(h.d, h.r, handle, audio, mime, identities...)
}

func (h *host) IncomingPhoto(handle string, image []byte, mime, caption string, identities ...string) {
	h.a.detectLang(handle, caption)
	h.a.incomingPhoto(h.d, h.r, handle, image, mime, caption, identities...)
}

func (h *host) IncomingForwarded(handle, text string, identities ...string) {
	h.a.incomingForwarded(h.d, h.r, handle, text, identities...)
}

func (h *host) IncomingGroup(message group.Message) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.Incoming(message)
	}
}

func (h *host) IncomingGroupPhoto(message group.Message, image []byte, mime string) {
	message.Image, message.ImageMIME = image, mime
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.Incoming(message)
	}
}

func (h *host) IncomingGroupPollVote(channel, nativeID, author string, optionHashes [][]byte) {
	if manager, ok := h.a.agentGroupActions(); ok {
		manager.NativeVoteHashes(channel, nativeID, author, optionHashes)
	}
}

func (h *host) IncomingPollVote(handle, nativeID string, optionHashes [][]byte, identities ...string) {
	h.a.incomingPollVote(h.d, h.r, handle, nativeID, optionHashes, identities...)
}
