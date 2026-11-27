package classroom

import (
	"github.com/rauan/ziz/internal/crypt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// handleState is what Watch persists per connected person: which
// assignments already got their day-before reminder, keyed by assignment id
// and mapped to the due date they were reminded for (so a deadline the
// teacher moves becomes eligible again).
type handleState struct {
	Reminded map[string]string `json:"reminded,omitempty"` // assignment id -> due date (YYYY-MM-DD) last reminded
}

// Watch keeps, per handle, which Classroom deadlines already got a reminder
// (data/classroom.json), the same atomic-write pattern as internal/mail.Watch.
type Watch struct {
	mu   sync.Mutex
	path string
	key  []byte
	s    map[string]*handleState
}

func OpenWatch(dir string, key []byte) (*Watch, error) {
	if err := crypt.RequireKey(key, "classroom.json"); err != nil {
		return nil, err
	}
	w := &Watch{path: filepath.Join(dir, "classroom.json"), key: key, s: map[string]*handleState{}}
	if _, err := crypt.LoadOrMigrateJSON(w.path, key, "classroom/watch", crypt.PreEncryptBackupDir(dir, time.Now()), &w.s); err != nil {
		return nil, err
	}
	if w.s == nil {
		w.s = map[string]*handleState{}
	}
	return w, nil
}
func (w *Watch) save() error {
	if err := os.MkdirAll(filepath.Dir(w.path), 0700); err != nil {
		return err
	}
	return crypt.SaveJSON(w.path, w.key, "classroom/watch", w.s)
}

// Reminded reports whether handle already got a reminder for this
// assignment's current due date.
func (w *Watch) Reminded(handle, assignmentID, dueDate string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.s[handle]
	if !ok {
		return false
	}
	return s.Reminded[assignmentID] == dueDate
}

// MarkReminded records that handle just got a reminder for assignmentID's
// current due date.
func (w *Watch) MarkReminded(handle, assignmentID, dueDate string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	s, ok := w.s[handle]
	if !ok {
		s = &handleState{Reminded: map[string]string{}}
		w.s[handle] = s
	}
	if s.Reminded == nil {
		s.Reminded = map[string]string{}
	}
	s.Reminded[assignmentID] = dueDate
	return w.save()
}

// Forget drops handle's state, e.g. on disconnect.
func (w *Watch) Forget(handle string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.s, handle)
	return w.save()
}
