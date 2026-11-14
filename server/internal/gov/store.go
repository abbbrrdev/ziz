package gov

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

const (
	KindDriverLicense = "driver_license"
	KindInsurance     = "insurance"
	KindInspection    = "inspection"
	KindIdentityCard  = "identity_card"
	KindPassport      = "passport"
	KindVehicle       = "vehicle"
)

// Document contains every field this feature is permitted to retain. Vehicle
// data is accepted only when the person explicitly supplied it to doc_add.
type Document struct {
	Owner     string    `json:"owner"`
	Kind      string    `json:"kind"`
	ExpiresOn time.Time `json:"expires_on,omitempty"`
	Make      string    `json:"make,omitempty"`
	Model     string    `json:"model,omitempty"`
	Plate     string    `json:"plate,omitempty"`
}

type Reminder struct {
	Document Document
	Days     int
	Lead     int
}

type record struct {
	Document
	Reminded map[string]string `json:"reminded,omitempty"` // lead -> current expiry date
}

type disk struct {
	Documents []record `json:"documents"`
}

// Store atomically writes data/gov.json with owner-only permissions.
type Store struct {
	mu   sync.Mutex
	path string
	disk disk
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "gov.json")}
	b, err := os.ReadFile(s.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		return s, nil
	case err != nil:
		return nil, err
	}
	if err := jsonUnmarshal(b, &s.disk); err != nil {
		return nil, fmt.Errorf("gov.json: %w", err)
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

// Add creates or replaces a document of the same type and vehicle. Changing
// its expiry starts the 30/7/1 reminder cycle again.
func (s *Store) Add(doc Document) (Document, error) {
	doc, err := normalize(doc)
	if err != nil {
		return Document{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Documents {
		old := &s.disk.Documents[i]
		if old.Owner != doc.Owner || old.Kind != doc.Kind || old.Plate != doc.Plate {
			continue
		}
		if old.ExpiresOn != doc.ExpiresOn {
			old.Reminded = nil
		}
		old.Document = doc
		return copyDocument(old.Document), s.saveLocked()
	}
	s.disk.Documents = append(s.disk.Documents, record{Document: doc})
	return copyDocument(doc), s.saveLocked()
}

// List returns only the caller's safe fields, sorted for a stable "my
// documents" response.
func (s *Store) List(owner string) []Document {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Document
	for _, r := range s.disk.Documents {
		if r.Owner == owner {
			out = append(out, copyDocument(r.Document))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Kind == out[j].Kind {
			return out[i].Plate < out[j].Plate
		}
		return out[i].Kind < out[j].Kind
	})
	return out
}

// Remove deletes matching documents. A plate narrows vehicle documents; an
// empty plate removes every document of that type for the owner.
func (s *Store) Remove(owner, kind, plate string) (int, error) {
	kind = strings.TrimSpace(kind)
	if !knownKind(kind) {
		return 0, fmt.Errorf("unknown document type %q", kind)
	}
	plate, err := normalizePlate(plate)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.Documents)
	s.disk.Documents = slices.DeleteFunc(s.disk.Documents, func(r record) bool {
		return r.Owner == owner && r.Kind == kind && (plate == "" || r.Plate == plate)
	})
	removed := before - len(s.disk.Documents)
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

// RemoveAll is the explicit "forget my documents" path. It only touches the
// requesting owner's records.
func (s *Store) RemoveAll(owner string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	before := len(s.disk.Documents)
	s.disk.Documents = slices.DeleteFunc(s.disk.Documents, func(r record) bool { return r.Owner == owner })
	removed := before - len(s.disk.Documents)
	if removed == 0 {
		return 0, nil
	}
	return removed, s.saveLocked()
}

// Due returns at most one stage of the 30/7/1 cycle for each document. Each
// stage remains due through its window so quiet hours cannot silently lose it.
func (s *Store) Due(now time.Time) []Reminder {
	s.mu.Lock()
	defer s.mu.Unlock()
	today := midnight(now)
	var out []Reminder
	for _, r := range s.disk.Documents {
		if r.ExpiresOn.IsZero() {
			continue
		}
		expires := midnight(r.ExpiresOn.In(now.Location()))
		days := int(expires.Sub(today).Hours() / 24)
		lead := reminderLead(days)
		if lead == 0 || r.Reminded[fmt.Sprint(lead)] == expires.Format(time.DateOnly) {
			continue
		}
		out = append(out, Reminder{Document: copyDocument(r.Document), Days: days, Lead: lead})
	}
	return out
}

// MarkReminded records a successfully delivered stage. The expiry date is
// part of the marker, so a renewed document is eligible again.
func (s *Store) MarkReminded(owner, kind, plate string, lead int, expiresOn time.Time) error {
	if lead != 30 && lead != 7 && lead != 1 {
		return errors.New("reminder lead must be 30, 7 or 1")
	}
	plate, err := normalizePlate(plate)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.disk.Documents {
		r := &s.disk.Documents[i]
		if r.Owner != owner || r.Kind != kind || r.Plate != plate || !sameDate(r.ExpiresOn, expiresOn) {
			continue
		}
		if r.Reminded == nil {
			r.Reminded = map[string]string{}
		}
		r.Reminded[fmt.Sprint(lead)] = expiresOn.Format(time.DateOnly)
		return s.saveLocked()
	}
	return errors.New("document not found")
}

func normalize(doc Document) (Document, error) {
	doc.Owner, doc.Kind = strings.TrimSpace(doc.Owner), strings.TrimSpace(doc.Kind)
	if doc.Owner == "" || !knownKind(doc.Kind) {
		return Document{}, errors.New("owner and a known document type are required")
	}
	var err error
	if doc.Make, err = cleanField(doc.Make, "make"); err != nil {
		return Document{}, err
	}
	if doc.Model, err = cleanField(doc.Model, "model"); err != nil {
		return Document{}, err
	}
	if len(doc.Make) > 80 || len(doc.Model) > 80 {
		return Document{}, errors.New("make and model must be at most 80 characters")
	}
	if doc.Plate, err = normalizePlate(doc.Plate); err != nil {
		return Document{}, err
	}
	if doc.Kind == KindVehicle {
		doc.ExpiresOn = time.Time{}
	} else if doc.ExpiresOn.IsZero() {
		return Document{}, errors.New("expires_on is required for this document type")
	}
	if doc.Kind != KindVehicle && (doc.Make != "" || doc.Model != "" || doc.Plate != "") && doc.Kind != KindInsurance && doc.Kind != KindInspection {
		return Document{}, errors.New("vehicle details are allowed only for vehicle insurance or inspection")
	}
	return doc, nil
}

func normalizePlate(plate string) (string, error) {
	plate = strings.ToUpper(strings.NewReplacer(" ", "", "-", "").Replace(strings.TrimSpace(plate)))
	if plate == "" {
		return "", nil
	}
	if HasSensitive(plate) {
		return "", errSensitive("plate")
	}
	if len(plate) < 5 || len(plate) > 12 {
		return "", errors.New("plate looks invalid")
	}
	return plate, nil
}

func knownKind(kind string) bool {
	switch kind {
	case KindDriverLicense, KindInsurance, KindInspection, KindIdentityCard, KindPassport, KindVehicle:
		return true
	default:
		return false
	}
}

func errSensitive(field string) error {
	return fmt.Errorf("%s must not contain an IIN or document number", field)
}
func copyDocument(doc Document) Document { return doc }
func sameDate(a, b time.Time) bool       { return a.Format(time.DateOnly) == b.Format(time.DateOnly) }
func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func reminderLead(days int) int {
	switch {
	case days >= 8 && days <= 30:
		return 30
	case days >= 2 && days <= 7:
		return 7
	case days >= 0 && days <= 1:
		return 1
	default:
		return 0
	}
}
