package mail

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// bulkLabels disqualify a message from ever becoming a proactive
// notification, with no model call needed: Gmail already sorted it as bulk
// mail, or it isn't a message someone should be alerted about at all.
var bulkLabels = map[string]bool{
	"CATEGORY_PROMOTIONS": true, "CATEGORY_SOCIAL": true, "CATEGORY_FORUMS": true,
	"SPAM": true, "TRASH": true, "DRAFT": true, "SENT": true,
}

// importantKeywords are subject/snippet hints — bills, deadlines, government,
// banks — that make a message worth a model's attention even when Gmail
// filed it outside the primary inbox category (ru/kk/en, since Ziz's people write in all three).
var importantKeywords = []string{
	"счёт", "счет", "оплат", "due", "deadline", "дедлайн", "важно", "urgent", "срочно",
	"подтвер", "verify", "банк", "kaspi", "halyk", "egov", "суд", "штраф", "налог",
	"виза", "viza", "собеседован", "interview", "договор", "contract",
}

func isBulk(labels []string) bool {
	for _, l := range labels {
		if bulkLabels[l] {
			return true
		}
	}
	return false
}

func hasCategory(labels []string) bool {
	for _, l := range labels {
		if strings.HasPrefix(l, "CATEGORY_") {
			return true
		}
	}
	return false
}

// Candidate reports whether a message clears the cheap, free rules and is
// worth a single short model call to judge importance: it isn't bulk mail,
// and either sits in Gmail's "Primary" tab or hits a known keyword.
func Candidate(m Message) bool {
	if isBulk(m.Labels) {
		return false
	}
	if !hasCategory(m.Labels) { // no CATEGORY_* label at all = Primary tab
		return true
	}
	s := strings.ToLower(m.Subject + " " + m.Snippet)
	for _, k := range importantKeywords {
		if strings.Contains(s, k) {
			return true
		}
	}
	return false
}

// handleState is what Watch persists per connected person.
type handleState struct {
	HistoryID   string `json:"history_id"`
	NotifyDate  string `json:"notify_date,omitempty"`  // local YYYY-MM-DD the counter below is for
	NotifyCount int    `json:"notify_count,omitempty"` // proactive notices sent that date
}

// Watch keeps, per handle, the Gmail history id polling resumes from and the
// day's notification count (data/mail.json), the same atomic-write pattern
// as internal/store and internal/outreach.
type Watch struct {
	mu   sync.Mutex
	path string
	s    map[string]*handleState
}

func OpenWatch(dir string) (*Watch, error) {
	w := &Watch{path: filepath.Join(dir, "mail.json"), s: map[string]*handleState{}}
	b, err := os.ReadFile(w.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return w, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &w.s); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *Watch) save() error {
	b, err := json.MarshalIndent(w.s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(w.path), 0o700); err != nil {
		return err
	}
	tmp := w.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, w.path)
}

// HistoryID is the id polling should resume from, "" if handle was never seeded.
func (w *Watch) HistoryID(handle string) string {
	w.mu.Lock()
	defer w.mu.Unlock()
	if s, ok := w.s[handle]; ok {
		return s.HistoryID
	}
	return ""
}

// Seed records the starting history id right after connecting, so polling
// only ever sees mail that arrived after that point.
func (w *Watch) Seed(handle, historyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.s[handle] = &handleState{HistoryID: historyID}
	return w.save()
}

// Advance moves the cursor forward after a poll.
func (w *Watch) Advance(handle, historyID string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.s[handle]
	if !ok {
		s = &handleState{}
		w.s[handle] = s
	}
	s.HistoryID = historyID
	return w.save()
}

// Allow reports whether one more proactive notification may be sent to
// handle today (local time), without yet counting it — call MarkNotified
// once the notification is actually sent.
func (w *Watch) Allow(handle string, today string, limit int) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.s[handle]
	if !ok || s.NotifyDate != today {
		return true
	}
	return s.NotifyCount < limit
}

// MarkNotified records that a notification was sent to handle today.
func (w *Watch) MarkNotified(handle, today string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.s[handle]
	if !ok {
		s = &handleState{}
		w.s[handle] = s
	}
	if s.NotifyDate != today {
		s.NotifyDate, s.NotifyCount = today, 0
	}
	s.NotifyCount++
	return w.save()
}

// Forget drops handle's state, e.g. on email_disconnect.
func (w *Watch) Forget(handle string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.s, handle)
	return w.save()
}

// QuietHours reports whether now (local time) falls in Ziz's fixed quiet
// window 22:00–09:00, when proactive mail notifications are held back.
func QuietHours(now time.Time) bool {
	h := now.Hour()
	return h >= 22 || h < 9
}
