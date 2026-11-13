// Package recipe stores and schedules reusable personal automations.
package recipe

import (
	"crypto/rand"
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

const DefaultMax = 10

type Trigger struct {
	Kind string `json:"kind"` // schedule | event
	// Schedule is a small cron-like representation. Every is daily, weekly or hourly.
	Every    string         `json:"every,omitempty"`
	Hour     int            `json:"hour,omitempty"`
	Minute   int            `json:"minute,omitempty"`
	Weekdays []time.Weekday `json:"weekdays,omitempty"`
	Hours    int            `json:"hours,omitempty"`
	Event    string         `json:"event,omitempty"` // new_email | outreach_reply | reminder
	From     string         `json:"from,omitempty"`
	Contains string         `json:"contains,omitempty"`
}

type Recipe struct {
	ID          string    `json:"id"`
	Owner       string    `json:"owner"`
	Title       string    `json:"title"`
	Instruction string    `json:"instruction"`
	Trigger     Trigger   `json:"trigger"`
	Enabled     bool      `json:"enabled"`
	LastRun     time.Time `json:"last_run,omitempty"`
	Runs        int       `json:"runs,omitempty"`
	Fails       int       `json:"fails,omitempty"`
	ShareCode   string    `json:"share_code,omitempty"`
	Created     time.Time `json:"created"`
	// Gallery fields are empty for private recipes. Public recipes are visible
	// only after a human operator sets Status to approved.
	Public        bool   `json:"public,omitempty"`
	Category      string `json:"category,omitempty"`
	Installs      int    `json:"installs,omitempty"`
	AuthorDisplay string `json:"author_display,omitempty"`
	Status        string `json:"status,omitempty"` // pending | approved | rejected
}

type Store struct {
	mu      sync.Mutex
	path    string
	recipes []Recipe
	max     int
}

func Open(dir string, max int) (*Store, error) {
	if max <= 0 {
		max = DefaultMax
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "recipes.json"), max: max}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &s.recipes); err != nil {
		return nil, fmt.Errorf("parse recipes: %w", err)
	}
	return s, nil
}
func (s *Store) saveLocked() error {
	b, e := json.MarshalIndent(s.recipes, "", "  ")
	if e != nil {
		return e
	}
	tmp := s.path + ".tmp"
	if e = os.WriteFile(tmp, b, 0o600); e != nil {
		return e
	}
	return os.Rename(tmp, s.path)
}
func clone(r Recipe) Recipe { r.Trigger.Weekdays = slices.Clone(r.Trigger.Weekdays); return r }
func (s *Store) List(owner string) []Recipe {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Recipe
	for _, r := range s.recipes {
		if r.Owner == owner {
			out = append(out, clone(r))
		}
	}
	return out
}
func (s *Store) Get(id string) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.recipes {
		if r.ID == id {
			return clone(r), nil
		}
	}
	return Recipe{}, errors.New("recipe not found")
}
func (s *Store) Create(r Recipe) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(r.Owner) == "" || strings.TrimSpace(r.Title) == "" || strings.TrimSpace(r.Instruction) == "" {
		return Recipe{}, errors.New("recipe owner, title and instruction are required")
	}
	if !r.Trigger.Valid() {
		return Recipe{}, errors.New("invalid recipe trigger")
	}
	n := 0
	for _, x := range s.recipes {
		if x.Owner == r.Owner {
			n++
		}
	}
	if n >= s.max {
		return Recipe{}, fmt.Errorf("recipe limit reached (%d)", s.max)
	}
	r.ID = recipeID("r_")
	r.Created = time.Now()
	s.recipes = append(s.recipes, r)
	return clone(r), s.saveLocked()
}
func (s *Store) Update(owner, id string, fn func(*Recipe) error) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recipes {
		if s.recipes[i].ID == id && s.recipes[i].Owner == owner {
			if e := fn(&s.recipes[i]); e != nil {
				return Recipe{}, e
			}
			if !s.recipes[i].Trigger.Valid() {
				return Recipe{}, errors.New("invalid recipe trigger")
			}
			return clone(s.recipes[i]), s.saveLocked()
		}
	}
	return Recipe{}, errors.New("recipe not found")
}
func (s *Store) Delete(owner, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, r := range s.recipes {
		if r.ID == id && r.Owner == owner {
			s.recipes = slices.Delete(s.recipes, i, i+1)
			return s.saveLocked()
		}
	}
	return errors.New("recipe not found")
}
func (s *Store) Due(now time.Time, loc *time.Location) []Recipe {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Recipe
	for _, r := range s.recipes {
		if r.Enabled && r.Trigger.Due(now, loc, r.LastRun) {
			out = append(out, clone(r))
		}
	}
	return out
}
func (s *Store) Finish(id string, at time.Time, err error) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.recipes {
		if s.recipes[i].ID == id {
			r := &s.recipes[i]
			r.LastRun = at
			if err != nil {
				r.Fails++
				if r.Fails >= 3 {
					r.Enabled = false
				}
			} else {
				r.Runs++
				r.Fails = 0
			}
			return clone(*r), s.saveLocked()
		}
	}
	return Recipe{}, errors.New("recipe not found")
}
func (s *Store) Share(owner, id string) (Recipe, error) {
	return s.Update(owner, id, func(r *Recipe) error {
		if r.ShareCode == "" {
			r.ShareCode = "ZIZ-" + strings.ToUpper(recipeID(""))[:4]
		}
		return nil
	})
}
func (s *Store) ByCode(code string) (Recipe, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.recipes {
		if strings.EqualFold(r.ShareCode, strings.TrimSpace(code)) {
			out := clone(r)
			out.Owner = ""
			out.ID = ""
			out.ShareCode = ""
			out.LastRun = time.Time{}
			out.Runs = 0
			out.Fails = 0
			return out, nil
		}
	}
	return Recipe{}, errors.New("recipe not found")
}
func recipeID(prefix string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s%x", prefix, b)
}

func (t Trigger) Valid() bool {
	switch t.Kind {
	case "schedule":
		switch t.Every {
		case "daily", "weekly":
			return t.Hour >= 0 && t.Hour < 24 && t.Minute >= 0 && t.Minute < 60 && (t.Every != "weekly" || len(t.Weekdays) > 0)
		case "hourly":
			return t.Hours >= 1
		}
	case "event":
		return t.Event == "new_email" || t.Event == "outreach_reply" || t.Event == "reminder"
	}
	return false
}
func (t Trigger) Due(now time.Time, loc *time.Location, last time.Time) bool {
	if t.Kind != "schedule" || !t.Valid() {
		return false
	}
	n := now.In(loc)
	if !last.IsZero() && now.Sub(last) < time.Hour {
		return false
	}
	switch t.Every {
	case "hourly":
		return last.IsZero() || now.Sub(last) >= time.Duration(t.Hours)*time.Hour
	case "daily":
		return n.Hour() == t.Hour && n.Minute() == t.Minute && (last.IsZero() || last.In(loc).Format(time.DateOnly) != n.Format(time.DateOnly))
	case "weekly":
		if n.Hour() != t.Hour || n.Minute() != t.Minute {
			return false
		}
		if !slices.Contains(t.Weekdays, n.Weekday()) {
			return false
		}
		return last.IsZero() || last.In(loc).Format("2006-01-02") != n.Format("2006-01-02")
	}
	return false
}

// ParseSchedule accepts the Russian forms supported by recipes.
func ParseSchedule(raw string) (Trigger, error) {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, "ё", "е")
	fields := strings.Fields(s)
	if len(fields) < 2 {
		return Trigger{}, errors.New("schedule must include time")
	}
	parseTime := func(x string) (int, int, error) {
		var h, m int
		if _, e := fmt.Sscanf(x, "%d:%d", &h, &m); e == nil && h >= 0 && h < 24 && m >= 0 && m < 60 {
			return h, m, nil
		}
		if _, e := fmt.Sscanf(x, "%d", &h); e == nil && h >= 0 && h < 24 {
			return h, 0, nil
		}
		return 0, 0, errors.New("bad time")
	}
	if strings.HasPrefix(s, "каждые ") && strings.Contains(s, "час") {
		var hours int
		if _, e := fmt.Sscanf(s, "каждые %d часа", &hours); e != nil || hours < 1 {
			return Trigger{}, errors.New("bad hourly interval")
		}
		return Trigger{Kind: "schedule", Every: "hourly", Hours: hours}, nil
	}
	if strings.HasPrefix(s, "каждый день ") {
		h, m, e := parseTime(strings.TrimSpace(strings.TrimPrefix(s, "каждый день")))
		return Trigger{Kind: "schedule", Every: "daily", Hour: h, Minute: m}, e
	}
	days := map[string]time.Weekday{"пн": time.Monday, "вт": time.Tuesday, "ср": time.Wednesday, "чт": time.Thursday, "пт": time.Friday, "сб": time.Saturday, "вс": time.Sunday}
	if d, ok := days[fields[0]]; ok {
		h, m, e := parseTime(fields[1])
		return Trigger{Kind: "schedule", Every: "weekly", Weekdays: []time.Weekday{d}, Hour: h, Minute: m}, e
	}
	return Trigger{}, errors.New("unknown schedule")
}
