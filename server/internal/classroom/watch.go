package classroom

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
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
	s    map[string]*handleState
}

func OpenWatch(dir string) (*Watch, error) {
	w := &Watch{path: filepath.Join(dir, "classroom.json"), s: map[string]*handleState{}}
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
