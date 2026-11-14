package codeagent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

// Row is one task, persisted in data/code_tasks.json.
type Row struct {
	ID         string    `json:"id"`
	Owner      string    `json:"owner"`
	Mode       Mode      `json:"mode"`
	Agent      Agent     `json:"agent"`
	Task       string    `json:"task"`
	State      State     `json:"state"`
	Repo       string    `json:"repo,omitempty"`   // github mode
	Issue      int       `json:"issue,omitempty"`  // github mode
	Device     string    `json:"device,omitempty"` // desktop mode
	DeviceName string    `json:"device_name,omitempty"`
	Dir        string    `json:"dir,omitempty"`    // desktop mode
	Branch     string    `json:"branch,omitempty"` // desktop mode
	Remote     string    `json:"remote,omitempty"` // desktop mode: git remote, to find owner/repo when pushing
	Diff       string    `json:"diff,omitempty"`
	PRURL      string    `json:"pr_url,omitempty"`
	Summary    string    `json:"summary,omitempty"`
	Error      string    `json:"error,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
}

func (r Row) Result() Result {
	return Result{ID: r.ID, Mode: r.Mode, Agent: r.Agent, State: r.State, PRURL: r.PRURL, Branch: r.Branch, Diff: r.Diff, Summary: r.Summary, Error: r.Error}
}

// Store keeps code-agent tasks in one atomically-written JSON file, the same
// pattern as internal/desktop's devices.json.
type Store struct {
	path   string
	mu     sync.Mutex
	rows   []Row
	warned map[string]bool // "owner\x00device\x00agent" already shown the first-run access warning
	now    func() time.Time
}

type storeFile struct {
	Rows   []Row    `json:"rows"`
	Warned []string `json:"warned,omitempty"`
}

func OpenStore(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "code_tasks.json"), warned: map[string]bool{}, now: time.Now}
	b, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return nil, err
	}
	var f storeFile
	if err := json.Unmarshal(b, &f); err != nil {
		return nil, err
	}
	s.rows = f.Rows
	for _, k := range f.Warned {
		s.warned[k] = true
	}
	return s, nil
}

func (s *Store) saveLocked() error {
	f := storeFile{Rows: s.rows}
	for k := range s.warned {
		f.Warned = append(f.Warned, k)
	}
	slices.Sort(f.Warned)
	b, err := json.MarshalIndent(f, "", "  ")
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

func warnKey(owner, device string, agent Agent) string {
	return owner + "\x00" + device + "\x00" + string(agent)
}

// Warned reports whether owner has already been shown the one-time
// first-run access warning for agent on device («Первый запуск каждого
// агента на этом Mac — одноразовое предупреждение»).
func (s *Store) Warned(owner, device string, agent Agent) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.warned[warnKey(owner, device, agent)]
}

// MarkWarned records that the warning was shown and confirmed.
func (s *Store) MarkWarned(owner, device string, agent Agent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.warned[warnKey(owner, device, agent)] = true
	return s.saveLocked()
}

// Create assigns an id and timestamps and persists the row.
func (s *Store) Create(r Row) (Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r.ID = newID()
	r.Created, r.Updated = s.now(), s.now()
	s.rows = append(s.rows, r)
	return r, s.saveLocked()
}

func (s *Store) Get(owner, id string) (Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.rows {
		if r.ID == id && r.Owner == owner {
			return r, nil
		}
	}
	return Row{}, errNotFound
}

// Update applies mutate to the stored row and persists it. mutate runs with
// the lock held, so it must not call back into the Store.
func (s *Store) Update(owner, id string, mutate func(*Row) error) (Row, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.rows, func(r Row) bool { return r.ID == id && r.Owner == owner })
	if i < 0 {
		return Row{}, errNotFound
	}
	if err := mutate(&s.rows[i]); err != nil {
		return Row{}, err
	}
	s.rows[i].Updated = s.now()
	return s.rows[i], s.saveLocked()
}

// Running lists non-terminal rows of one mode, for the periodic GitHub poll.
func (s *Store) Running(mode Mode) []Row {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Row
	for _, r := range s.rows {
		if r.Mode == mode && !r.State.Terminal() {
			out = append(out, r)
		}
	}
	return out
}
