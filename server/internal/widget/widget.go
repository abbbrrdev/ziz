// Package widget holds the static HTML/CSS/JS for Telegram's live in-chat
// Widgets (Bot API 10.4, see core.telegram.org/bots/widgets) and the Go side
// of the compact chat_data JSON each one reads. A widget's HTML can never
// change after it's sent — only chat_data/public_data can — so every
// template here is content-free: it renders whatever the current chat_data
// says and re-renders on the chatDataChanged event the client fires after
// editMessageWidgetData. Templates are embedded verbatim (already
// hand-minified: no comments, no incidental whitespace) rather than
// minified at build time, since there is no JS toolchain in this
// stdlib-only server.
package widget

import (
	"bytes"
	"compress/zlib"
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// Telegram's own limits (core.telegram.org/bots/widgets): the HTML must fit
// in 32768 bytes, and in 4096 bytes once the server zlib(9)-compresses it.
// chat_data and public_data are each capped at 1024 bytes of UTF-8.
const (
	MaxHTMLBytes       = 32768
	MaxCompressedBytes = 4096
	MaxDataBytes       = 1024
)

// Kind is one of the four templates Ziz ships.
type Kind string

const (
	Options  Kind = "options"
	Confirm  Kind = "confirm"
	Status   Kind = "status"
	Briefing Kind = "briefing"
	Seatmap  Kind = "seatmap"
)

//go:embed templates/options.html
var optionsHTML string

//go:embed templates/confirm.html
var confirmHTML string

//go:embed templates/status.html
var statusHTML string

//go:embed templates/briefing.html
var briefingHTML string

//go:embed templates/seatmap.html
var seatmapHTML string

// HTML returns the static widget document for kind.
func HTML(kind Kind) (string, error) {
	switch kind {
	case Options:
		return optionsHTML, nil
	case Confirm:
		return confirmHTML, nil
	case Status:
		return statusHTML, nil
	case Briefing:
		return briefingHTML, nil
	case Seatmap:
		return seatmapHTML, nil
	default:
		return "", fmt.Errorf("widget: unknown kind %q", kind)
	}
}

// Size returns a width/height anchor (logical pixels, Telegram's documented
// range is roughly 200–600 wide and 50–600 tall) sized to the actual amount
// of content, so the widget never needs internal scrolling (Telegram
// widgets can't scroll).
func Size(kind Kind, rows int) (width, height int) {
	clamp := func(h, lo, hi int) int {
		if h < lo {
			return lo
		}
		if h > hi {
			return hi
		}
		return h
	}
	switch kind {
	case Options:
		return 320, clamp(60+56*rows, 160, 560)
	case Confirm:
		return 300, 120
	case Status:
		return 300, clamp(50+34*rows, 120, 400)
	case Briefing:
		return 320, clamp(60+70*rows, 160, 560)
	case Seatmap:
		return 580, clamp(40+26*rows, 160, 580)
	default:
		return 320, 240
	}
}

// CheckHTML validates a template against Telegram's two size limits. It's
// meant to run once in a test for every embedded template — the HTML itself
// never varies at runtime, so there is nothing to check in production.
func CheckHTML(html string) error {
	if n := len(html); n > MaxHTMLBytes {
		return fmt.Errorf("widget html is %d bytes, over the %d limit", n, MaxHTMLBytes)
	}
	var buf bytes.Buffer
	w, err := zlib.NewWriterLevel(&buf, zlib.BestCompression)
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(html)); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	if n := buf.Len(); n > MaxCompressedBytes {
		return fmt.Errorf("widget html compresses to %d bytes, over the %d limit", n, MaxCompressedBytes)
	}
	return nil
}

// checkData marshals v and enforces the 1024-byte chat_data/public_data cap.
// Short JSON tags (one or two letters) are what keep real payloads under it.
func checkData(v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	if n := len(b); n > MaxDataBytes {
		return "", fmt.Errorf("widget chat_data is %d bytes, over the %d limit — show fewer/shorter items", n, MaxDataBytes)
	}
	return string(b), nil
}

// OptionsData is the options widget's chat_data: up to 6 choices. ID is the
// short internal/action id TelegramWidget.request sends back — never user
// text or a URL. Sel is set once a choice was made (editMessageWidgetData),
// so a refreshed/reopened widget still shows the right state.
type OptionsData struct {
	Title string            `json:"t"`
	Items []OptionsDataItem `json:"it"`
	Note  string            `json:"n,omitempty"`
	Sel   string            `json:"sel,omitempty"`
}

type OptionsDataItem struct {
	Title    string `json:"t"`
	Subtitle string `json:"s,omitempty"`
	Price    string `json:"p,omitempty"`
	URL      string `json:"u,omitempty"`
	MapURL   string `json:"m,omitempty"` // "📍 На карте" — a short /l/<id> map link, never raw coordinates
	ID       string `json:"i"`
}

func (d OptionsData) Marshal() (string, error) { return checkData(d) }

// ConfirmData is the confirm widget's chat_data. YesID/NoID are internal/action
// ids; Done/Result are filled in by editMessageWidgetData once the person answered.
type ConfirmData struct {
	Question string `json:"q"`
	YesID    string `json:"y"`
	NoID     string `json:"n"`
	Done     string `json:"d,omitempty"` // "", "yes", "no"
	Result   string `json:"r,omitempty"`
}

func (d ConfirmData) Marshal() (string, error) { return checkData(d) }

// StatusData is the status widget's chat_data: a read-only list of stages,
// re-sent via editMessageWidgetData as a task/booking advances.
type StatusData struct {
	Title string           `json:"t"`
	Steps []StatusDataStep `json:"st"`
	ETA   string           `json:"eta,omitempty"`
}

type StatusDataStep struct {
	Label string `json:"l"`
	State string `json:"s"` // "done", "now", "next"
}

func (d StatusData) Marshal() (string, error) { return checkData(d) }

// BriefingData is the morning briefing widget's chat_data: one section per
// non-empty fact group (see agent.Agent.Briefing's briefingSection).
type BriefingData struct {
	Date     string                `json:"d"`
	Sections []BriefingDataSection `json:"sec"`
}

type BriefingDataSection struct {
	Header string   `json:"h"`
	Lines  []string `json:"l"`
}

func (d BriefingData) Marshal() (string, error) { return checkData(d) }

// Seat states packed into SeatmapRow.Cells — see its doc comment.
const (
	SeatFree  = "f" // the hall's main/cheapest price zone, tappable
	SeatOther = "o" // a different price zone (still free), tappable
	SeatTaken = "x" // unavailable, not tappable
)

// SeatmapData is the seat-map widget's chat_data: a kino.kz-style grid, one
// row per hall row. Each row is packed into a single string —
// "<label>:<place><state><place><state>…" (see PackSeatmapRow) — not a JSON
// object per row and not one id per seat: minting a 24-byte internal/action
// id per seat is exactly what Options' own 6-item cap exists to avoid for
// a hall of 100+ seats. A tap instead sends the row label and place ("5:8")
// straight back via TelegramWidget.request; the caller resolves that against
// its own stored context for the session this widget was shown for (see
// internal/app/kino_seatmap.go) — nothing here needs a per-seat id. A hall
// much bigger than any seen so far can still overflow the 1024-byte budget;
// Marshal returns an error in that case, same as every other widget's data
// type, for the caller to fall back to a plain list.
type SeatmapData struct {
	Title string   `json:"t"`
	Rows  []string `json:"r"`
	Note  string   `json:"n,omitempty"`
}

// PackSeatmapRow packs one row's label and seats into SeatmapData.Rows'
// compact format. state must be SeatFree, SeatOther or SeatTaken — always a
// single non-digit letter, so the client can split tokens with /\d+[fox]/g
// without needing a per-cell separator.
func PackSeatmapRow(label string, places, states []string) string {
	var b strings.Builder
	b.WriteString(label)
	b.WriteByte(':')
	for i := range places {
		b.WriteString(places[i])
		b.WriteString(states[i])
	}
	return b.String()
}

func (d SeatmapData) Marshal() (string, error) { return checkData(d) }
