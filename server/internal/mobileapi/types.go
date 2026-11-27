// Package mobileapi implements the server side of docs/tasks/48-mobile-api.md:
// the Ziz mobile app's contract (mobile/src/api/types.ts, mobile/src/api/http.ts)
// — sign-in by code, the shared "ziz" chat, rich-reply translation, a skills
// catalog and a per-person encrypted message journal. internal/app wires this
// package to the agent, onboarding, the outbound router and the public web
// server; this package itself knows nothing about HTTP, Telegram or the model.
package mobileapi

import (
	"encoding/json"
	"time"
)

// Avatar mirrors mobile/src/api/types.ts's Avatar union. Only the fields the
// active "kind" needs are set; the rest stay zero and are omitted from JSON.
type Avatar struct {
	Kind     string   `json:"kind"`
	Icon     string   `json:"icon,omitempty"`
	Color    string   `json:"color,omitempty"`
	Initials string   `json:"initials,omitempty"`
	Tint     int      `json:"tint,omitempty"`
	Members  []Avatar `json:"members,omitempty"`
}

// Chat mirrors mobile/src/api/types.ts's Chat.
type Chat struct {
	ID          string `json:"id"`
	Kind        string `json:"kind"`
	Title       string `json:"title"`
	Subtitle    string `json:"subtitle,omitempty"`
	Avatar      Avatar `json:"avatar"`
	IsAI        bool   `json:"isAI"`
	LastMessage string `json:"lastMessage"`
	UpdatedAt   string `json:"updatedAt"`
	Unread      int    `json:"unread"`
	Pinned      bool   `json:"pinned"`
	HeroID      string `json:"heroId,omitempty"`
}

// Author mirrors mobile/src/api/types.ts's Author.
type Author struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	IsMe  bool   `json:"isMe"`
	IsAI  bool   `json:"isAI"`
	Color string `json:"color,omitempty"`
}

// ChoiceOption is one button of a "choices" message: Label is what the
// person sees, Value is the exact text that comes back as their next
// message when they tap it. The two are allowed to differ — and when a
// card has several same-looking options (e.g. branches of the same
// restaurant), must — since the mobile app has no subtitle to show
// alongside the label the way Telegram's numbered list does.
type ChoiceOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// UnmarshalJSON also accepts a bare JSON string — the shape Message.Options
// and journal.RichPayload.Options used before Label/Value split apart. The
// encrypted journal is a single blob per person decoded in one shot (see
// Journal.readLocked): without this, any one old "choices" entry anywhere
// in someone's history would fail to decode the whole file, breaking every
// read AND write (Append reads first) for that person from then on.
func (o *ChoiceOption) UnmarshalJSON(data []byte) error {
	var plain string
	if err := json.Unmarshal(data, &plain); err == nil {
		o.Label, o.Value = plain, plain
		return nil
	}
	type alias ChoiceOption // avoid infinite recursion into this method
	var a alias
	if err := json.Unmarshal(data, &a); err != nil {
		return err
	}
	*o = ChoiceOption(a)
	return nil
}

// Cover is the link card's cover (mobile's MessageBody "link" variant).
type Cover struct {
	BG       string `json:"bg"`
	FG       string `json:"fg"`
	Kicker   string `json:"kicker"`
	Headline string `json:"headline"`
}

// SeatmapSeat is one seat in a "seatmap" message's row — see Message.Rows.
type SeatmapSeat struct {
	Place string `json:"place"`
	// X is Place parsed as a number — kino.kz's own seat numbering already
	// carries the aisle gap (a row can jump straight from 7 to 11) — not a
	// raw pixel coordinate: the client lays seats out by X, not by array
	// index, so the illustration's aisles match kino.kz's own.
	X      int    `json:"x"`
	Status string `json:"status"` // "free" | "other" | "taken"
}

// SeatmapRow is one hall row, left to right.
type SeatmapRow struct {
	Label string        `json:"label"`
	Seats []SeatmapSeat `json:"seats"`
}

// Message mirrors mobile/src/api/types.ts's Message & MessageBody, flattened
// into one struct: Type selects which of the other fields apply, the rest
// stay zero and are omitted. The server only ever produces "text", "choices",
// "link", "image" and "seatmap" (see Translate) — "event", "voice" and "poll"
// are not produced here, though a future feature may reuse the shape.
type Message struct {
	ID        string `json:"id"`
	ChatID    string `json:"chatId"`
	Author    Author `json:"author"`
	CreatedAt string `json:"createdAt"`
	Reaction  string `json:"reaction,omitempty"`

	Type    string `json:"type"`
	Seconds int    `json:"seconds,omitempty"`

	Text string `json:"text,omitempty"` // text, image caption

	Options []ChoiceOption `json:"options,omitempty"` // choices

	Title string `json:"title,omitempty"` // link, seatmap
	Host  string `json:"host,omitempty"`  // link
	URL   string `json:"url,omitempty"`   // link
	Cover *Cover `json:"cover,omitempty"` // link

	URI string `json:"uri,omitempty"` // image

	Rows []SeatmapRow `json:"rows,omitempty"` // seatmap
}

// SkillAuthor mirrors Skill.author in mobile/src/api/types.ts: a
// community/friend skill's byline (initials + tint index).
type SkillAuthor struct {
	Initials string `json:"initials"`
	Tint     int    `json:"tint"`
}

// Skill mirrors mobile/src/api/types.ts's Skill.
type Skill struct {
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	Subtitle string       `json:"subtitle"`
	Icon     string       `json:"icon"`
	Color    string       `json:"color"`
	Enabled  bool         `json:"enabled"`
	Section  string       `json:"section"`
	Author   *SkillAuthor `json:"author,omitempty"`
}

func iso(t time.Time) string { return t.UTC().Format(time.RFC3339) }
