package booking

import (
	"errors"
	"os"
	"path/filepath"
	"sync"

	"github.com/rauan/ziz/internal/crypt"
)

// AltegioRegistry records ownership only for appointments created by Ziz.
// It is shared by locations, but each lookup is scoped to the location.
type AltegioRegistry struct {
	mu      sync.Mutex
	path    string
	key     []byte
	records map[string]map[string]altegioOwner
}
type altegioOwner struct {
	TelegramID int64  `json:"telegram_id"`
	Phone      string `json:"phone"`
}

func OpenAltegioRegistry(dir string, key []byte) (*AltegioRegistry, error) {
	if err := crypt.RequireKey(key, "altegio_bookings.json"); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	r := &AltegioRegistry{path: filepath.Join(dir, "altegio_bookings.json"), key: append([]byte(nil), key...), records: map[string]map[string]altegioOwner{}}
	if err := crypt.LoadJSON(r.path, r.key, "altegio-bookings", &r.records); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if r.records == nil {
		r.records = map[string]map[string]altegioOwner{}
	}
	return r, nil
}

// SetRegistry must be called before the provider is used concurrently.
func (a *Altegio) SetRegistry(r *AltegioRegistry) { a.registry = r }
func (r *AltegioRegistry) put(location, id string, o altegioOwner) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.records[location] == nil {
		r.records[location] = map[string]altegioOwner{}
	}
	old, ok := r.records[location][id]
	r.records[location][id] = o
	if err := crypt.SaveJSON(r.path, r.key, "altegio-bookings", r.records); err != nil {
		if ok {
			r.records[location][id] = old
		} else {
			delete(r.records[location], id)
		}
		return err
	}
	return nil
}
func (r *AltegioRegistry) owned(location, id string, tg int64) (altegioOwner, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	o, ok := r.records[location][id]
	return o, ok && tg != 0 && o.TelegramID == tg
}
func (r *AltegioRegistry) list(location string, tg int64) map[string]altegioOwner {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := map[string]altegioOwner{}
	if tg != 0 {
		for id, o := range r.records[location] {
			if o.TelegramID == tg {
				out[id] = o
			}
		}
	}
	return out
}

// DeleteLocation removes locally associated client data when a company is deleted.
func (r *AltegioRegistry) DeleteLocation(location string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	old := r.records[location]
	delete(r.records, location)
	if err := crypt.SaveJSON(r.path, r.key, "altegio-bookings", r.records); err != nil {
		r.records[location] = old
		return err
	}
	return nil
}
