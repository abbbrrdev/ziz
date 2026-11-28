package livecalls

import (
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/places"
)

// Evidence holds short-lived search results by owner. Only the caller that
// received the original place result may use its number as business evidence.
type Evidence struct {
	mu      sync.Mutex
	now     func() time.Time
	records map[string][]placeEvidence
}
type placeEvidence struct {
	name    string
	phones  map[string]bool
	expires time.Time
}

func NewEvidence() *Evidence {
	return &Evidence{now: time.Now, records: make(map[string][]placeEvidence)}
}

const evidenceTTL = 20 * time.Minute

func cleanName(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// RememberPlaces must receive server-returned search results, never model data.
func (e *Evidence) RememberPlaces(owner, source string, found []places.Place) {
	if e == nil || strings.TrimSpace(owner) == "" || (source != "2GIS" && source != "OpenStreetMap") {
		return
	}
	now := e.now()
	e.mu.Lock()
	defer e.mu.Unlock()
	old := e.records[owner][:0]
	for _, p := range e.records[owner] {
		if now.Before(p.expires) {
			old = append(old, p)
		}
	}
	for _, p := range found {
		name := cleanName(p.Name)
		if name == "" || strings.TrimSpace(p.Kind) == "" {
			continue
		}
		phones := make(map[string]bool)
		for _, phone := range append(append([]string(nil), p.Phones...), p.WhatsApp) {
			if n := places.Phone(phone); n != "" {
				phones[n] = true
			}
		}
		if len(phones) > 0 {
			old = append(old, placeEvidence{name: name, phones: phones, expires: now.Add(evidenceTTL)})
		}
	}
	if len(old) > 50 {
		old = old[len(old)-50:]
	}
	e.records[owner] = old
}
func (e *Evidence) FromPlaces(owner, name, phone string) bool {
	if e == nil {
		return false
	}
	n := places.Phone(phone)
	name = cleanName(name)
	if n == "" || name == "" {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	now := e.now()
	for _, p := range e.records[owner] {
		if now.Before(p.expires) && p.name == name && p.phones[n] {
			return true
		}
	}
	return false
}

// ForgetOwner clears in-memory evidence when a person deletes their data.
func (e *Evidence) ForgetOwner(owner string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	delete(e.records, owner)
	e.mu.Unlock()
}

var explicitPhone = regexp.MustCompile(`(?:\+?7|8)[\s()\-]*[0-9](?:[\s()\-]*[0-9]){9}`)
var privateLabel = regexp.MustCompile(`(?i)(сосед|подруг|друг[ау]?|мам[аеуы]?|пап[аеуы]?|супруг|частн|туыс|көрші|досым)`)
var businessLabel = regexp.MustCompile(`(?i)(ресторан|кафе|заведени|компани|салон|клиник|барбершоп|гостиниц|отел|мекеме|мейрамхана|дәмхана|ұйым)`)

// FromUser accepts only a phone and business name present in a human-authored
// message explicitly describing an organisation. A model claim is not evidence.
func FromUser(text, name, phone string) bool {
	if len(text) > 4096 || privateLabel.MatchString(text) || !businessLabel.MatchString(text) {
		return false
	}
	name = cleanName(name)
	if len([]rune(name)) < 2 || !containsWholeName(cleanName(text), name) {
		return false
	}
	norm := places.Phone(phone)
	if norm == "" {
		return false
	}
	for _, at := range explicitPhone.FindAllStringIndex(text, -1) {
		if at[0] > 0 && text[at[0]-1] >= '0' && text[at[0]-1] <= '9' {
			continue
		}
		if at[1] < len(text) && text[at[1]] >= '0' && text[at[1]] <= '9' {
			continue
		}
		if places.Phone(text[at[0]:at[1]]) == norm {
			return true
		}
	}
	return false
}

func containsWholeName(text, name string) bool {
	for start := 0; start < len(text); {
		at := strings.Index(text[start:], name)
		if at < 0 {
			return false
		}
		at += start
		end := at + len(name)
		before := true
		if at > 0 {
			r, _ := utf8.DecodeLastRuneInString(text[:at])
			before = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		after := true
		if end < len(text) {
			r, _ := utf8.DecodeRuneInString(text[end:])
			after = !unicode.IsLetter(r) && !unicode.IsDigit(r)
		}
		if before && after {
			return true
		}
		start = end
	}
	return false
}
