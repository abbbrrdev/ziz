// Package rfq keeps a parallel request for proposals from venues. It owns
// only durable data and deterministic comparison rules; WhatsApp, calls and
// chat delivery remain in internal/app.
package rfq

import (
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

const (
	StatusActive    = "active"
	StatusCompared  = "compared"
	StatusChosen    = "chosen"
	StatusCancelled = "cancelled"

	VenueWaiting  = "waiting"
	VenueReplied  = "replied"
	VenueDeclined = "declined"
	VenueNoAnswer = "no_answer"
	VenueDeferred = "deferred"
)

// Brief is the fixed request sent to every venue. Changes to it need a new
// decision from the person; venues may only be asked to clarify this brief.
type Brief struct {
	Date   string `json:"date"`
	Time   string `json:"time"`
	People int    `json:"people"`
	Budget int    `json:"budget,omitempty"` // tenge, total budget
	Area   string `json:"area,omitempty"`
	Wishes string `json:"wishes,omitempty"`
}

// Venue is one recipient of the request. Number is the visible test-mode
// route: replying "2: ..." maps back to the second venue in this RFQ.
type Venue struct {
	ID       string  `json:"id"`
	Number   int     `json:"number"`
	Name     string  `json:"name"`
	Address  string  `json:"address,omitempty"`
	Phone    string  `json:"phone,omitempty"`
	WhatsApp string  `json:"whatsapp,omitempty"`
	Rating   float64 `json:"rating,omitempty"`
	URL      string  `json:"url,omitempty"`
	MapURL   string  `json:"map_url,omitempty"`
	Hours    string  `json:"hours,omitempty"`

	Channel    string `json:"channel,omitempty"` // whatsapp | call
	ThreadID   string `json:"thread_id,omitempty"`
	CallRef    string `json:"call_ref,omitempty"`
	State      string `json:"state"`
	FollowedUp bool   `json:"followed_up,omitempty"`
}

// Quote is the normalized form of a venue response. Monetary fields are
// whole tenge; zero means the venue did not state that value. Available is
// yes, no or unknown rather than a bool so lack of an answer is never
// mistaken for a rejection.
type Quote struct {
	Venue          string    `json:"venue"`
	VenueID        string    `json:"venue_id,omitempty"`
	Channel        string    `json:"channel"`
	Available      string    `json:"available"`
	PricePerPerson int       `json:"price_per_person,omitempty"`
	Total          int       `json:"total,omitempty"`
	Deposit        int       `json:"deposit,omitempty"`
	Conditions     []string  `json:"conditions,omitempty"`
	Notes          string    `json:"notes,omitempty"`
	Followup       string    `json:"followup,omitempty"` // one safe clarification, if details are missing
	Raw            string    `json:"raw"`
	ReceivedAt     time.Time `json:"received_at"`
	Status         string    `json:"status"`
}

// RFQ is a request for proposals. TaskID points at the parent long-running
// task; its child threads and calls are recorded in Venues.
type RFQ struct {
	ID       string    `json:"id"`
	Owner    string    `json:"owner"`
	Brief    Brief     `json:"brief"`
	Venues   []Venue   `json:"venues"`
	Quotes   []Quote   `json:"quotes"`
	Deadline time.Time `json:"deadline"`
	TaskID   string    `json:"task_id"`
	Status   string    `json:"status"`
	ChosenID string    `json:"chosen_id,omitempty"`
	Created  time.Time `json:"created"`
	Updated  time.Time `json:"updated"`
}

func (r RFQ) Terminal() bool { return r.Status == StatusChosen || r.Status == StatusCancelled }

// Store atomically persists data/rfq.json, separately from generic tasks.
type Store struct {
	mu   sync.Mutex
	path string
	rfqs []*RFQ
	now  func() time.Time
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "rfq.json"), now: time.Now}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := json.Unmarshal(b, &s.rfqs); err != nil {
		return nil, fmt.Errorf("rfq.json: %w", err)
	}
	return s, nil
}

// Create starts one RFQ. At most two active requests belong to one owner.
func (s *Store) Create(owner string, brief Brief, venues []Venue, deadline time.Time, taskID string) (RFQ, error) {
	if strings.TrimSpace(owner) == "" {
		return RFQ{}, errors.New("rfq owner is required")
	}
	if len(venues) < 2 || len(venues) > 8 {
		return RFQ{}, errors.New("rfq needs from 2 to 8 venues")
	}
	if brief.People < 1 {
		return RFQ{}, errors.New("rfq needs the number of people")
	}
	if strings.TrimSpace(brief.Date) == "" || strings.TrimSpace(brief.Time) == "" {
		return RFQ{}, errors.New("rfq needs date and time")
	}
	if deadline.IsZero() {
		return RFQ{}, errors.New("rfq needs a deadline")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	active := 0
	for _, existing := range s.rfqs {
		if existing.Owner == owner && !existing.Terminal() {
			active++
		}
	}
	if active >= 2 {
		return RFQ{}, errors.New("у человека уже два активных запроса предложений — сначала закончи или отмени один")
	}

	clean := make([]Venue, 0, len(venues))
	seen := map[string]bool{}
	for i, v := range venues {
		v.Name = strings.TrimSpace(v.Name)
		if v.Name == "" {
			return RFQ{}, fmt.Errorf("место %d без названия", i+1)
		}
		key := strings.ToLower(v.Name + "\x00" + v.Address)
		if seen[key] {
			return RFQ{}, fmt.Errorf("место %q добавлено дважды", v.Name)
		}
		seen[key] = true
		v.ID, v.Number, v.State = venueID(), i+1, VenueWaiting
		clean = append(clean, v)
	}
	now := s.now()
	r := &RFQ{ID: newID(), Owner: owner, Brief: brief, Venues: clean, Deadline: deadline, TaskID: taskID,
		Status: StatusActive, Created: now, Updated: now}
	s.rfqs = append(s.rfqs, r)
	return clone(*r), s.saveLocked()
}

func (s *Store) Get(owner, id string) (RFQ, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil || r.Owner != owner {
		return RFQ{}, fmt.Errorf("запрос %s не найден", id)
	}
	return clone(*r), nil
}

func (s *Store) Active(owner string) []RFQ {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RFQ
	for _, r := range s.rfqs {
		if r.Owner == owner && !r.Terminal() {
			out = append(out, clone(*r))
		}
	}
	slices.SortFunc(out, func(a, b RFQ) int { return b.Updated.Compare(a.Updated) })
	return out
}

// SetVenueContact records which child transport is waiting for this venue.
func (s *Store) SetVenueContact(id, venueID, channel, threadID, callRef string) (RFQ, error) {
	return s.update(id, func(r *RFQ, v *Venue) error {
		v.Channel, v.ThreadID, v.CallRef = channel, threadID, callRef
		return nil
	}, venueID)
}

// FindByThread and FindByCallRef route external events to their RFQ.
func (s *Store) FindByThread(threadID string) (RFQ, Venue, bool) {
	return s.findVenue(func(v Venue) bool { return v.ThreadID == threadID })
}

func (s *Store) FindByCallRef(ref string) (RFQ, Venue, bool) {
	return s.findVenue(func(v Venue) bool { return v.CallRef == ref })
}

func (s *Store) findVenue(match func(Venue) bool) (RFQ, Venue, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rfqs {
		// A chosen RFQ still owns the selected venue's open thread until the
		// booking is confirmed. Cancelled requests deliberately stop routing.
		if r.Status == StatusCancelled {
			continue
		}
		for _, v := range r.Venues {
			if match(v) {
				return clone(*r), v, true
			}
		}
	}
	return RFQ{}, Venue{}, false
}

// RecordQuote replaces the venue's latest normalized quote.
func (s *Store) RecordQuote(id, venueID string, q Quote) (RFQ, error) {
	return s.update(id, func(r *RFQ, v *Venue) error {
		q.Venue, q.VenueID, q.Channel = v.Name, v.ID, first(q.Channel, v.Channel)
		if q.ReceivedAt.IsZero() {
			q.ReceivedAt = s.now()
		}
		q.Raw = strings.TrimSpace(q.Raw)
		if len(q.Raw) > 4000 {
			q.Raw = q.Raw[:4000]
		}
		if q.Available == "" {
			q.Available = "unknown"
		}
		if q.Status == "" {
			q.Status = VenueReplied
		}
		v.State = q.Status
		for i := range r.Quotes {
			if r.Quotes[i].VenueID == v.ID {
				r.Quotes[i] = q
				return nil
			}
		}
		r.Quotes = append(r.Quotes, q)
		return nil
	}, venueID)
}

func (s *Store) MarkVenue(id, venueID, state string) (RFQ, error) {
	return s.update(id, func(_ *RFQ, v *Venue) error {
		v.State = state
		return nil
	}, venueID)
}

func (s *Store) MarkFollowedUp(id, venueID string) (RFQ, error) {
	return s.update(id, func(_ *RFQ, v *Venue) error {
		v.FollowedUp, v.State = true, VenueWaiting
		return nil
	}, venueID)
}

func (s *Store) MarkCompared(id string) (RFQ, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil {
		return RFQ{}, fmt.Errorf("запрос %s не найден", id)
	}
	if r.Status == StatusActive {
		r.Status, r.Updated = StatusCompared, s.now()
		if err := s.saveLocked(); err != nil {
			return RFQ{}, err
		}
	}
	return clone(*r), nil
}

func (s *Store) Choose(owner, id, venue string) (RFQ, Venue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil || r.Owner != owner {
		return RFQ{}, Venue{}, fmt.Errorf("запрос %s не найден", id)
	}
	if r.Terminal() {
		return RFQ{}, Venue{}, errors.New("этот запрос уже завершён")
	}
	v := resolveVenue(r, venue)
	if v == nil {
		return RFQ{}, Venue{}, fmt.Errorf("место %q не найдено в запросе", venue)
	}
	r.Status, r.ChosenID, r.Updated = StatusChosen, v.ID, s.now()
	if err := s.saveLocked(); err != nil {
		return RFQ{}, Venue{}, err
	}
	return clone(*r), *v, nil
}

// Venue resolves a venue without changing the RFQ. Callers use it to ensure
// a selection is still actionable before marking the request chosen.
func (s *Store) Venue(owner, id, ref string) (RFQ, Venue, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil || r.Owner != owner {
		return RFQ{}, Venue{}, fmt.Errorf("запрос %s не найден", id)
	}
	v := resolveVenue(r, ref)
	if v == nil {
		return RFQ{}, Venue{}, fmt.Errorf("место %q не найдено в запросе", ref)
	}
	return clone(*r), *v, nil
}

func (s *Store) Cancel(owner, id string) (RFQ, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil || r.Owner != owner {
		return RFQ{}, fmt.Errorf("запрос %s не найден", id)
	}
	if !r.Terminal() {
		r.Status, r.Updated = StatusCancelled, s.now()
		if err := s.saveLocked(); err != nil {
			return RFQ{}, err
		}
	}
	return clone(*r), nil
}

// Due reports active RFQs whose deadline passed and no comparison was sent.
func (s *Store) Due(now time.Time) []RFQ {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []RFQ
	for _, r := range s.rfqs {
		if r.Status == StatusActive && !r.Deadline.After(now) {
			out = append(out, clone(*r))
		}
	}
	return out
}

// Settled is true when every venue either answered, declined or exhausted a
// call attempt. A deferred call is intentionally not settled before deadline.
func (r RFQ) Settled() bool {
	for _, v := range r.Venues {
		switch v.State {
		case VenueReplied, VenueDeclined, VenueNoAnswer:
		default:
			return false
		}
	}
	return len(r.Venues) > 0
}

func (s *Store) update(id string, mutate func(*RFQ, *Venue) error, venueID string) (RFQ, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.findLocked(id)
	if r == nil {
		return RFQ{}, fmt.Errorf("запрос %s не найден", id)
	}
	for i := range r.Venues {
		if r.Venues[i].ID != venueID {
			continue
		}
		if err := mutate(r, &r.Venues[i]); err != nil {
			return RFQ{}, err
		}
		r.Updated = s.now()
		if err := s.saveLocked(); err != nil {
			return RFQ{}, err
		}
		return clone(*r), nil
	}
	return RFQ{}, fmt.Errorf("место %s не найдено в запросе", venueID)
}

func (s *Store) findLocked(id string) *RFQ {
	for _, r := range s.rfqs {
		if r.ID == id {
			return r
		}
	}
	return nil
}

func (s *Store) saveLocked() error {
	b, err := json.MarshalIndent(s.rfqs, "", "  ")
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

func resolveVenue(r *RFQ, ref string) *Venue {
	ref = strings.Trim(strings.ToLower(strings.TrimSpace(ref)), "#«»\"' ")
	for i := range r.Venues {
		v := &r.Venues[i]
		if strings.ToLower(v.ID) == ref || fmt.Sprint(v.Number) == ref || strings.EqualFold(v.Name, ref) {
			return v
		}
	}
	for i := range r.Venues {
		v := &r.Venues[i]
		if strings.Contains(strings.ToLower(v.Name), ref) {
			return v
		}
	}
	return nil
}

func clone(r RFQ) RFQ {
	r.Venues = slices.Clone(r.Venues)
	r.Quotes = slices.Clone(r.Quotes)
	for i := range r.Quotes {
		r.Quotes[i].Conditions = slices.Clone(r.Quotes[i].Conditions)
	}
	return r
}

func first(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func newID() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return "q" + hex.EncodeToString(b)
}

func venueID() string {
	b := make([]byte, 3)
	_, _ = rand.Read(b)
	return "v" + hex.EncodeToString(b)
}
