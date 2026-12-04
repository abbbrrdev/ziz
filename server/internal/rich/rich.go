// Package rich contains the channel-neutral shape of a structured Ziz
// message. Channel adapters decide how to present it (buttons, a poll, or a
// plain numbered list) without exposing a messenger SDK to the agent.
package rich

import (
	"errors"
	"net/url"
	"strings"
)

// ErrAlreadyShown is returned by RichActions.ShowOptions when the identical
// card (same title and options) was already shown to this person and hasn't
// been answered within the dedup window — a bug fix for a model re-asking
// show_options on every reply while the person hasn't tapped anything yet.
var ErrAlreadyShown = errors.New("this card was already shown and not yet answered")

// Message is an outgoing rich message. Image supports an already-downloaded
// image as well as a public HTTPS URL; a channel may gracefully fall back to
// Text when it cannot present a particular form.
type Message struct {
	Text    string
	Image   Image
	Buttons [][]Button
	Poll    *Poll
}

type Image struct {
	URL   string
	Bytes []byte
}

// Button has exactly one target: URL is opened by the messenger, Action is
// an opaque server-side id. Action ids are deliberately not user text.
type Button struct {
	Text   string
	URL    string
	Action string
}

// Poll is used by WhatsApp, whose buttons are not reliable for linked
// ordinary accounts. Each option points back to the same persisted action
// store as Telegram callback buttons.
type Poll struct {
	Question string
	Options  []PollOption
}

type PollOption struct {
	Text   string
	Action string
}

// Delivery is channel-specific metadata needed by the core after sending.
// NativePollID is set for a WhatsApp poll and then bound to persisted actions.
type Delivery struct {
	NativePollID string
}

// Options is the model-facing shape accepted by show_options.
type Options struct {
	Title     string   `json:"title"`
	Items     []Option `json:"items"`
	Note      string   `json:"note,omitempty"`
	Kind      string   `json:"kind,omitempty"` // tickets|product|place|link — see LinkKind
	Ephemeral bool     `json:"-"`              // never serialize extracted one-time data into a widget
}

type Option struct {
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Price    string `json:"price,omitempty"`
	ImageURL string `json:"image_url,omitempty"`
	URL      string `json:"url,omitempty"`
	MapURL   string `json:"map_url,omitempty"` // "📍 На карте" — a short map link instead of raw coordinates
	Choice   string `json:"choice,omitempty"`
}

func (o Options) Validate() error {
	if len([]rune(strings.TrimSpace(o.Title))) == 0 || len([]rune(o.Title)) > 160 {
		return errors.New("title must be 1–160 characters")
	}
	if len(o.Items) < 2 || len(o.Items) > 8 {
		return errors.New("items must contain 2–8 options")
	}
	for _, item := range o.Items {
		if strings.TrimSpace(item.Title) == "" || len([]rune(item.Title)) > 120 {
			return errors.New("every item needs a title up to 120 characters")
		}
		if len([]rune(item.Subtitle)) > 320 || len([]rune(item.Price)) > 80 || len([]rune(item.Choice)) > 160 {
			return errors.New("option text is too long")
		}
		if item.URL != "" && !httpsURL(item.URL) {
			return errors.New("option url must be an absolute http(s) URL")
		}
		if item.MapURL != "" && !httpsURL(item.MapURL) {
			return errors.New("option map_url must be an absolute http(s) URL")
		}
		if item.ImageURL != "" && !httpsURL(item.ImageURL) {
			return errors.New("image_url must be an absolute https URL")
		}
	}
	return nil
}

func httpsURL(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Host != "" && (u.Scheme == "https" || u.Scheme == "http")
}

// Text renders the universally useful part of an options card. The renderer
// turns its Markdown into the correct syntax for the actual channel.
func (o Options) Text() string {
	var b strings.Builder
	b.WriteString("# ")
	b.WriteString(strings.TrimSpace(o.Title))
	for i, item := range o.Items {
		b.WriteString("\n")
		b.WriteString(ordinal(i + 1))
		b.WriteString(". **")
		b.WriteString(strings.TrimSpace(item.Title))
		b.WriteString("**")
		if s := strings.TrimSpace(item.Subtitle); s != "" {
			b.WriteString("\n")
			b.WriteString(s)
		}
		if p := strings.TrimSpace(item.Price); p != "" {
			b.WriteString(" · ")
			b.WriteString(p)
		}
	}
	if note := strings.TrimSpace(o.Note); note != "" {
		b.WriteString("\n\n")
		b.WriteString(note)
	}
	return b.String()
}

// PlainList renders Options for a channel with no rich UI at all (iMessage,
// and any other handle the router doesn't recognize as Telegram or a
// plugin) — there are no buttons, no poll, nothing else on screen to frame
// the list, so unlike Text() this skips the title heading and the bold
// markup (both read as noise without a card around them) and always ends
// with the one line a text-only reply needs: a clean "1"–"8" answers it
// (internal/action.Store.ResolveNumber), or the person can just name the
// option. This is the whole message on that channel — callers must not
// send anything else describing it as a "card" or mentioning buttons.
func (o Options) PlainList() string {
	var b strings.Builder
	kind, shared := o.LinkKind(), o.SharedURL()
	for i, item := range o.Items {
		if i > 0 {
			b.WriteString("\n")
		}
		b.WriteString(ordinal(i + 1))
		b.WriteString(". ")
		b.WriteString(strings.TrimSpace(item.Title))
		if s := strings.TrimSpace(item.Subtitle); s != "" {
			b.WriteString(" — ")
			b.WriteString(s)
		}
		if p := strings.TrimSpace(item.Price); p != "" {
			b.WriteString(" · ")
			b.WriteString(p)
		}
		if item.URL != "" && shared == "" {
			b.WriteString("\n" + LinkEmoji(kind) + " ")
			b.WriteString(item.URL)
		}
		if item.MapURL != "" {
			b.WriteString("\n📍 ")
			b.WriteString(item.MapURL)
		}
	}
	if shared != "" {
		b.WriteString("\n" + SharedLinkEmoji(kind) + " ")
		b.WriteString(shared)
	}
	if note := strings.TrimSpace(o.Note); note != "" {
		b.WriteString("\n")
		b.WriteString(note)
	}
	b.WriteString("\nНапиши номер или название")
	return b.String()
}

// HistorySummary renders enough of a shown card (titles and buy/booking
// URLs) to save as the assistant's turn in store.History instead of empty
// text. show_options tells the model to say nothing else once it calls this
// tool, so without a summary like this, the next incoming message (the
// person's button choice, echoed back as plain text) arrives with no memory
// of which URL belongs to which option — the model can only re-query from
// scratch, which for show_options items whose Choice differs each query
// (e.g. kino sessions re-filtered by the "choice" text itself) loops forever
// instead of resolving to the one link the person actually picked.
func (o Options) HistorySummary() string {
	var b strings.Builder
	b.WriteString("[Показал варианты «")
	b.WriteString(strings.TrimSpace(o.Title))
	b.WriteString("»: ")
	for i, item := range o.Items {
		if i > 0 {
			b.WriteString("; ")
		}
		b.WriteString(strings.TrimSpace(item.Title))
		if item.URL != "" {
			b.WriteString(" → ")
			b.WriteString(item.URL)
		}
	}
	b.WriteString("]")
	return b.String()
}

func ordinal(n int) string { return string(rune('0' + n)) }
