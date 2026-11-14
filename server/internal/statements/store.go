package statements

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

// Store persists only a consented summary, never the PDF or individual
// operations. One owner has one current subscription list.
type Store struct {
	mu     sync.Mutex
	path   string
	owners map[string][]Subscription
	write  func(string, []byte, os.FileMode) error
	rename func(string, string) error
}

type disk struct {
	Owners map[string][]Subscription `json:"owners"`
}

func Open(dir string) (*Store, error) {
	s := &Store{
		path: filepath.Join(dir, "statements.json"), owners: make(map[string][]Subscription),
		write: os.WriteFile, rename: os.Rename,
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var d disk
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, err
	}
	if d.Owners != nil {
		s.owners = d.Owners
	}
	return s, nil
}

// Remember replaces an owner's prior consented summary.
func (s *Store) Remember(owner string, subscriptions []Subscription) error {
	if owner == "" || len(subscriptions) == 0 {
		return errors.New("owner and subscriptions are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.owners[owner] = safeSubscriptions(subscriptions)
	return s.saveLocked()
}

func (s *Store) List(owner string) []Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	return safeSubscriptions(s.owners[owner])
}

func (s *Store) Forget(owner string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.owners[owner]; !ok {
		return false, nil
	}
	delete(s.owners, owner)
	return true, s.saveLocked()
}

func (s *Store) saveLocked() error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	b, err := json.Marshal(disk{Owners: s.owners})
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := s.write(tmp, b, 0o600); err != nil {
		return err
	}
	return s.rename(tmp, s.path)
}

func safeSubscriptions(in []Subscription) []Subscription {
	out := slices.Clone(in)
	for i := range out {
		out[i].Name = MaskSensitive(out[i].Name)
		out[i].CancelHint = "" // useful in a fresh report, unnecessary durable detail
	}
	return out
}
