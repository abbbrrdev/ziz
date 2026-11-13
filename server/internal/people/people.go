// Package people stores birthdays and gift preferences for the people close
// to a Ziz user. It intentionally has its own file: these records are more
// structured (and more sensitive) than the user's ordinary chat memory.
package people

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// Person is one person remembered by an owner. Birthday is always MM-DD;
// BirthYear is optional because contact calendars often do not disclose it.
type Person struct {
	Owner     string   `json:"owner"`
	Name      string   `json:"name"`
	Birthday  string   `json:"birthday"`
	BirthYear int      `json:"birth_year,omitempty"`
	Likes     []string `json:"likes,omitempty"`
	Notes     string   `json:"notes,omitempty"`
	Source    string   `json:"source"`
}

// Reminder is a birthday that should be mentioned now. BirthdayYear is the
// year of the upcoming occurrence, not necessarily the person's birth year.
type Reminder struct {
	Person       Person
	Days         int
	BirthdayYear int
}

type record struct {
	Person
	Reminded map[string]int `json:"reminded,omitempty"` // lead days -> birthday year
}

type disk struct {
	People        []record             `json:"people"`
	GoogleImports map[string]time.Time `json:"google_imports,omitempty"`
}

// Store writes data/people.json atomically with owner-only permissions.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "people.json")}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := jsonUnmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("people.json: %w", err)
	}
	if s.disk.GoogleImports == nil {
		s.disk.GoogleImports = map[string]time.Time{}
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	b, err := jsonMarshalIndent(s.disk)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Upsert stores a person without duplicating the same owner/name pair.
// Non-empty preferences are merged so a later mention never loses an older
// one. A chat-supplied source wins over an imported Google date.
func (s *Store) Upsert(p Person) (Person, error) {
	p, err := normalize(p)
	if err != nil {
		return Person{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(p.Owner, p.Name); i >= 0 {
		r := &s.disk.People[i]
		// A date the person supplied themselves is more trustworthy than the
		// opaque all-day date Google exposes for a contact birthday. Importing
		// must fill gaps, never silently replace that manual memory.
		if p.Birthday != "" && (p.Source != "google" || r.Source == "" || r.Source == "google") {
			r.Birthday, r.BirthYear = p.Birthday, p.BirthYear
		}
		r.Likes = mergeLikes(r.Likes, p.Likes)
		if p.Notes != "" {
			r.Notes = p.Notes
		}
		if p.Source != "" && (p.Source != "google" || r.Source == "") {
			r.Source = p.Source
		}
		return copyPerson(r.Person), s.saveLocked()
	}
	s.disk.People = append(s.disk.People, record{Person: p})
	return copyPerson(p), s.saveLocked()
}

// List returns only the owner's people, alphabetically, and never exposes
// internal delivery bookkeeping.
func (s *Store) List(owner string) []Person {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Person
	for _, r := range s.disk.People {
		if r.Owner == owner {
			out = append(out, copyPerson(r.Person))
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}

// Find returns one person's saved details for this owner.
func (s *Store) Find(owner, name string) (Person, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if i := s.indexLocked(owner, name); i >= 0 {
		return copyPerson(s.disk.People[i].Person), true
	}
	return Person{}, false
}

// GoogleImported records the one explicit import. It is deliberately not a
// recurring synchronisation: birthdays are read only when the person asks.
func (s *Store) GoogleImported(owner string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, ok := s.disk.GoogleImports[owner]
	return ok
}

func (s *Store) MarkGoogleImported(owner string, at time.Time) error {
	if strings.TrimSpace(owner) == "" {
		return errors.New("owner is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.disk.GoogleImports == nil {
		s.disk.GoogleImports = map[string]time.Time{}
	}
	s.disk.GoogleImports[owner] = at
	return s.saveLocked()
}

// Due returns birthdays in the first reminder window (seven days out) or
// the final window (one day out). A delayed quiet-hours delivery remains due
// on the following morning, but each lead time is sent only once per year.
func (s *Store) Due(now time.Time) []Reminder {
	s.mu.Lock()
	defer s.mu.Unlock()
	today := midnight(now)
	var out []Reminder
	for _, r := range s.disk.People {
		if r.Birthday == "" {
			continue
		}
		date, year, ok := nextBirthday(r.Birthday, today)
		if !ok {
			continue
		}
		days := int(date.Sub(today).Hours() / 24)
		lead := 0
		switch {
		case days >= 2 && days <= 7:
			lead = 7
		case days >= 0 && days <= 1:
			lead = 1
		}
		if lead == 0 || r.Reminded[fmt.Sprint(lead)] == year {
			continue
		}
		out = append(out, Reminder{Person: copyPerson(r.Person), Days: days, BirthdayYear: year})
	}
	return out
}

// MarkReminded makes a successfully delivered reminder idempotent.
func (s *Store) MarkReminded(owner, name string, lead, birthdayYear int) error {
	if lead != 7 && lead != 1 {
		return errors.New("lead must be 7 or 1")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.indexLocked(owner, name)
	if i < 0 {
		return errors.New("person not found")
	}
	if s.disk.People[i].Reminded == nil {
		s.disk.People[i].Reminded = map[string]int{}
	}
	s.disk.People[i].Reminded[fmt.Sprint(lead)] = birthdayYear
	return s.saveLocked()
}

func (s *Store) indexLocked(owner, name string) int {
	key := personKey(owner, name)
	for i := range s.disk.People {
		if personKey(s.disk.People[i].Owner, s.disk.People[i].Name) == key {
			return i
		}
	}
	return -1
}

func normalize(p Person) (Person, error) {
	p.Owner, p.Name, p.Birthday, p.Notes, p.Source = strings.TrimSpace(p.Owner), strings.TrimSpace(p.Name), strings.TrimSpace(p.Birthday), strings.TrimSpace(p.Notes), strings.TrimSpace(p.Source)
	if p.Owner == "" || p.Name == "" {
		return Person{}, errors.New("owner and name are required")
	}
	if p.Birthday != "" {
		if _, _, ok := birthdayParts(p.Birthday); !ok {
			return Person{}, errors.New("birthday must be MM-DD")
		}
	}
	p.Likes = mergeLikes(nil, p.Likes)
	return p, nil
}

func mergeLikes(old, add []string) []string {
	out := slices.Clone(old)
	for _, like := range add {
		like = strings.TrimSpace(like)
		if like == "" || slices.ContainsFunc(out, func(v string) bool { return strings.EqualFold(v, like) }) {
			continue
		}
		out = append(out, like)
	}
	return out
}

func copyPerson(p Person) Person { p.Likes = slices.Clone(p.Likes); return p }

func personKey(owner, name string) string {
	return strings.TrimSpace(owner) + "\x00" + strings.ToLower(strings.TrimSpace(name))
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func birthdayParts(mmdd string) (time.Month, int, bool) {
	parsed, err := time.Parse("01-02", mmdd)
	if err != nil {
		return 0, 0, false
	}
	return parsed.Month(), parsed.Day(), true
}

func nextBirthday(mmdd string, today time.Time) (time.Time, int, bool) {
	month, day, ok := birthdayParts(mmdd)
	if !ok {
		return time.Time{}, 0, false
	}
	date := birthdayDate(today.Year(), month, day, today.Location())
	if date.Before(today) {
		date = birthdayDate(today.Year()+1, month, day, today.Location())
	}
	return date, date.Year(), true
}

// NextBirthday returns the upcoming occurrence in loc. It is useful to turn
// a remembered MM-DD date into a concrete flower-delivery date.
func NextBirthday(mmdd string, now time.Time) (time.Time, bool) {
	date, _, ok := nextBirthday(mmdd, midnight(now))
	return date, ok
}

func birthdayDate(year int, month time.Month, day int, loc *time.Location) time.Time {
	// February 29 is observed on February 28 in a non-leap year. It keeps a
	// reminder useful rather than silently skipping a whole year.
	if month == time.February && day == 29 && !isLeap(year) {
		day = 28
	}
	return time.Date(year, month, day, 0, 0, 0, 0, loc)
}

func isLeap(year int) bool { return year%4 == 0 && (year%100 != 0 || year%400 == 0) }
