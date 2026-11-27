package statements

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

// Store persists only a consented summary, never the PDF or individual
// operations. One owner has one current subscription list.
type Store struct {
	mu     sync.Mutex
	path   string
	owners map[string][]Subscription
	key    []byte
}

type disk struct {
	Owners map[string][]Subscription `json:"owners"`
}

func Open(dir string, key []byte) (*Store, error) {
	if err := crypt.RequireKey(key, "statements.json"); err != nil {
		return nil, err
	}
	s := &Store{path: filepath.Join(dir, "statements.json"), owners: make(map[string][]Subscription), key: append([]byte(nil), key...)}
	var d disk
	if _, err := crypt.LoadOrMigrateJSON(s.path, s.key, "statements", crypt.PreEncryptBackupDir(dir, time.Now()), &d); err != nil {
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
	return crypt.SaveJSON(s.path, s.key, "statements", disk{Owners: s.owners})
}

func safeSubscriptions(in []Subscription) []Subscription {
	out := slices.Clone(in)
	for i := range out {
		out[i].Name = MaskSensitive(out[i].Name)
		out[i].CancelHint = "" // useful in a fresh report, unnecessary durable detail
	}
	return out
}
