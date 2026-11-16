// Package memory keeps Ziz's opt-in long-term personal conversation memory.
// Its complete on-disk state is AES-GCM encrypted; ordinary chat history in
// store remains unchanged and is deliberately not read here.
package memory

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

const maxChunkRunes = 780

// Record is one side of a personal exchange to put into the long-term index.
type Record struct {
	Role string
	Text string
	At   time.Time
}

// Entry is one searchable, dated conversation chunk. Vector is never exposed
// to the model; it is only used for local brute-force cosine ranking.
type Entry struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	Vector  []float32 `json:"vector,omitempty"`
}

// Fact is a durable person fact along with the conversation sentence from
// which it came. Source is kept encrypted with the rest of the memory.
type Fact struct {
	Text   string    `json:"text"`
	Source string    `json:"source"`
	At     time.Time `json:"at"`
}

// Result is a safe model-facing search match. Its date is what the model can
// cite in a reply; the transport identifier is intentionally not included.
type Result struct {
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	Score   float64   `json:"-"`
}

// Embedder turns text into vectors. A failure never prevents keyword search
// or persistence: the caller still gets a durable chunk without a vector.
type Embedder interface {
	Embed(context.Context, []string) ([][]float32, error)
}

type userMemory struct {
	Entries []Entry `json:"entries,omitempty"`
	Facts   []Fact  `json:"facts,omitempty"`
}

type diskState struct {
	Version int                   `json:"version"`
	Users   map[string]userMemory `json:"users"`
}

type encryptedState struct {
	Version    int    `json:"version"`
	Ciphertext string `json:"ciphertext"`
}

// Store is an encrypted, per-user index. Its methods return copies, and all
// writes use temp+rename so a crash cannot leave a partially-written index.
type Store struct {
	mu        sync.Mutex
	path      string
	key       []byte
	retention time.Duration
	embedder  Embedder
	now       func() time.Time
	state     diskState
}

// Open creates or opens data/memory.json. Memory refuses plaintext state: a
// server configured without ZIZ_SECRET_KEY must not start this feature.
func Open(dir string, key []byte, retentionDays int, embedder Embedder) (*Store, error) {
	if len(key) != 32 {
		return nil, errors.New("memory needs ZIZ_SECRET_KEY")
	}
	if retentionDays < 1 {
		return nil, errors.New("memory retention must be at least one day")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	s := &Store{
		path:      filepath.Join(dir, "memory.json"),
		key:       slices.Clone(key),
		retention: time.Duration(retentionDays) * 24 * time.Hour,
		embedder:  embedder,
		now:       time.Now,
		state:     diskState{Version: 1, Users: map[string]userMemory{}},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	changed := s.pruneLocked(s.now())
	if changed {
		if err := s.saveLocked(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
	s.mu.Unlock()
	return s, nil
}

func (s *Store) load() error {
	b, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var wrapped encryptedState
	if err := jsonUnmarshal(b, &wrapped); err != nil {
		return fmt.Errorf("parse encrypted memory.json: %w", err)
	}
	if wrapped.Version != 1 || wrapped.Ciphertext == "" {
		return errors.New("memory.json is not an encrypted memory file; move it away before enabling memory")
	}
	plain, err := crypt.Decrypt(s.key, wrapped.Ciphertext)
	if err != nil {
		return fmt.Errorf("decrypt memory.json: %w", err)
	}
	if err := jsonUnmarshal(plain, &s.state); err != nil {
		return fmt.Errorf("parse memory.json: %w", err)
	}
	if s.state.Version != 1 {
		return fmt.Errorf("unsupported memory.json version %d", s.state.Version)
	}
	if s.state.Users == nil {
		s.state.Users = map[string]userMemory{}
	}
	return nil
}

// Index appends one personal exchange. A record is retained even when its
// embedding service is temporarily unavailable, so keyword search is useful.
func (s *Store) Index(ctx context.Context, handle, channel string, records ...Record) error {
	if strings.TrimSpace(handle) == "" {
		return errors.New("memory handle is required")
	}
	chunks := makeChunks(records)
	if len(chunks) == 0 {
		return nil
	}
	vectors, err := s.embed(ctx, chunks)
	if err != nil {
		vectors = nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	u := s.state.Users[handle]
	for i, text := range chunks {
		at := records[0].At
		if at.IsZero() {
			at = s.now()
		}
		e := Entry{ID: newID(), Text: text, At: at.UTC(), Channel: channel}
		if len(vectors) == len(chunks) {
			e.Vector = vectors[i]
		}
		u.Entries = append(u.Entries, e)
	}
	s.state.Users[handle] = u
	return s.saveLocked()
}

func (s *Store) embed(ctx context.Context, chunks []string) ([][]float32, error) {
	if s.embedder == nil {
		return nil, nil
	}
	return s.embedder.Embed(ctx, chunks)
}

// Remember stores a fact with source and date. The fact is separate from the
// old store.User.Facts so existing state needs no migration.
func (s *Store) Remember(handle, text, source string, at time.Time) error {
	text, source = strings.TrimSpace(text), strings.TrimSpace(source)
	if handle == "" || text == "" {
		return errors.New("memory fact and handle are required")
	}
	if at.IsZero() {
		at = s.now()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	u := s.state.Users[handle]
	if i := slices.IndexFunc(u.Facts, func(f Fact) bool { return strings.EqualFold(f.Text, text) }); i >= 0 {
		u.Facts[i] = Fact{Text: text, Source: source, At: at.UTC()}
	} else {
		u.Facts = append(u.Facts, Fact{Text: text, Source: source, At: at.UTC()})
	}
	s.state.Users[handle] = u
	return s.saveLocked()
}

// Facts returns a person's unexpired durable facts, including their source
// date, never any other user's facts.
func (s *Store) Facts(handle string) []Fact {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pruneLocked(s.now()) {
		_ = s.saveLocked()
	}
	return slices.Clone(s.state.Users[handle].Facts)
}

// Forget removes an exact fact and the indexed conversation chunks containing
// its fact/source. It is intentionally scoped to one person.
func (s *Store) Forget(handle, text string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.state.Users[handle]
	i := slices.IndexFunc(u.Facts, func(f Fact) bool { return strings.EqualFold(strings.TrimSpace(f.Text), strings.TrimSpace(text)) })
	if i < 0 {
		return false, nil
	}
	fact := u.Facts[i]
	u.Facts = slices.Delete(u.Facts, i, i+1)
	u.Entries = removeRelated(u.Entries, fact)
	s.state.Users[handle] = u
	return true, s.saveLocked()
}

// ForgetLatest implements an unambiguous immediate «забудь это»: it removes
// the most recently recorded durable fact and its indexed source.
func (s *Store) ForgetLatest(handle string) (Fact, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	u := s.state.Users[handle]
	if len(u.Facts) == 0 {
		return Fact{}, false, nil
	}
	i := len(u.Facts) - 1
	fact := u.Facts[i]
	for n := len(u.Facts) - 2; n >= 0; n-- {
		if u.Facts[n].At.After(fact.At) {
			i, fact = n, u.Facts[n]
		}
	}
	u.Facts = slices.Delete(u.Facts, i, i+1)
	u.Entries = removeRelated(u.Entries, fact)
	s.state.Users[handle] = u
	return fact, true, s.saveLocked()
}

// ForgetAll immediately destroys every long-term fact and index entry for one
// person without touching anybody else's encrypted memory.
func (s *Store) ForgetAll(handle string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.state.Users[handle]; !ok {
		return nil
	}
	delete(s.state.Users, handle)
	return s.saveLocked()
}

// Search combines cosine similarity with token overlap. It performs a linear
// scan by design: one person's history is small and there is no vector DB.
func (s *Store) Search(ctx context.Context, handle, query string, since time.Time, limit int) ([]Result, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, errors.New("memory query is required")
	}
	if limit < 1 {
		limit = 5
	}
	if limit > 5 {
		limit = 5
	}
	queryVector, embedErr := s.embed(ctx, []string{query})
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.pruneLocked(s.now()) {
		if err := s.saveLocked(); err != nil {
			return nil, err
		}
	}
	var out []Result
	for _, e := range s.state.Users[handle].Entries {
		if !since.IsZero() && e.At.Before(since) {
			continue
		}
		keyword := keywordScore(query, e.Text)
		vector := 0.0
		if embedErr == nil && len(queryVector) == 1 {
			vector = cosine(queryVector[0], e.Vector)
		}
		score := keyword
		if vector > 0 && keyword > 0 {
			score = 0.55*vector + 0.45*keyword
		} else if vector > 0 {
			score = vector
		}
		if score > 0 {
			out = append(out, Result{Text: e.Text, At: e.At, Channel: e.Channel, Score: score})
		}
	}
	slices.SortFunc(out, func(a, b Result) int {
		if a.Score > b.Score {
			return -1
		}
		if a.Score < b.Score {
			return 1
		}
		return b.At.Compare(a.At)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

// DiskBytes reports only the encrypted index file size, never its contents.
func (s *Store) DiskBytes() int64 {
	info, err := os.Stat(s.path)
	if err != nil {
		return 0
	}
	return info.Size()
}

func (s *Store) pruneLocked(now time.Time) bool {
	cutoff := now.Add(-s.retention)
	changed := false
	for handle, u := range s.state.Users {
		beforeEntries, beforeFacts := len(u.Entries), len(u.Facts)
		u.Entries = slices.DeleteFunc(u.Entries, func(e Entry) bool { return e.At.Before(cutoff) })
		u.Facts = slices.DeleteFunc(u.Facts, func(f Fact) bool { return f.At.Before(cutoff) })
		if len(u.Entries) == 0 && len(u.Facts) == 0 {
			delete(s.state.Users, handle)
		} else {
			s.state.Users[handle] = u
		}
		changed = changed || beforeEntries != len(u.Entries) || beforeFacts != len(u.Facts)
	}
	return changed
}

func (s *Store) saveLocked() error {
	plain, err := jsonMarshal(s.state)
	if err != nil {
		return err
	}
	ciphertext, err := crypt.Encrypt(s.key, plain)
	if err != nil {
		return fmt.Errorf("encrypt memory: %w", err)
	}
	b, err := jsonMarshal(encryptedState{Version: 1, Ciphertext: ciphertext})
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func removeRelated(entries []Entry, fact Fact) []Entry {
	needles := []string{strings.ToLower(strings.TrimSpace(fact.Text)), strings.ToLower(strings.TrimSpace(fact.Source))}
	return slices.DeleteFunc(entries, func(e Entry) bool {
		text := strings.ToLower(e.Text)
		for _, needle := range needles {
			if needle != "" && strings.Contains(text, needle) {
				return true
			}
		}
		return false
	})
}
