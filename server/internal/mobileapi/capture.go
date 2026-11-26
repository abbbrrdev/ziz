package mobileapi

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/i18n"
)

func linkHost(raw, lang string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return i18n.T(lang, "mobile.capture_link_fallback")
	}
	return u.Host
}

// Capture collects what would otherwise go straight out to a person's real
// channel (a button card, a photo, a generated document, an informational
// text) during one mobile-originated agent turn, in the order it happened,
// so the HTTP handler can translate it into mobile Message values instead of
// leaking it to Telegram/WhatsApp/iMessage and duplicating the reply
// (docs/tasks/48-mobile-api.md: "Ответы в мессенджер НЕ дублировать").
//
// internal/app's router and richManager check captureKey in ctx and, when
// present and the outgoing recipient is exactly Owner (never a third party
// such as a restaurant an outreach tool is calling), append here and return
// instead of actually sending.
type Capture struct {
	Owner string
	// Lang is the owner's store.User.Lang (internal/i18n), set once at
	// NewCapture — Messages uses it for the handful of fixed labels this
	// package itself generates (a link card's fallback host/kicker, a
	// generated document's host label), since none of that is model text.
	Lang string

	mu    sync.Mutex
	items []capturedItem
}

type capturedKind int

const (
	capturedText capturedKind = iota
	capturedOptions
	capturedImage
	capturedDocument
	capturedSeatmap
)

// OptionItem is the subset of rich.Option a capture needs to decide how to
// translate a card: a single item with a URL becomes a mobile "link" (a
// ticket, an invitation, a kino session), several items without one become
// mobile "choices". Choice is the exact text the model asked to get back on
// selection (rich.Option.Choice) — it can, and for disambiguation often
// must, differ from Title; falls back to Title when the tool left it empty.
type OptionItem struct {
	Title  string
	Choice string
	URL    string
}

type capturedItem struct {
	kind         capturedKind
	text         string
	items        []OptionItem
	imageURL     string
	imageCaption string
	docURL       string
	docFilename  string
	seatmapTitle string
	seatmapRows  []SeatmapRow
}

// NewCapture starts an empty capture for owner.
func NewCapture(owner, lang string) *Capture { return &Capture{Owner: owner, Lang: lang} }

func (c *Capture) add(it capturedItem) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.items = append(c.items, it)
}

// AddText records a plain informational message (e.g. a tool's direct
// Send side effect, or a channel's plain-text fallback for a card).
func (c *Capture) AddText(text string) {
	if text = strings.TrimSpace(text); text != "" {
		c.add(capturedItem{kind: capturedText, text: text})
	}
}

// AddOptions records a show_options/ask_choice card, in order.
func (c *Capture) AddOptions(title string, items []OptionItem) {
	if len(items) == 0 {
		return
	}
	c.add(capturedItem{kind: capturedOptions, text: title, items: items})
}

// AddLink records a standalone OG-preview-worthy URL — an invitation
// (/i/<slug>), a document download (/d/<token>) or similar — the way a
// messenger would unfurl it into its own link-preview card. kicker is a
// short all-caps label ("ПРИГЛАШЕНИЕ", "ДОКУМЕНТ"); title is the visible
// headline.
func (c *Capture) AddLink(url, title, kicker string) {
	if url == "" {
		return
	}
	c.add(capturedItem{kind: capturedOptions, items: []OptionItem{{Title: title, URL: url}}, text: kicker})
}

// AddSeatmap records a full kino.kz-style hall grid (see SeatmapRow) — the
// deterministic, every-seat alternative to AddOptions' model-picked handful,
// built straight from kino.HallPlan (internal/app/kino_seatmap_mobile.go)
// the same way sendKinoSeatmap builds the Telegram widget version.
func (c *Capture) AddSeatmap(title string, rows []SeatmapRow) {
	if len(rows) == 0 {
		return
	}
	c.add(capturedItem{kind: capturedSeatmap, seatmapTitle: title, seatmapRows: rows})
}

// AddImage records a photo or sticker already uploaded to a signed URL.
func (c *Capture) AddImage(url, caption string) {
	if url == "" {
		return
	}
	c.add(capturedItem{kind: capturedImage, imageURL: url, imageCaption: caption})
}

// AddDocument records a generated file (docx/xlsx/pptx/pdf, …) already
// uploaded to a signed download URL.
func (c *Capture) AddDocument(url, filename string) {
	if url == "" {
		return
	}
	c.add(capturedItem{kind: capturedDocument, docURL: url, docFilename: filename})
}

// Messages translates everything captured so far into mobile Message values
// authored by assistant, in capture order. idGen mints each message's id.
func (c *Capture) Messages(chatID string, assistant Author, idGen func() string, now time.Time) []Message {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Message, 0, len(c.items))
	for _, it := range c.items {
		m := Message{ID: idGen(), ChatID: chatID, Author: assistant, CreatedAt: iso(now)}
		switch it.kind {
		case capturedText:
			m.Type, m.Text = "text", it.text
		case capturedOptions:
			if len(it.items) == 1 && it.items[0].URL != "" {
				only := it.items[0]
				kicker := it.text
				if kicker == "" {
					kicker = i18n.T(c.Lang, "mobile.capture_link_kicker")
				}
				m.Type, m.Title, m.URL = "link", only.Title, only.URL
				m.Host = linkHost(only.URL, c.Lang)
				m.Cover = &Cover{BG: "#CFE3FF", FG: "#1446CC", Kicker: kicker, Headline: only.Title}
				break
			}
			m.Type = "choices"
			m.Options = make([]ChoiceOption, len(it.items))
			for i, opt := range it.items {
				value := opt.Choice
				if value == "" {
					value = opt.Title
				}
				m.Options[i] = ChoiceOption{Label: opt.Title, Value: value}
			}
		case capturedImage:
			m.Type, m.URI, m.Text = "image", it.imageURL, it.imageCaption
		case capturedDocument:
			m.Type, m.Title, m.Host, m.URL = "link", it.docFilename, i18n.T(c.Lang, "mobile.capture_document_host"), it.docURL
			m.Cover = &Cover{BG: "#111114", FG: "#FFFFFF", Kicker: i18n.T(c.Lang, "mobile.capture_file_kicker"), Headline: it.docFilename}
		case capturedSeatmap:
			m.Type, m.Title, m.Rows = "seatmap", it.seatmapTitle, it.seatmapRows
		}
		out = append(out, m)
	}
	return out
}

// PlainText renders everything captured so far as journal-friendly plain
// text lines, one per captured item, in order.
func (c *Capture) PlainText() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]string, 0, len(c.items))
	for _, it := range c.items {
		switch it.kind {
		case capturedText:
			out = append(out, it.text)
		case capturedOptions:
			labels := make([]string, len(it.items))
			for i, opt := range it.items {
				labels[i] = opt.Title
			}
			line := strings.Join(labels, ", ")
			if it.text != "" {
				line = it.text + ": " + line
			}
			out = append(out, line)
		case capturedImage:
			out = append(out, strings.TrimSpace("[Фото] "+it.imageCaption))
		case capturedDocument:
			out = append(out, "[Файл] "+it.docFilename)
		case capturedSeatmap:
			out = append(out, "[Карта мест] "+it.seatmapTitle)
		}
	}
	return out
}

type captureKey struct{}

// WithCapture attaches c to ctx for the duration of one agent turn.
func WithCapture(ctx context.Context, c *Capture) context.Context {
	return context.WithValue(ctx, captureKey{}, c)
}

// CaptureFrom reports the capture attached by WithCapture, if any.
func CaptureFrom(ctx context.Context) (*Capture, bool) {
	c, ok := ctx.Value(captureKey{}).(*Capture)
	return c, ok
}
