// Package store keeps Ziz's state (users, memory, history, reminders) in one
// JSON file. Writes are atomic (temp file + rename), so a crash never corrupts it.
package store

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

const maxHistory = 40 // messages kept per user

type Turn struct {
	Role string    `json:"role"` // "user" | "assistant"
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

type User struct {
	Handle       string    `json:"handle"`
	FirstSeen    time.Time `json:"first_seen,omitempty"`
	City         int       `json:"city,omitempty"`
	Facts        []string  `json:"facts,omitempty"`
	History      []Turn    `json:"history,omitempty"`
	VoiceReplies string    `json:"voice_replies,omitempty"` // "on" | "off"; empty uses automatic defaults

	// BriefingTime is the local "HH:MM" the morning briefing is sent at;
	// empty means it's off. BriefingSent is the local date (YYYY-MM-DD) it
	// was last sent, so it fires once per day. BriefingOffered marks that
	// Ziz already suggested turning it on, so it doesn't ask twice.
	BriefingTime    string `json:"briefing_time,omitempty"`
	BriefingSent    string `json:"briefing_sent,omitempty"`
	BriefingOffered bool   `json:"briefing_offered,omitempty"`

	// MailNotify is whether Ziz may proactively mention new important mail
	// (internal/mail). Turned on automatically when email is connected;
	// toggled from chat ("не присылай письма") via set_mail_notify.
	MailNotify bool `json:"mail_notify,omitempty"`

	// ProactiveOff turns off followup wake-ups (docs/tasks/03-proactive.md,
	// "не пиши мне первым") — inverted so the zero value is "enabled", the
	// default. ProactiveDate/ProactiveCount track the daily send limit
	// (ZIZ_PROACTIVE_MAX_DAY), reset whenever the date changes.
	ProactiveOff   bool   `json:"proactive_off,omitempty"`
	ProactiveDate  string `json:"proactive_date,omitempty"`
	ProactiveCount int    `json:"proactive_count,omitempty"`

	// Phone is this person's own number, normalized "+7…" — set by
	// set_my_phone (internal/agent). It's what call_me dials and what an
	// incoming call to Ziz's number is matched against (see FindByPhone).
	Phone string `json:"phone,omitempty"`

	// CallsDate/CallsCount track ZIZ_CALLS_USER_MAX_DAY, the same way
	// ProactiveDate/ProactiveCount track the followup limit — phone calls
	// cost real money, so they get their own daily cap (docs/tasks/05-calls.md).
	CallsDate  string `json:"calls_date,omitempty"`
	CallsCount int    `json:"calls_count,omitempty"`

	// HoldDate/HoldCount track ZIZ_HOLD_PER_DAY — «повиси на линии» calls
	// (hold_for_me, задача 15) can occupy a line for up to an hour each, so
	// they get a daily cap separate from ordinary calls.
	HoldDate  string `json:"hold_date,omitempty"`
	HoldCount int    `json:"hold_count,omitempty"`
}

// SetVoiceReplies stores the person's explicit outgoing voice preference.
func (st *Store) SetVoiceReplies(handle, mode string) error {
	if mode != "on" && mode != "off" {
		return errors.New("voice replies mode must be on or off")
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).VoiceReplies = mode
	return st.saveLocked()
}

// ProactiveEnabled reports whether Ziz may message this person first.
func (u User) ProactiveEnabled() bool { return !u.ProactiveOff }

type Reminder struct {
	ID     string    `json:"id"`
	Handle string    `json:"handle"`
	At     time.Time `json:"at"`
	Text   string    `json:"text"`
	Sent   bool      `json:"sent"`
}

type state struct {
	Cursor    int64            `json:"cursor"` // last processed chat.db ROWID
	Users     map[string]*User `json:"users"`
	Reminders []Reminder       `json:"reminders"`
}

type Store struct {
	mu   sync.Mutex
	path string
	s    state
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	st := &Store{path: filepath.Join(dir, "state.json"), s: state{Users: map[string]*User{}}}
	b, err := os.ReadFile(st.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return st, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &st.s); err != nil {
		return nil, fmt.Errorf("parse %s: %w", st.path, err)
	}
	if st.s.Users == nil {
		st.s.Users = map[string]*User{}
	}
	return st, nil
}

// saveLocked must be called with mu held.
func (st *Store) saveLocked() error {
	b, err := json.MarshalIndent(st.s, "", "  ")
	if err != nil {
		return err
	}
	tmp := st.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, st.path)
}

func (st *Store) Cursor() int64 {
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.s.Cursor
}

func (st *Store) SetCursor(c int64) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	if c <= st.s.Cursor {
		return nil
	}
	st.s.Cursor = c
	return st.saveLocked()
}

// User returns a copy of the user's record (creating it on first contact).
func (st *Store) User(handle string, defaultCity int) User {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, defaultCity)
	cp := *u
	cp.Facts = slices.Clone(u.Facts)
	cp.History = slices.Clone(u.History)
	return cp
}

func (st *Store) userLocked(handle string, defaultCity int) *User {
	u, ok := st.s.Users[handle]
	if !ok {
		u = &User{Handle: handle, FirstSeen: time.Now().UTC(), City: defaultCity}
		st.s.Users[handle] = u
	}
	return u
}

func (st *Store) AppendHistory(handle string, turns ...Turn) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	for _, turn := range turns {
		if !turn.At.IsZero() && (u.FirstSeen.IsZero() || turn.At.Before(u.FirstSeen)) {
			u.FirstSeen = turn.At.UTC()
		}
	}
	u.History = append(u.History, turns...)
	if n := len(u.History); n > maxHistory {
		u.History = slices.Clone(u.History[n-maxHistory:])
	}
	return st.saveLocked()
}

func (st *Store) Remember(handle, fact string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if !slices.Contains(u.Facts, fact) {
		u.Facts = append(u.Facts, fact)
	}
	return st.saveLocked()
}

func (st *Store) Forget(handle, fact string) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	i := slices.Index(u.Facts, fact)
	if i < 0 {
		return false, nil
	}
	u.Facts = slices.Delete(u.Facts, i, i+1)
	return true, st.saveLocked()
}

func (st *Store) SetCity(handle string, city int) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).City = city
	return st.saveLocked()
}

func (st *Store) ResetHistory(handle string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).History = nil
	return st.saveLocked()
}

func (st *Store) AddReminder(handle string, at time.Time, text string) (Reminder, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	r := Reminder{ID: newID(), Handle: handle, At: at, Text: text}
	st.s.Reminders = append(st.s.Reminders, r)
	return r, st.saveLocked()
}

// PendingReminders returns unsent reminders of one user, soonest first.
func (st *Store) PendingReminders(handle string) []Reminder {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Reminder
	for _, r := range st.s.Reminders {
		if r.Handle == handle && !r.Sent {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Reminder) int { return a.At.Compare(b.At) })
	return out
}

func (st *Store) CancelReminder(handle, id string) (bool, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	i := slices.IndexFunc(st.s.Reminders, func(r Reminder) bool { return r.ID == id && r.Handle == handle && !r.Sent })
	if i < 0 {
		return false, nil
	}
	st.s.Reminders = slices.Delete(st.s.Reminders, i, i+1)
	return true, st.saveLocked()
}

// DueReminders returns reminders whose time has come and that are not yet sent.
func (st *Store) DueReminders(now time.Time) []Reminder {
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []Reminder
	for _, r := range st.s.Reminders {
		if !r.Sent && !r.At.After(now) {
			out = append(out, r)
		}
	}
	return out
}

// MarkSent flags a reminder as delivered and prunes old delivered ones.
func (st *Store) MarkSent(id string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	cutoff := time.Now().Add(-7 * 24 * time.Hour)
	st.s.Reminders = slices.DeleteFunc(st.s.Reminders, func(r Reminder) bool { return r.Sent && r.At.Before(cutoff) })
	for i := range st.s.Reminders {
		if st.s.Reminders[i].ID == id {
			st.s.Reminders[i].Sent = true
		}
	}
	return st.saveLocked()
}

// SetBriefingTime turns the morning briefing on ("08:00") or off ("").
func (st *Store) SetBriefingTime(handle, hhmm string) error {
	if hhmm != "" {
		if _, err := time.Parse("15:04", hhmm); err != nil {
			return fmt.Errorf("briefing time must be HH:MM: %w", err)
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	u.BriefingTime = hhmm
	u.BriefingSent = "" // lets the scheduler fire today, e.g. if the time just passed
	return st.saveLocked()
}

// SetMailNotify turns proactive "important mail" messages on or off for handle.
func (st *Store) SetMailNotify(handle string, on bool) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).MailNotify = on
	return st.saveLocked()
}

// SetProactive turns followup wake-ups on or off for handle.
func (st *Store) SetProactive(handle string, on bool) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).ProactiveOff = !on
	return st.saveLocked()
}

// AllowProactive reports whether one more proactive message may be sent to
// handle today (today is the person's local YYYY-MM-DD), without counting
// it yet — call MarkProactiveSent once it's actually sent.
func (st *Store) AllowProactive(handle, today string, limit int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.ProactiveDate != today {
		return true
	}
	return u.ProactiveCount < limit
}

// MarkProactiveSent records that a proactive message went out to handle today.
func (st *Store) MarkProactiveSent(handle, today string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.ProactiveDate != today {
		u.ProactiveDate, u.ProactiveCount = today, 0
	}
	u.ProactiveCount++
	return st.saveLocked()
}

// SetPhone saves handle's own phone number (set_my_phone), normalized to
// "+7…". Rejects anything that doesn't look like a Kazakh/Russian number.
func (st *Store) SetPhone(handle, phone string) (string, error) {
	norm := normalizePhone(phone)
	if norm == "" {
		return "", fmt.Errorf("не похоже на номер телефона: %q", phone)
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).Phone = norm
	return norm, st.saveLocked()
}

// FindByPhone looks up which person a phone number belongs to (an incoming
// call's caller ID) — the reverse of SetPhone. false means nobody has
// registered that number.
func (st *Store) FindByPhone(phone string) (handle string, ok bool) {
	norm := normalizePhone(phone)
	if norm == "" {
		return "", false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for h, u := range st.s.Users {
		if u.Phone == norm {
			return h, true
		}
	}
	return "", false
}

// normalizePhone keeps just the digits and renders a Kazakh/Russian number
// as "+7…"; anything else (wrong length, no digits at all) is rejected.
func normalizePhone(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	d := b.String()
	if len(d) == 11 && d[0] == '8' {
		d = "7" + d[1:]
	}
	if len(d) != 11 || d[0] != '7' {
		return ""
	}
	return "+" + d
}

// AllowCallToday reports whether one more phone call may be placed for
// handle today (ZIZ_CALLS_USER_MAX_DAY), without counting it yet — call
// MarkCallSent once the call actually starts. Mirrors AllowProactive/
// MarkProactiveSent.
func (st *Store) AllowCallToday(handle, today string, limit int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.CallsDate != today {
		return true
	}
	return u.CallsCount < limit
}

// MarkCallSent records that a phone call was placed for handle today.
func (st *Store) MarkCallSent(handle, today string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.CallsDate != today {
		u.CallsDate, u.CallsCount = today, 0
	}
	u.CallsCount++
	return st.saveLocked()
}

// AllowHoldToday / MarkHoldSent are AllowCallToday/MarkCallSent for «повиси
// на линии» calls (ZIZ_HOLD_PER_DAY) — each can hold a line for up to an
// hour, so they're capped separately from ordinary calls.
func (st *Store) AllowHoldToday(handle, today string, limit int) bool {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.HoldDate != today {
		return true
	}
	return u.HoldCount < limit
}

func (st *Store) MarkHoldSent(handle, today string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	u := st.userLocked(handle, 0)
	if u.HoldDate != today {
		u.HoldDate, u.HoldCount = today, 0
	}
	u.HoldCount++
	return st.saveLocked()
}

// MarkBriefingOffered records that Ziz already suggested the morning
// briefing to this person, so it won't suggest it again.
func (st *Store) MarkBriefingOffered(handle string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).BriefingOffered = true
	return st.saveLocked()
}

// MarkBriefingSent records the local date (YYYY-MM-DD) the briefing was sent
// (or skipped) for, so it doesn't fire twice the same day.
func (st *Store) MarkBriefingSent(handle, date string) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.userLocked(handle, 0).BriefingSent = date
	return st.saveLocked()
}

// BriefingDue is one person whose morning briefing time has come.
type BriefingDue struct {
	Handle string
	Late   time.Duration // how long ago the briefing time passed
}

// DueBriefings returns everyone whose briefing time has passed today and
// hasn't been sent yet. now must already be in the person's local time zone.
func (st *Store) DueBriefings(now time.Time) []BriefingDue {
	st.mu.Lock()
	defer st.mu.Unlock()
	today := now.Format(time.DateOnly)
	var out []BriefingDue
	for h, u := range st.s.Users {
		if u.BriefingTime == "" || u.BriefingSent == today {
			continue
		}
		t, err := time.Parse("15:04", u.BriefingTime)
		if err != nil {
			continue
		}
		target := time.Date(now.Year(), now.Month(), now.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
		if now.Before(target) {
			continue
		}
		out = append(out, BriefingDue{Handle: h, Late: now.Sub(target)})
	}
	slices.SortFunc(out, func(a, b BriefingDue) int { return cmp.Compare(a.Handle, b.Handle) })
	return out
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
